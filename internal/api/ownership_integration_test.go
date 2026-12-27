//go:build integration

package api

import (
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"
)

func (f *fixture) offer(by, to int64) response {
	f.t.Helper()
	return f.do("POST", f.path("/ownership-offer"), f.tok[by], map[string]int64{"user_id": f.uid[to]})
}

func (f *fixture) offerSeenBy(tg int64) *ownershipOfferJSON {
	f.t.Helper()
	var c struct {
		OwnershipOffer *ownershipOfferJSON `json:"ownership_offer"`
	}
	f.expect(f.do("GET", f.path(""), f.tok[tg], nil), 200).decode(f.t, &c)
	return c.OwnershipOffer
}

func (f *fixture) told(template string) int64 {
	f.t.Helper()
	return column[int64](f.testAPI, `SELECT count(*) FROM outbox WHERE payload->>'template' = ?`, template)[0]
}

func (f *fixture) handOver(from, to int64) {
	f.t.Helper()
	f.expect(f.offer(from, to), 204)
	f.expect(f.do("POST", f.path("/ownership-offer/accept"), f.tok[to], nil), 204)
}

func TestOwnershipIsHandedOverByConsent(t *testing.T) {
	f := newFixture(t, "members")
	f.invitedBy(tgAnna, tgBoris)
	f.invitedBy(tgAnna, tgClara)
	accept, offer := f.path("/ownership-offer/accept"), f.path("/ownership-offer")

	f.expect(f.do("POST", offer, "", map[string]int64{"user_id": 1}), 401)
	f.expect(f.do("POST", accept, "", nil), 401)
	f.expect(f.do("DELETE", offer, "", nil), 401)
	f.expect(f.offer(tgBoris, tgClara), 403)
	f.expect(f.offer(tgFyodor, tgClara), 403) // an instance admin
	f.expect(f.offer(tgEmma, tgClara), 404)
	f.expect(f.offer(tgAnna, tgEmma), 404) // not a member
	f.expect(f.offer(tgAnna, tgAnna), 422)
	f.expect(f.do("POST", accept, f.tok[tgBoris], nil), 404) // nothing offered

	f.expect(f.offer(tgAnna, tgBoris), 204)
	f.expect(f.offer(tgAnna, tgClara), 409) // one at a time
	eq(t, "told", f.told("ownership_offer"), int64(1))
	eq(t, "seen by the owner", f.offerSeenBy(tgAnna).DisplayName, "Boris")
	eq(t, "seen by Boris", f.offerSeenBy(tgBoris).UserID, f.uid[tgBoris])
	eq(t, "seen by others", []bool{f.offerSeenBy(tgClara) == nil, f.offerSeenBy(tgFyodor) == nil}, []bool{true, true})
	eq(t, "the owner is still", f.members(tgAnna)[f.uid[tgAnna]].Role, "owner")
	f.expect(f.do("POST", accept, f.tok[tgAnna], nil), 403)
	f.expect(f.do("POST", accept, f.tok[tgClara], nil), 404)
	f.expect(f.do("DELETE", offer, f.tok[tgClara], nil), 404)
	f.expect(f.do("DELETE", offer, f.tok[tgFyodor], nil), 403)

	// Declined, withdrawn, expired.
	f.expect(f.do("DELETE", offer, f.tok[tgBoris], nil), 204)
	eq(t, "the owner hears", f.told("ownership_declined"), int64(1))
	f.expect(f.offer(tgAnna, tgBoris), 204)
	f.expect(f.do("DELETE", offer, f.tok[tgAnna], nil), 204)
	eq(t, "a withdrawal is not a refusal", f.told("ownership_declined"), int64(1))
	f.expect(f.do("POST", accept, f.tok[tgBoris], nil), 404)
	f.expect(f.offer(tgAnna, tgBoris), 204)
	f.clock.Advance(7 * 24 * time.Hour)
	eq(t, "expired", f.offerSeenBy(tgBoris) == nil, true)
	f.expect(f.do("POST", accept, f.tok[tgBoris], nil), 404)

	f.handOver(tgAnna, tgBoris) // an expired offer is no obstacle
	f.expect(f.do("POST", accept, f.tok[tgBoris], nil), 404)
	eq(t, "the previous owner hears", f.told("ownership_accepted"), int64(1))
	m := f.members(tgBoris)
	eq(t, "roles", []string{m[f.uid[tgAnna]].Role, m[f.uid[tgBoris]].Role, m[f.uid[tgClara]].Role}, []string{"moderator", "owner", "member"})
	eq(t, "the tree stays", *m[f.uid[tgBoris]].InvitedBy, f.uid[tgAnna])
	var rs struct{ Rescuers []rescuerJSON }
	f.expect(f.do("GET", f.path("/rescuers"), f.tok[tgBoris], nil), 200).decode(t, &rs)
	eq(t, "the previous owner is a rescuer", []any{len(rs.Rescuers), rs.Rescuers[1].UserID}, []any{2, f.uid[tgAnna]})

	// The rights went along.
	f.expect(f.do("PATCH", f.path(""), f.tok[tgAnna], map[string]string{"title": "Mine"}), 403)
	f.expect(f.setMember(tgAnna, tgBoris, `{"status":"suspended"}`, false), 403)
	f.expect(f.offer(tgAnna, tgClara), 403)
	f.expect(f.do("PATCH", f.path(""), f.tok[tgBoris], map[string]string{"title": "New"}), 200)
	f.expect(f.setMember(tgBoris, tgAnna, `{"role":"member"}`, false), 200)
	f.handOver(tgBoris, tgAnna) // and back
	eq(t, "back", f.members(tgAnna)[f.uid[tgAnna]].Role, "owner")
}

func TestOnlyActiveMembersBecomeOwners(t *testing.T) {
	f := newFixture(t, "approval")
	f.invitedBy(tgAnna, tgBoris)
	f.expect(f.setMember(tgAnna, tgBoris, `{"status":"active"}`, false), 200)
	f.invitedBy(tgBoris, tgClara)
	f.expect(f.offer(tgAnna, tgClara), 422) // pending
	f.expect(f.offer(tgAnna, tgBoris), 204)
	f.expect(f.setMember(tgAnna, tgBoris, `{"status":"suspended"}`, false), 200)
	f.expect(f.do("POST", f.path("/ownership-offer/accept"), f.tok[tgBoris], nil), 404) // no longer sees it
	f.expect(f.do("DELETE", f.path("/ownership-offer"), f.tok[tgAnna], nil), 204)
	f.expect(f.offer(tgAnna, tgBoris), 422)
	f.expect(f.setMember(tgAnna, tgBoris, `{"status":"active"}`, false), 200)
	f.sql(`UPDATE users SET banned_at = now() WHERE id = $1`, f.uid[tgBoris])
	f.expect(f.offer(tgAnna, tgBoris), 422)
}

// Whatever else happens at that moment, there is one active owner.
func TestAcceptingRacesWithModeration(t *testing.T) {
	f := newFixture(t, "members")
	f.invitedBy(tgAnna, tgBoris)
	owner, other := int64(tgAnna), int64(tgBoris)
	for range 15 {
		f.expect(f.offer(owner, other), 204)
		var wg sync.WaitGroup
		wg.Go(func() { f.do("POST", f.path("/ownership-offer/accept"), f.tok[other], nil) })
		wg.Go(func() { f.setMember(owner, other, `{"status":"suspended"}`, false) })
		wg.Go(func() { f.setMember(owner, other, `{"role":"moderator"}`, false) })
		wg.Wait()
		eq(t, "active owners", column[int64](f.testAPI, `SELECT count(*) FROM memberships WHERE community_id = ? AND role = 'owner' AND status = 'active'`, f.cid)[0], int64(1))
		if column[int64](f.testAPI, `SELECT user_id FROM memberships WHERE community_id = ? AND role = 'owner'`, f.cid)[0] == f.uid[other] {
			owner, other = other, owner
			continue
		}
		f.expect(f.setMember(owner, other, `{"status":"active"}`, false), 200)
		f.expect(f.do("DELETE", f.path("/ownership-offer"), f.tok[owner], nil), 204)
	}
}

func TestBackupLearnsOfTheNewOwnerAtOnce(t *testing.T) {
	s, tg := copied(t)
	m, b := s.main, s.backup
	m.clock.Advance(time.Minute) // the hourly copy is not due
	b.clock.Advance(time.Minute)
	m.handOver(tgBoris, tgClara)
	s.copy()
	eq(t, "copying goes on with the previous owner's key", s.problem(), "")
	eq(t, "on the backup", []string{keptBy(b, tgClara)[0].Role, keptBy(b, tgBoris)[0].Role}, []string{"owner", "moderator"})

	// The previous owner is now a rescuer like any other: no question after an outage.
	s.outage()
	id := s.lead(tg, b, tgBoris)
	eq(t, "moved", s.movedTo(tgClara).Server != nil, true)
	eq(t, "nothing to repeat", len(s.movedTo(tgClara).Uncopied), 0)
	b.expect(b.do("PATCH", fmt.Sprintf("/communities/%d", id), b.tok[tgClara], map[string]string{"title": "Hers"}), 200)
	if r := m.offer(tgClara, tgBoris); r.status != 409 || r.errorCode(t) != CodeMoved {
		t.Errorf("an offer in a moved community: %d %s", r.status, r.body)
	}
}

func TestPreviousOwnersSwitchWithAnOldCopyNeedsTheNewOwner(t *testing.T) {
	for _, dismissed := range []bool{false, true} {
		t.Run(fmt.Sprint("dismissed ", dismissed), func(t *testing.T) {
			s, tg := copied(t)
			m, b := s.main, s.backup
			m.clock.Advance(time.Minute)
			b.clock.Advance(time.Minute)
			m.handOver(tgBoris, tgClara)
			if dismissed {
				m.expect(m.do("DELETE", m.path("/rescuers/%d", m.uid[tgBoris]), m.tok[tgClara], nil), 204)
			}
			s.outage() // before the backup heard of it

			s.lead(tg, b, tgBoris)
			m.greet()
			eq(t, "still here", s.movedTo(tgClara).Server, (*serverJSON)(nil))
			var c struct {
				By            string
				ByOwner       bool `json:"by_owner"`
				OwnerOutdated bool `json:"owner_outdated"`
			}
			m.expect(m.do("GET", m.path("/lead-claim"), m.tok[tgBoris], nil), 403)
			m.expect(m.do("GET", m.path("/lead-claim"), m.tok[tgClara], nil), 200).decode(t, &c)
			eq(t, "claim", []any{c.By, c.ByOwner, c.OwnerOutdated}, []any{"Boris", false, true})
			m.expect(m.do("POST", m.path("/lead-claim"), m.tok[tgClara], map[string]bool{"accept": true}), 204)
			// The new server has the previous owner; the new one is told so.
			told := func(who int64) bool {
				return slices.Contains(s.movedTo(who).Uncopied, uncopiedJSON{Kind: "ownership", ID: m.cid, Title: "Book Club", Count: 1})
			}
			eq(t, "told to repeat it", []bool{told(tgClara), told(tgBoris)}, []bool{true, false})
		})
	}
}
