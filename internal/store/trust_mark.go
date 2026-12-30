package store

import (
	"context"
	"time"
)

// TrustRules turn a member's record into a score. Penalties are negative and
// lose half of their weight every HalfLife.
type TrustRules struct {
	Deal        float64 // per different partner, however many deals
	Met         float64 // more, if one of them was confirmed by the hand-over code
	GoodReview  float64 // per different author
	Month       float64 // on the server, up to 12
	Invitee     float64 // per person brought in who has dealt and has no violations, up to 5
	BadReview   float64
	Cancelled   float64
	Hidden      float64 // a listing hidden by moderators
	Warning     float64
	BadInvitee  float64 // per person brought in with a violation
	Threshold   float64
	HalfLife    time.Duration
	DelayAtMost time.Duration // of a change of the mark; at least a third of it
}

// trustPoints computes the points of everybody by reason, as the CTE points;
// the marks and what an admin is shown come from this one calculation.
//
// People related by an invitation do not count for each other: neither their
// deals nor their reviews.
const trustPoints = `
	WITH related AS (
		SELECT user_id AS a, invited_by AS b FROM memberships WHERE invited_by IS NOT NULL
		UNION SELECT invited_by, user_id FROM memberships WHERE invited_by IS NOT NULL
	), sides AS (
		SELECT l.seller_id AS me, d.buyer_id AS other, d.* FROM deals d JOIN listings l ON l.id = d.listing_id
		UNION ALL SELECT d.buyer_id, l.seller_id, d.* FROM deals d JOIN listings l ON l.id = d.listing_id
	), partners AS (
		SELECT me, other, bool_or(met) AS met FROM sides s
		WHERE status = 'completed' AND NOT auto_completed AND me <> other AND NOT EXISTS (SELECT 1 FROM related WHERE a = s.me AND b = s.other)
		GROUP BY me, other
	), dealt AS (
		SELECT me AS u, count(*) * CAST(@deal AS float8) AS deals, count(*) FILTER (WHERE met) * CAST(@met AS float8) AS met FROM partners GROUP BY me
	), praised AS (
		SELECT target_id AS u, count(DISTINCT author_id) * CAST(@good AS float8) AS v FROM reviews r
		WHERE positive AND NOT EXISTS (SELECT 1 FROM related WHERE a = r.target_id AND b = r.author_id) GROUP BY 1
	), penalties AS (
		SELECT target_id AS u, created_at AS at, 'review' AS kind, CAST(@bad AS float8) AS w FROM reviews WHERE NOT positive
		UNION ALL SELECT me, closed_at, 'cancelled', CAST(@cancelled AS float8) FROM sides
			WHERE status = 'cancelled' AND CASE WHEN cancelled_for_price THEN me <> buyer_id ELSE cancelled_by = me END
		UNION ALL SELECT seller_id, updated_at, 'hidden', CAST(@hidden AS float8) FROM listings WHERE status = 'hidden'
		UNION ALL SELECT user_id, created_at, 'warning', CAST(@warning AS float8) FROM warnings WHERE withdrawn_at IS NULL
	), faded AS (
		SELECT u, kind, w * power(0.5, greatest(extract(epoch FROM CAST(@now AS timestamptz) - at), 0) / CAST(@half AS float8)) AS v FROM penalties
	), punished AS (
		SELECT u, sum(v) FILTER (WHERE kind = 'review') AS reviews, sum(v) FILTER (WHERE kind = 'cancelled') AS cancelled,
			sum(v) FILTER (WHERE kind = 'hidden') AS hidden, sum(v) FILTER (WHERE kind = 'warning') AS warnings FROM faded GROUP BY u
	), invitees AS (
		SELECT DISTINCT m.invited_by AS u, m.user_id AS i,
			x.banned_at IS NOT NULL OR EXISTS (SELECT 1 FROM memberships s WHERE s.user_id = x.id AND s.suspended_at IS NOT NULL)
				OR EXISTS (SELECT 1 FROM listings h WHERE h.seller_id = x.id AND h.status = 'hidden') AS bad
		FROM memberships m JOIN users x ON x.id = m.user_id WHERE m.invited_by IS NOT NULL AND m.status <> 'pending'
	), vouched AS (
		SELECT u, least(count(*) FILTER (WHERE NOT bad AND i IN (SELECT me FROM partners)), 5) * CAST(@invitee AS float8) AS good,
			count(*) FILTER (WHERE bad) * CAST(@badinvitee AS float8) AS bad FROM invitees GROUP BY u
	), points AS (
		SELECT u.id, u.created_at, u.mark_opt_out OR u.banned_at IS NOT NULL OR EXISTS (SELECT 1 FROM memberships s WHERE s.user_id = u.id AND s.suspended_at IS NOT NULL) AS out,
			coalesce(d.deals, 0) AS deals, coalesce(d.met, 0) AS met, coalesce(p.v, 0) AS good_reviews,
			CAST(least(extract(epoch FROM CAST(@now AS timestamptz) - u.created_at) / 2629800, 12) AS float8) * CAST(@month AS float8) AS time,
			coalesce(v.good, 0) AS invitees, coalesce(n.reviews, 0) AS bad_reviews, coalesce(n.cancelled, 0) AS cancelled, coalesce(n.hidden, 0) AS hidden,
			coalesce(n.warnings, 0) AS warnings, coalesce(v.bad, 0) AS bad_invitees
		FROM users u LEFT JOIN dealt d ON d.u = u.id LEFT JOIN praised p ON p.u = u.id LEFT JOIN punished n ON n.u = u.id LEFT JOIN vouched v ON v.u = u.id
		WHERE u.tg_id IS NOT NULL
	), scored AS (
		SELECT *, deals + met + good_reviews + time + invitees + bad_reviews + cancelled + hidden + warnings + bad_invitees AS total FROM points
	)`

func (r TrustRules) params(now time.Time) map[string]any {
	return map[string]any{"deal": r.Deal, "met": r.Met, "good": r.GoodReview, "month": r.Month, "invitee": r.Invitee, "bad": r.BadReview, "cancelled": r.Cancelled,
		"hidden": r.Hidden, "warning": r.Warning, "badinvitee": r.BadInvitee, "threshold": r.Threshold, "half": r.HalfLife.Seconds(), "delay": r.DelayAtMost.Seconds(), "now": now, "newcomer": NewcomerAge.Seconds()}
}

// UpdateTrustMarks recomputes the mark of everybody. A change waits a random
// time and happens only if the score still says so. Banned and suspended
// people, and those who object to the mark, lose it at once. Nobody is both
// "joined recently" and experienced.
func (db *DB) UpdateTrustMarks(ctx context.Context, r TrustRules, now time.Time) error {
	return translate(db.Gorm.WithContext(ctx).Exec(trustPoints+`, judged AS (SELECT id, out, total >= CAST(@threshold AS float8) AND created_at <= CAST(@now AS timestamptz) - make_interval(secs => @newcomer) AS good FROM scored)
		UPDATE users u SET
			trusted = CASE WHEN s.out THEN false WHEN s.good <> u.trusted AND u.trusted_due <= @now THEN s.good ELSE u.trusted END,
			trusted_due = CASE WHEN s.out OR s.good = u.trusted OR u.trusted_due <= @now THEN NULL
				ELSE coalesce(u.trusted_due, CAST(@now AS timestamptz) + make_interval(secs => CAST(@delay AS float8) * (1 + 2 * random()) / 3)) END
		FROM judged s WHERE s.id = u.id AND (u.trusted OR s.good OR u.trusted_due IS NOT NULL)`, r.params(now)).Error, "update trust marks")
}

// TrustScore explains a mark: the points by reason.
type TrustScore struct {
	Marked, OptedOut                                            bool
	Deals, Met, GoodReviews, Time, Invitees                     float64
	BadReviews, Cancelled, Hidden, Warnings, BadInvitees, Total float64
}

// TrustScoreOf is for the instance admin, who has to answer when somebody
// asks about their mark. Nothing is calculated for those who object to it.
func (db *DB) TrustScoreOf(ctx context.Context, userID int64, r TrustRules, now time.Time) (TrustScore, error) {
	var rows []TrustScore
	args := r.params(now)
	args["user"] = userID
	err := db.Gorm.WithContext(ctx).Raw(trustPoints+` SELECT `+trustedNow("u")+` AS marked, u.mark_opt_out AS opted_out, s.* FROM scored s JOIN users u ON u.id = s.id WHERE u.id = @user`, args).Scan(&rows).Error
	if err != nil {
		return TrustScore{}, translate(err, "explain trust mark")
	}
	if len(rows) == 0 {
		return TrustScore{}, ErrNotFound
	}
	if rows[0].OptedOut {
		return TrustScore{OptedOut: true}, nil
	}
	return rows[0], nil
}

// trustedNow is the mark as others see it: a ban or a suspension takes it
// away at once. subject is an SQL expression for a row of users.
func trustedNow(subject string) string {
	return `(` + subject + `.trusted AND NOT ` + subject + `.mark_opt_out AND ` + subject + `.banned_at IS NULL
		AND NOT EXISTS (SELECT 1 FROM memberships tms WHERE tms.user_id = ` + subject + `.id AND tms.suspended_at IS NOT NULL))`
}

// markShown is trustedNow for @viewer: whoever switched their own mark off
// does not see the marks of others either.
func markShown(subject string) string {
	return `(` + trustedNow(subject) + ` AND NOT EXISTS (SELECT 1 FROM users tmv WHERE tmv.id = @viewer AND tmv.mark_opt_out))`
}

// MarkShown reports whether viewer may see that subject has the mark.
func (db *DB) MarkShown(ctx context.Context, subject, viewer int64) (bool, error) {
	var ok bool
	err := db.Gorm.WithContext(ctx).Raw(`SELECT `+markShown("u")+` FROM users u WHERE u.id = @subject`, map[string]any{"subject": subject, "viewer": viewer}).Scan(&ok).Error
	return ok, translate(err, "read trust mark")
}
