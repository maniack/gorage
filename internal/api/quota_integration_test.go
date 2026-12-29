//go:build integration

package api

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/maniack/gorage/internal/app"
)

type quotaView struct {
	InviteQuota bool `json:"invite_quota"`
	Invites     *struct {
		Allowance int        `json:"allowance"`
		Used      int        `json:"used"`
		Left      int        `json:"left"`
		NextAt    *time.Time `json:"next_at"`
	} `json:"invites"`
}

func (m *market) quota(tg int64) quotaView {
	m.t.Helper()
	var q quotaView
	m.expect(m.do("GET", fmt.Sprintf("/communities/%d", m.maple), m.tok[tg], nil), 200).decode(m.t, &q)
	return q
}

// relogin replaces tg's session after the clock jumped past its lifetime.
func (m *market) relogin(tg int64) {
	m.t.Helper()
	m.tok[tg] = m.devSignIn(tg).Token
}

func (m *market) left(tg int64) int {
	m.t.Helper()
	q := m.quota(tg)
	if q.Invites == nil {
		return -1 // not limited
	}
	return q.Invites.Left
}

// completedDeal: seller sells buyer a fresh Maple listing; returns the deal id.
func (m *market) completedDeal(seller, buyer int64) int64 {
	m.t.Helper()
	m.deals++
	l := m.create(seller, map[string]any{"title": fmt.Sprintf("Deal item %d", m.deals)})
	m.start(buyer, l.ID, map[string]any{"body": "mine"})
	var d deal
	m.expect(m.reserve(seller, l.ID, buyer, nil), 201).decode(m.t, &d)
	m.complete(d.ID, seller, buyer)
	return d.ID
}

func (m *market) review(dealID, author int64, positive bool) {
	m.t.Helper()
	m.expect(m.do("POST", fmt.Sprintf("/deals/%d/review", dealID), m.tok[author], map[string]any{"positive": positive}), 201)
}

// In the market fixture Maple has Anna (owner), Boris and Clara (both invited
// by Anna) — three active members.
func quotaMarket(t *testing.T) *market {
	m := newMarket(t)
	m.communities.SetInviteQuota(app.QuotaConfig{Base: 2, Cap: 5, Window: 30 * 24 * time.Hour, FreeMembers: 4, Penalty: 30 * 24 * time.Hour})
	return m
}

func TestInviteQuotaIsOffByDefaultAndOwnerOnly(t *testing.T) {
	m := quotaMarket(t)
	m.invitedBy(tgBoris, tgDmitry) // 4 active members now
	if q := m.quota(tgBoris); q.InviteQuota || q.Invites != nil {
		t.Fatalf("quota is on by default: %+v", q)
	}
	m.expect(m.do("PATCH", fmt.Sprintf("/communities/%d", m.maple), m.tok[tgBoris], `{"invite_quota":true}`), 403)
	m.expect(m.do("PATCH", fmt.Sprintf("/communities/%d", m.maple), m.tok[tgAnna], `{"invite_quota":true}`), 200)
	if q := m.quota(tgBoris); !q.InviteQuota || q.Invites == nil || q.Invites.Allowance != 2 || q.Invites.Used != 1 {
		t.Errorf("Boris after enabling: %+v", q.Invites)
	}
	// Owners and moderators are exempt.
	if q := m.quota(tgAnna); q.Invites != nil {
		t.Errorf("the owner is limited: %+v", q.Invites)
	}
	m.expect(m.setMember(tgAnna, tgClara, `{"role":"moderator"}`, false), 200)
	if m.left(tgClara) != -1 {
		t.Error("a moderator is limited")
	}
}

func TestInviteQuotaLetsYoungCommunitiesGrow(t *testing.T) {
	m := quotaMarket(t)
	m.expect(m.do("PATCH", fmt.Sprintf("/communities/%d", m.maple), m.tok[tgAnna], `{"invite_quota":true}`), 200)
	// 3 active members < 4: no limit yet, whatever Boris has done.
	if m.left(tgBoris) != -1 {
		t.Fatal("limited below the free-growth threshold")
	}
	m.invitedBy(tgBoris, tgDmitry)
	m.invitedBy(tgBoris, tgGleb) // the 5th member; the quota applies from now
	q := m.quota(tgBoris)
	if q.Invites == nil || q.Invites.Used != 2 || q.Invites.Left != 0 {
		t.Fatalf("after the threshold, joins within the window count: %+v", q.Invites)
	}
}

func TestInviteQuotaIsSpentOnJoining(t *testing.T) {
	m := quotaMarket(t)
	m.invitedBy(tgAnna, tgEmma) // 4 members: the quota applies
	m.expect(m.do("PATCH", fmt.Sprintf("/communities/%d", m.maple), m.tok[tgAnna], `{"invite_quota":true}`), 200)
	start := m.clock.Now()

	// Links cost nothing until someone joins.
	a, b, c := m.invite(tgBoris, nil), m.invite(tgBoris, nil), m.invite(tgBoris, nil)
	if m.left(tgBoris) != 2 {
		t.Fatalf("links spent the quota: left %d", m.left(tgBoris))
	}
	m.join(tgDmitry, a.Code)
	m.clock.Advance(time.Hour)
	m.join(tgGleb, b.Code)
	q := m.quota(tgBoris).Invites
	if q.Used != 2 || q.Left != 0 || q.NextAt == nil || !q.NextAt.Equal(start.Add(30*24*time.Hour)) {
		t.Fatalf("after two joins: %+v (want next at %v)", q, start.Add(30*24*time.Hour))
	}
	// An exhausted inviter's links are unusable, and no new ones are issued.
	if code := m.do("POST", "/invites/"+c.Code+"/accept", m.tok[tgHanna], nil); code.status != 410 {
		t.Errorf("accept over the quota: %d", code.status)
	}
	m.expect(m.do("GET", "/invites/"+c.Code, m.tok[tgHanna], nil), 410)
	resp := m.do("POST", fmt.Sprintf("/communities/%d/invites", m.maple), m.tok[tgBoris], map[string]any{})
	if m.expect(resp, 409); resp.errorCode(t) != CodeQuotaExhausted {
		t.Errorf("code %q", resp.errorCode(t))
	}
	// The window rolls: after it, both come back.
	m.clock.Advance(30*24*time.Hour + time.Minute)
	m.relogin(tgBoris)
	if m.left(tgBoris) != 2 {
		t.Errorf("after the window: left %d", m.left(tgBoris))
	}
}

func TestConcurrentJoinsCannotExceedTheQuota(t *testing.T) {
	m := quotaMarket(t)
	m.invitedBy(tgAnna, tgEmma)
	m.expect(m.do("PATCH", fmt.Sprintf("/communities/%d", m.maple), m.tok[tgAnna], `{"invite_quota":true}`), 200)
	m.invitedBy(tgBoris, tgDmitry) // 1 left
	a, b := m.invite(tgBoris, nil), m.invite(tgBoris, nil)
	var wg sync.WaitGroup
	statuses := make([]int, 2)
	for i, try := range []struct {
		tg   int64
		code string
	}{{tgHanna, a.Code}, {tgIvan, b.Code}} {
		wg.Go(func() { statuses[i] = m.do("POST", "/invites/"+try.code+"/accept", m.tok[try.tg], nil).status })
	}
	wg.Wait()
	if ok := statuses[0] == 200 && statuses[1] == 410 || statuses[0] == 410 && statuses[1] == 200; !ok {
		t.Errorf("statuses %v, want exactly one join", statuses)
	}
}

func TestPositiveReviewsRaiseTheQuotaFairly(t *testing.T) {
	m := quotaMarket(t)
	m.invitedBy(tgBoris, tgDmitry) // Boris's invitee; 4 members
	m.expect(m.do("PATCH", fmt.Sprintf("/communities/%d", m.maple), m.tok[tgAnna], `{"invite_quota":true}`), 200)
	allowance := func() int { m.t.Helper(); return m.quota(tgBoris).Invites.Allowance }
	if allowance() != 2 {
		t.Fatalf("base %d", allowance())
	}
	// Clara (unrelated) praises Boris as a buyer: +1.
	m.review(m.completedDeal(tgClara, tgBoris), tgClara, true)
	if allowance() != 3 {
		t.Fatalf("after a buyer review: %d", allowance())
	}
	// The same author again in the window, a negative review, his invitee and
	// his inviter: nothing.
	m.review(m.completedDeal(tgBoris, tgClara), tgClara, true)
	m.review(m.completedDeal(tgBoris, tgDmitry), tgDmitry, true)
	m.review(m.completedDeal(tgBoris, tgAnna), tgAnna, true)
	m.invitedBy(tgAnna, tgGleb)
	m.review(m.completedDeal(tgBoris, tgGleb), tgGleb, false)
	if allowance() != 3 {
		t.Errorf("farmed reviews counted: %d", allowance())
	}
	// Bonuses stop at the cap.
	m.communities.SetInviteQuota(app.QuotaConfig{Base: 2, Cap: 2, Window: 30 * 24 * time.Hour, FreeMembers: 4, Penalty: 30 * 24 * time.Hour})
	if allowance() != 2 {
		t.Errorf("above the cap: %d", allowance())
	}
}

func TestAnInviteesViolationFreezesTheQuota(t *testing.T) {
	m := quotaMarket(t)
	m.invitedBy(tgAnna, tgEmma)
	m.expect(m.do("PATCH", fmt.Sprintf("/communities/%d", m.maple), m.tok[tgAnna], `{"invite_quota":true}`), 200)
	m.invitedBy(tgBoris, tgDmitry)
	now := m.clock.Now()
	m.expect(m.setMember(tgAnna, tgDmitry, `{"status":"suspended"}`, false), 200)
	q := m.quota(tgBoris).Invites
	if q.Allowance != 0 || q.Left != 0 || q.NextAt == nil || !q.NextAt.Equal(now.Add(30*24*time.Hour)) {
		t.Fatalf("after the invitee's suspension: %+v", q)
	}
	// Reinstating (a mistake) lifts it; rejecting a pending request never sets it.
	m.expect(m.setMember(tgAnna, tgDmitry, `{"status":"active"}`, false), 200)
	if m.left(tgBoris) != 1 {
		t.Errorf("after reinstating: left %d", m.left(tgBoris))
	}
	// A global ban of an invitee counts too, in any community.
	m.expect(m.do("PUT", fmt.Sprintf("/users/%d/ban", m.uid[tgDmitry]), m.tok[tgAnna], `{"reason":"fraud"}`), 204)
	if m.left(tgBoris) != 0 {
		t.Error("an invitee's ban did not freeze the quota")
	}
	m.clock.Advance(30*24*time.Hour + time.Minute)
	m.relogin(tgBoris)
	if m.left(tgBoris) != 2 {
		t.Errorf("after the penalty: left %d", m.left(tgBoris))
	}
}

type vouching struct {
	DisplayName *string `json:"display_name"`
	Trust       struct {
		Voucher *struct {
			Deals  int64 `json:"deals"`
			Rating *int  `json:"rating"`
		} `json:"voucher"`
		Invitees struct {
			Count      int64 `json:"count"`
			Deals      int64 `json:"deals"`
			Violations int64 `json:"violations"`
		} `json:"invitees"`
	} `json:"trust"`
}

func (m *market) vouching(viewer, subject int64) (vouching, string) {
	m.t.Helper()
	r := m.expect(m.do("GET", fmt.Sprintf("/users/%d", m.uid[subject]), m.tok[viewer], nil), 200)
	var v vouching
	r.decode(m.t, &v)
	return v, string(r.body)
}

func TestTrustCardShowsVouchingWithoutNames(t *testing.T) {
	m := newMarket(t)
	m.invitedBy(tgBoris, tgDmitry)

	// Gleb joins through Clara and looks at Dmitry: his voucher is Boris.
	m.invitedBy(tgClara, tgGleb)
	v, body := m.vouching(tgGleb, tgDmitry)
	if v.Trust.Voucher == nil || v.Trust.Voucher.Deals != 0 || v.Trust.Voucher.Rating != nil {
		t.Fatalf("voucher of a fresh member: %+v", v.Trust.Voucher)
	}
	if strings.Contains(body, "Boris") || strings.Contains(body, "Dmitry") {
		t.Errorf("the card leaks names: %s", body)
	}
	m.review(m.completedDeal(tgBoris, tgClara), tgClara, true)
	if v, _ = m.vouching(tgGleb, tgDmitry); v.Trust.Voucher.Deals != 1 || v.Trust.Voucher.Rating == nil || *v.Trust.Voucher.Rating != 100 {
		t.Errorf("voucher after a good deal: %+v", v.Trust.Voucher)
	}
	// Founders have no voucher.
	if v, _ = m.vouching(tgGleb, tgAnna); v.Trust.Voucher != nil {
		t.Errorf("the owner has a voucher: %+v", v.Trust.Voucher)
	}

	// Boris's invitees: Dmitry; his deals and violations count, one level only.
	m.completedDeal(tgDmitry, tgClara)
	m.invitedBy(tgDmitry, tgHanna)
	m.completedDeal(tgHanna, tgClara) // Hanna is Dmitry's invitee, not Boris's
	v, _ = m.vouching(tgGleb, tgBoris)
	if got := v.Trust.Invitees; got.Count != 1 || got.Deals != 1 || got.Violations != 0 {
		t.Errorf("Boris's invitees: %+v", got)
	}
	l := m.create(tgDmitry, map[string]any{"title": "Fake phone"})
	if err := m.db.Gorm.Exec(`UPDATE listings SET status = 'hidden' WHERE id = ?`, l.ID).Error; err != nil {
		t.Fatal(err)
	}
	m.expect(m.setMember(tgAnna, tgDmitry, `{"status":"suspended"}`, false), 200)
	v, _ = m.vouching(tgGleb, tgBoris)
	if got := v.Trust.Invitees.Violations; got != 2 {
		t.Errorf("violations %d, want 2 (a hidden listing and a suspension)", got)
	}
}
