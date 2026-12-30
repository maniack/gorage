package store

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// identityVisible is THE predicate deciding whether @viewer may see the name
// and avatar of the person whose id is the SQL expression subject (DESIGN §2
// "Identity and anti-scraping"): oneself; a moderator/owner of a community
// the person belongs to; the person's inviter or invitee; the other side of a
// reserved or completed deal. Instance admins are handled by the caller.
func identityVisible(subject string) string {
	return strings.ReplaceAll(`(
	{s} = @viewer
	OR EXISTS (SELECT 1 FROM memberships iv JOIN memberships isub ON isub.community_id = iv.community_id
		WHERE iv.user_id = @viewer AND iv.status = 'active' AND iv.role IN ('moderator', 'owner') AND isub.user_id = {s})
	OR EXISTS (SELECT 1 FROM memberships ie
		WHERE (ie.user_id = @viewer AND ie.invited_by = {s}) OR (ie.user_id = {s} AND ie.invited_by = @viewer))
	OR EXISTS (SELECT 1 FROM deals idl JOIN listings il ON il.id = idl.listing_id
		WHERE idl.status IN ('reserved', 'completed')
		  AND ((idl.buyer_id = @viewer AND il.seller_id = {s}) OR (idl.buyer_id = {s} AND il.seller_id = @viewer)))
)`, "{s}", subject)
}

// Tenure is how long someone has been in a community the viewer shares.
type Tenure struct {
	Title string    `json:"title"`
	Since time.Time `json:"since"`
}

// NewcomerAge: accounts younger than this carry the "newcomer" mark.
const NewcomerAge = 14 * 24 * time.Hour

// Person is someone shown to a viewer: the identity (only meaningful when
// Visible) and the trust card (always shown).
type Person struct {
	ID            int64
	Name          string
	AvatarKey     *string
	AvatarConsent bool
	Visible       bool
	Deals         int64   // completed and confirmed by both sides, as seller or buyer
	AutoDeals     int64   // completed by timeout with one side's confirmation
	MetDeals      int64   // of Deals: confirmed by the code at the hand-over
	Reservations  int64   // deals the person was a party to, any status
	Cancelled     int64   // reservations the person cancelled
	Tenure        *Tenure `gorm:"serializer:json"` // earliest membership in a community shared with the viewer
	Listings      int64   // active or reserved
	Positive      int64
	Negative      int64
	Since         time.Time
	Trusted       bool // the "experienced member" mark, if the viewer may see marks; not for the person themselves

	// Vouching (DESIGN §2): the inviter's record, in a community shared with
	// the viewer; nil without one (founders, admins outside the community).
	VoucherDeals    *int64
	VoucherPositive *int64
	VoucherNegative *int64
	// The people this person brought in (one level, any community).
	InviteesCount      int64
	InviteesDeals      int64
	InviteesViolations int64 // banned, suspended after being active, or with listings hidden by moderators
}

// personColumns selects a Person for the user id expression subject, with
// column names prefixed (for gorm's embeddedPrefix).
func personColumns(subject, prefix string) string {
	return fmt.Sprintf(`
		pu_%[2]s.id AS %[2]sid, pu_%[2]s.display_name AS %[2]sname, pu_%[2]s.avatar_key AS %[2]savatar_key,
		pu_%[2]s.avatar_consent AS %[2]savatar_consent, pu_%[2]s.created_at AS %[2]ssince,
		%[3]s AS %[2]svisible, %[4]s AS %[2]strusted,
		(SELECT count(*) FROM deals td JOIN listings tl ON tl.id = td.listing_id
			WHERE td.status = 'completed' AND NOT td.auto_completed AND (td.buyer_id = %[1]s OR tl.seller_id = %[1]s)) AS %[2]sdeals,
		(SELECT count(*) FROM deals ta2 JOIN listings tl2 ON tl2.id = ta2.listing_id
			WHERE ta2.status = 'completed' AND ta2.auto_completed AND (ta2.buyer_id = %[1]s OR tl2.seller_id = %[1]s)) AS %[2]sauto_deals,
		(SELECT count(*) FROM deals tm JOIN listings tl4 ON tl4.id = tm.listing_id
			WHERE tm.status = 'completed' AND tm.met AND (tm.buyer_id = %[1]s OR tl4.seller_id = %[1]s)) AS %[2]smet_deals,
		(SELECT count(*) FROM deals tr2 JOIN listings tl3 ON tl3.id = tr2.listing_id
			WHERE tr2.buyer_id = %[1]s OR tl3.seller_id = %[1]s) AS %[2]sreservations,
		(SELECT count(*) FROM deals tc JOIN listings tcl ON tcl.id = tc.listing_id
			WHERE tc.status = 'cancelled' AND CASE WHEN tc.cancelled_for_price THEN tcl.seller_id ELSE tc.cancelled_by END = %[1]s) AS %[2]scancelled,
		(SELECT jsonb_build_object('title', tsc.title, 'since', tsm.joined_at) FROM memberships tsm
			JOIN memberships tsv ON tsv.community_id = tsm.community_id AND tsv.user_id = @viewer AND tsv.status = 'active'
			JOIN communities tsc ON tsc.id = tsm.community_id
			WHERE tsm.user_id = %[1]s AND tsm.status = 'active'
			ORDER BY tsm.joined_at, tsm.community_id LIMIT 1) AS %[2]stenure,
		(SELECT count(*) FROM listings ta WHERE ta.seller_id = %[1]s AND ta.status IN ('active', 'reserved')) AS %[2]slistings,
		(SELECT count(*) FROM reviews tr WHERE tr.target_id = %[1]s AND tr.positive) AS %[2]spositive,
		(SELECT count(*) FROM reviews tn WHERE tn.target_id = %[1]s AND NOT tn.positive) AS %[2]snegative,
		vch_%[2]s.deals AS %[2]svoucher_deals, vch_%[2]s.positive AS %[2]svoucher_positive, vch_%[2]s.negative AS %[2]svoucher_negative,
		inv_%[2]s.n AS %[2]sinvitees_count, inv_%[2]s.deals AS %[2]sinvitees_deals, inv_%[2]s.violations AS %[2]sinvitees_violations`,
		subject, prefix, identityVisible(subject), markShown("pu_"+prefix))
}

// completedDeals counts the completed deals of the user id expression who.
func completedDeals(who string) string {
	return `(SELECT count(*) FROM deals cd JOIN listings cl ON cl.id = cd.listing_id
		WHERE cd.status = 'completed' AND NOT cd.auto_completed AND (cd.buyer_id = ` + who + ` OR cl.seller_id = ` + who + `))`
}

// personJoin joins the users row and the vouching aggregates for
// personColumns. Only the nearest level of the invitation tree counts, so a
// chain of fakes cannot inflate anyone's numbers.
func personJoin(subject, prefix string) string {
	return fmt.Sprintf(` JOIN users pu_%[2]s ON pu_%[2]s.id = %[1]s
		LEFT JOIN LATERAL (
			SELECT %[3]s AS deals,
				(SELECT count(*) FROM reviews vr WHERE vr.target_id = vm.invited_by AND vr.positive) AS positive,
				(SELECT count(*) FROM reviews vr WHERE vr.target_id = vm.invited_by AND NOT vr.positive) AS negative
			FROM memberships vm
			JOIN memberships vv ON vv.community_id = vm.community_id AND vv.user_id = @viewer AND vv.status = 'active'
			WHERE vm.user_id = %[1]s AND vm.invited_by IS NOT NULL AND vm.invited_by <> %[1]s
			ORDER BY 1 DESC, vm.invited_by
			LIMIT 1
		) vch_%[2]s ON true
		LEFT JOIN LATERAL (
			SELECT count(*) AS n,
				CAST(coalesce(sum(%[4]s), 0) AS bigint) AS deals,
				CAST(coalesce(sum(
					(CASE WHEN iu.banned_at IS NOT NULL THEN 1 ELSE 0 END)
					+ (SELECT count(*) FROM memberships ism WHERE ism.user_id = ix.uid AND ism.suspended_at IS NOT NULL)
					+ (SELECT count(*) FROM listings ihl WHERE ihl.seller_id = ix.uid AND ihl.status = 'hidden')), 0) AS bigint) AS violations
			FROM (SELECT DISTINCT im.user_id AS uid FROM memberships im
				WHERE im.invited_by = %[1]s AND im.user_id <> %[1]s AND im.status <> 'pending') ix
			JOIN users iu ON iu.id = ix.uid
		) inv_%[2]s ON true `, subject, prefix, completedDeals("vm.invited_by"), completedDeals("ix.uid"))
}

// PersonFor loads one person as seen by viewer. (CAST rather than ::bigint:
// gorm does not recognise a named parameter followed by "::".)
func (db *DB) PersonFor(ctx context.Context, subject, viewer int64) (Person, error) {
	var rows []struct {
		P Person `gorm:"embedded;embeddedPrefix:p_"`
	}
	err := db.Gorm.WithContext(ctx).Raw(`SELECT `+personColumns("CAST(@subject AS bigint)", "p_")+` FROM (SELECT 1) one`+personJoin("CAST(@subject AS bigint)", "p_"),
		map[string]any{"subject": subject, "viewer": viewer}).Scan(&rows).Error
	if err != nil {
		return Person{}, translate(err, "load person")
	}
	if len(rows) == 0 {
		return Person{}, ErrNotFound
	}
	return rows[0].P, nil
}

// IdentityVisible reports whether viewer may see subject's name and avatar.
func (db *DB) IdentityVisible(ctx context.Context, viewer, subject int64) (bool, error) {
	var ok bool
	err := db.Gorm.WithContext(ctx).Raw(`SELECT `+identityVisible("CAST(@subject AS bigint)"), map[string]any{"subject": subject, "viewer": viewer}).Scan(&ok).Error
	return ok, translate(err, "check identity visibility")
}
