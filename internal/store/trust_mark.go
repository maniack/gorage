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

// UpdateTrustMarks recomputes the mark of everybody. A change waits a random
// time and happens only if the score still says so. Banned and suspended
// people lose the mark at once.
//
// People related by an invitation do not count for each other: neither their
// deals nor their reviews.
func (db *DB) UpdateTrustMarks(ctx context.Context, r TrustRules, now time.Time) error {
	return translate(db.Gorm.WithContext(ctx).Exec(`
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
			SELECT me AS u, sum(CAST(@deal AS float8) + CASE WHEN met THEN CAST(@met AS float8) ELSE 0 END) AS v FROM partners GROUP BY me
		), praised AS (
			SELECT target_id AS u, count(DISTINCT author_id) * CAST(@good AS float8) AS v FROM reviews r
			WHERE positive AND NOT EXISTS (SELECT 1 FROM related WHERE a = r.target_id AND b = r.author_id) GROUP BY 1
		), penalties AS (
			SELECT target_id AS u, created_at AS at, CAST(@bad AS float8) AS w FROM reviews WHERE NOT positive
			UNION ALL SELECT me, closed_at, CAST(@cancelled AS float8) FROM sides
				WHERE status = 'cancelled' AND CASE WHEN cancelled_for_price THEN me <> buyer_id ELSE cancelled_by = me END
			UNION ALL SELECT seller_id, updated_at, CAST(@hidden AS float8) FROM listings WHERE status = 'hidden'
			UNION ALL SELECT user_id, created_at, CAST(@warning AS float8) FROM warnings WHERE withdrawn_at IS NULL
		), punished AS (
			SELECT u, sum(w * power(0.5, greatest(extract(epoch FROM CAST(@now AS timestamptz) - at), 0) / CAST(@half AS float8))) AS v FROM penalties GROUP BY u
		), invitees AS (
			SELECT DISTINCT m.invited_by AS u, m.user_id AS i,
				x.banned_at IS NOT NULL OR EXISTS (SELECT 1 FROM memberships s WHERE s.user_id = x.id AND s.suspended_at IS NOT NULL)
					OR EXISTS (SELECT 1 FROM listings h WHERE h.seller_id = x.id AND h.status = 'hidden') AS bad
			FROM memberships m JOIN users x ON x.id = m.user_id WHERE m.invited_by IS NOT NULL AND m.status <> 'pending'
		), vouched AS (
			SELECT u, least(count(*) FILTER (WHERE NOT bad AND i IN (SELECT me FROM partners)), 5) * CAST(@invitee AS float8) + count(*) FILTER (WHERE bad) * CAST(@badinvitee AS float8) AS v
			FROM invitees GROUP BY u
		), scored AS (
			SELECT u.id, u.banned_at IS NOT NULL OR EXISTS (SELECT 1 FROM memberships s WHERE s.user_id = u.id AND s.suspended_at IS NOT NULL) AS out,
				coalesce(d.v, 0) + coalesce(p.v, 0) + coalesce(n.v, 0) + coalesce(i.v, 0)
					+ least(extract(epoch FROM CAST(@now AS timestamptz) - u.created_at) / 2629800, 12) * CAST(@month AS float8) >= CAST(@threshold AS float8) AS good
			FROM users u LEFT JOIN dealt d ON d.u = u.id LEFT JOIN praised p ON p.u = u.id LEFT JOIN punished n ON n.u = u.id LEFT JOIN vouched i ON i.u = u.id
			WHERE u.tg_id IS NOT NULL
		)
		UPDATE users u SET
			trusted = CASE WHEN s.out THEN false WHEN s.good <> u.trusted AND u.trusted_due <= @now THEN s.good ELSE u.trusted END,
			trusted_due = CASE WHEN s.out OR s.good = u.trusted OR u.trusted_due <= @now THEN NULL
				ELSE coalesce(u.trusted_due, CAST(@now AS timestamptz) + make_interval(secs => CAST(@delay AS float8) * (1 + 2 * random()) / 3)) END
		FROM scored s WHERE s.id = u.id AND (u.trusted OR s.good OR u.trusted_due IS NOT NULL)`,
		map[string]any{"deal": r.Deal, "met": r.Met, "good": r.GoodReview, "month": r.Month, "invitee": r.Invitee, "bad": r.BadReview, "cancelled": r.Cancelled,
			"hidden": r.Hidden, "warning": r.Warning, "badinvitee": r.BadInvitee, "threshold": r.Threshold, "half": r.HalfLife.Seconds(), "delay": r.DelayAtMost.Seconds(),
			"now": now}).Error, "update trust marks")
}

// trustedNow is the mark as others see it: a ban or a suspension takes it
// away at once. subject is an SQL expression for a row of users.
func trustedNow(subject string) string {
	return `(` + subject + `.trusted AND ` + subject + `.banned_at IS NULL
		AND NOT EXISTS (SELECT 1 FROM memberships tms WHERE tms.user_id = ` + subject + `.id AND tms.suspended_at IS NOT NULL))`
}

func (db *DB) Trusted(ctx context.Context, userID int64) (bool, error) {
	var ok bool
	err := db.Gorm.WithContext(ctx).Raw(`SELECT `+trustedNow("u")+` FROM users u WHERE u.id = ?`, userID).Scan(&ok).Error
	return ok, translate(err, "read trust mark")
}
