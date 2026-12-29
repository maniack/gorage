//go:build integration

package api

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/maniack/gorage/internal/app"
)

const (
	tgAnna   = 100001 // instance admin
	tgBoris  = 100002
	tgClara  = 100003
	tgDmitry = 100004
	tgEmma   = 100005
	tgFyodor = 100006 // instance admin, not a member of the test community
	tgGleb   = 100007
	tgHanna  = 100008
	tgIvan   = 100009
)

type community struct {
	ID           int64  `json:"id"`
	Moved        bool   `json:"moved"`
	Slug         string `json:"slug"`
	Title        string `json:"title"`
	InvitePolicy string `json:"invite_policy"`
	MemberCount  int    `json:"member_count"`
	Membership   *struct {
		Role     string    `json:"role"`
		Status   string    `json:"status"`
		JoinedAt time.Time `json:"joined_at"`
	} `json:"membership"`
}

type member struct {
	UserID      int64  `json:"user_id"`
	DisplayName string `json:"display_name"`
	Role        string `json:"role"`
	Status      string `json:"status"`
	InvitedBy   *int64 `json:"invited_by"`
	InviteUID   string `json:"invite_uid"`
}

type invite struct {
	Code  string `json:"code"`
	UID   string `json:"uid"`
	Uses  int    `json:"uses"`
	State string `json:"state"`
}

// fixture: a community owned by Anna and signed-in tokens for everyone.
type fixture struct {
	*testAPI
	tok map[int64]string // tg_id → token
	uid map[int64]int64  // tg_id → user id
	cid int64
}

func newFixture(t *testing.T, policy string) *fixture {
	t.Helper()
	f := &fixture{
		testAPI: newTestAPI(t, app.AuthConfig{DevUsers: devUsers, AdminTgIDs: []int64{tgAnna, tgFyodor}}),
		tok:     map[int64]string{}, uid: map[int64]int64{},
	}
	for _, u := range devUsers {
		s := f.devSignIn(u.TgID)
		f.tok[u.TgID], f.uid[u.TgID] = s.Token, s.User.ID
	}
	var c community
	f.expect(f.do("POST", "/communities", f.tok[tgAnna], map[string]string{"slug": "maple-house", "title": "Maple House", "invite_policy": policy}), 201).decode(t, &c)
	f.cid = c.ID
	return f
}

func (f *fixture) path(format string, args ...any) string {
	return fmt.Sprintf("/communities/%d"+format, append([]any{f.cid}, args...)...)
}

func (f *fixture) invite(by int64, body any) invite {
	f.t.Helper()
	if body == nil {
		body = map[string]any{}
	}
	var inv invite
	f.expect(f.do("POST", f.path("/invites"), f.tok[by], body), 201).decode(f.t, &inv)
	return inv
}

func (f *fixture) join(tg int64, code string) string {
	f.t.Helper()
	var out struct{ Membership struct{ Status string } }
	f.expect(f.do("POST", "/invites/"+code+"/accept", f.tok[tg], nil), 200).decode(f.t, &out)
	return out.Membership.Status
}

// invitedBy makes tg join through an invite created by inviter.
func (f *fixture) invitedBy(inviter, tg int64) {
	f.t.Helper()
	f.join(tg, f.invite(inviter, nil).Code)
}

func (f *fixture) members(tg int64) map[int64]member {
	f.t.Helper()
	var out struct{ Members []member }
	f.expect(f.do("GET", f.path("/members"), f.tok[tg], nil), 200).decode(f.t, &out)
	m := map[int64]member{}
	for _, x := range out.Members {
		m[x.UserID] = x
	}
	return m
}

func (f *fixture) setMember(by, target int64, body string, cascade bool) response {
	f.t.Helper()
	q := ""
	if cascade {
		q = "?cascade=true"
	}
	return f.do("PATCH", f.path("/members/%d%s", f.uid[target], q), f.tok[by], body)
}

func TestCreateCommunity(t *testing.T) {
	f := newFixture(t, "members")
	var c community
	f.expect(f.do("GET", f.path(""), f.tok[tgAnna], nil), 200).decode(t, &c)
	if c.Slug != "maple-house" || c.MemberCount != 1 || c.Membership == nil || c.Membership.Role != "owner" || c.InvitePolicy != "members" {
		t.Errorf("community %+v", c)
	}

	for _, tc := range []struct {
		name   string
		tg     int64
		body   string
		status int
		code   string
	}{
		{"not an admin", tgBoris, `{"slug":"other","title":"Other"}`, 403, CodeForbidden},
		{"taken slug", tgAnna, `{"slug":"maple-house","title":"Again"}`, 409, CodeConflict},
		{"bad slug", tgAnna, `{"slug":"Maple House","title":"X"}`, 422, CodeValidation},
		{"short slug", tgAnna, `{"slug":"ab","title":"X"}`, 422, CodeValidation},
		{"empty title", tgAnna, `{"slug":"empty","title":"   "}`, 422, CodeValidation},
		{"bad policy", tgAnna, `{"slug":"policy","title":"X","invite_policy":"anyone"}`, 422, CodeValidation},
		{"unknown field", tgAnna, `{"slug":"field","title":"X","owner":1}`, 400, CodeInvalidRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if code := f.expect(f.do("POST", "/communities", f.tok[tc.tg], tc.body), tc.status).errorCode(t); code != tc.code {
				t.Errorf("code %q, want %q", code, tc.code)
			}
		})
	}
	f.expect(f.do("POST", "/communities", "", `{"slug":"anon","title":"X"}`), 401)
}

func TestCommunityVisibility(t *testing.T) {
	f := newFixture(t, "members")
	// A non-member cannot tell the community exists.
	for _, p := range []string{"", "/members", "/invites"} {
		if code := f.expect(f.do("GET", f.path(p), f.tok[tgBoris], nil), 404).errorCode(t); code != CodeNotFound {
			t.Errorf("%s: code %q", p, code)
		}
	}
	f.expect(f.do("POST", f.path("/invites"), f.tok[tgBoris], `{}`), 404)
	f.expect(f.do("PATCH", f.path(""), f.tok[tgBoris], `{"title":"Mine"}`), 404)
	f.expect(f.do("GET", "/communities/999999", f.tok[tgAnna], nil), 404)
	f.expect(f.do("GET", "/communities/abc", f.tok[tgAnna], nil), 404)
	f.expect(f.do("GET", f.path(""), "", nil), 401)

	// An instance admin who is not a member can look, but not act as a member.
	var c community
	f.expect(f.do("GET", f.path(""), f.tok[tgFyodor], nil), 200).decode(t, &c)
	if c.Membership != nil {
		t.Errorf("admin got a membership: %+v", c.Membership)
	}
	f.expect(f.do("POST", f.path("/invites"), f.tok[tgFyodor], `{}`), 403)

	var mine struct{ Communities []community }
	f.expect(f.do("GET", "/communities", f.tok[tgBoris], nil), 200).decode(t, &mine)
	if len(mine.Communities) != 0 {
		t.Errorf("non-member lists %+v", mine.Communities)
	}
	f.expect(f.do("GET", "/communities", f.tok[tgAnna], nil), 200).decode(t, &mine)
	if len(mine.Communities) != 1 || mine.Communities[0].Membership.JoinedAt.Year() < 2000 {
		t.Errorf("the owner lists %+v", mine.Communities)
	}
}

func TestInviteTreeAndListing(t *testing.T) {
	f := newFixture(t, "members")
	inv := f.invite(tgAnna, map[string]int{"max_uses": 5, "expires_in_hours": 48})

	// Anonymous preview of a valid invite.
	var pv struct {
		Community struct {
			Title       string `json:"title"`
			MemberCount int    `json:"member_count"`
		} `json:"community"`
		InviterName string    `json:"inviter_name"`
		ExpiresAt   time.Time `json:"expires_at"`
		Membership  *struct{} `json:"membership"`
	}
	f.expect(f.do("GET", "/invites/"+inv.Code, "", nil), 200).decode(t, &pv)
	if pv.Community.Title != "Maple House" || pv.InviterName != "Anna Admin" || pv.Membership != nil || pv.Community.MemberCount != 1 {
		t.Errorf("preview %+v", pv)
	}
	if want := f.clock.Now().Add(48 * time.Hour); !pv.ExpiresAt.Equal(want) {
		t.Errorf("expires_at %v, want %v", pv.ExpiresAt, want)
	}

	if st := f.join(tgBoris, inv.Code); st != "active" {
		t.Fatalf("status %q", st)
	}
	if st := f.join(tgBoris, inv.Code); st != "active" { // idempotent, does not use the invite again
		t.Fatalf("second accept: %q", st)
	}
	f.invitedBy(tgBoris, tgClara) // members policy: anyone can invite

	// The owner sees the whole tree; Clara only herself and her inviter (DESIGN §2).
	ms := f.members(tgAnna)
	want := map[int64]*int64{f.uid[tgAnna]: nil, f.uid[tgBoris]: &[]int64{f.uid[tgAnna]}[0], f.uid[tgClara]: &[]int64{f.uid[tgBoris]}[0]}
	if near := f.members(tgClara); len(near) != 2 || near[f.uid[tgBoris]].UserID == 0 || near[f.uid[tgClara]].UserID == 0 {
		t.Errorf("Clara sees %+v, want herself and Boris only", near)
	}
	if boris := f.members(tgBoris); len(boris) != 3 {
		t.Errorf("Boris sees %d members, want himself, his inviter and his invitee", len(boris))
	}
	if len(ms) != len(want) {
		t.Fatalf("members %+v", ms)
	}
	for uid, by := range want {
		if diff := cmp.Diff(by, ms[uid].InvitedBy); diff != "" {
			t.Errorf("invited_by of %d (-want +got):\n%s", uid, diff)
		}
	}

	// The member list never carries contacts.
	raw := f.do("GET", f.path("/members"), f.tok[tgClara], nil)
	for _, leak := range []string{"tg_id", "tg_username", "anna", "clara\""} {
		if strings.Contains(string(raw.body), leak) {
			t.Errorf("member list leaks %q: %s", leak, raw.body)
		}
	}

	// Invite lists: moderators see all, members their own.
	count := func(tg int64) int {
		var out struct{ Invites []invite }
		f.expect(f.do("GET", f.path("/invites"), f.tok[tg], nil), 200).decode(t, &out)
		return len(out.Invites)
	}
	if n := count(tgAnna); n != 2 {
		t.Errorf("owner sees %d invites", n)
	}
	if n := count(tgBoris); n != 1 {
		t.Errorf("Boris sees %d invites", n)
	}
	if n := count(tgClara); n != 0 {
		t.Errorf("Clara sees %d invites", n)
	}
	var list struct{ Invites []invite }
	f.expect(f.do("GET", f.path("/invites"), f.tok[tgAnna], nil), 200).decode(t, &list)
	for _, i := range list.Invites {
		if i.Code == inv.Code && i.Uses != 1 {
			t.Errorf("uses = %d, want 1", i.Uses)
		}
	}

	var mine struct{ Communities []community }
	f.expect(f.do("GET", "/communities", f.tok[tgClara], nil), 200).decode(t, &mine)
	if len(mine.Communities) != 1 || mine.Communities[0].MemberCount != 3 || mine.Communities[0].Membership.Role != "member" {
		t.Errorf("Clara's communities %+v", mine.Communities)
	}
}

func TestInvitePolicies(t *testing.T) {
	t.Run("moderators", func(t *testing.T) {
		f := newFixture(t, "members")
		f.invitedBy(tgAnna, tgBoris)
		code := f.invite(tgBoris, nil).Code
		f.expect(f.do("PATCH", f.path(""), f.tok[tgAnna], `{"invite_policy":"moderators"}`), 200)
		f.expect(f.do("POST", f.path("/invites"), f.tok[tgBoris], `{}`), 403)
		// Boris's earlier invite stops working under the new policy.
		f.expect(f.do("GET", "/invites/"+code, "", nil), 410)
		f.expect(f.do("POST", "/invites/"+code+"/accept", f.tok[tgClara], nil), 410)
		// After promotion it works again.
		f.expect(f.setMember(tgAnna, tgBoris, `{"role":"moderator"}`, false), 200)
		f.join(tgClara, code)
	})

	t.Run("approval", func(t *testing.T) {
		f := newFixture(t, "approval")
		if st := f.join(tgBoris, f.invite(tgAnna, nil).Code); st != "pending" {
			t.Fatalf("the owner's invitee is %q, want pending: approval applies to everyone", st)
		}
		f.expect(f.setMember(tgAnna, tgBoris, `{"status":"active"}`, false), 200)
		code := f.invite(tgBoris, nil).Code
		if st := f.join(tgClara, code); st != "pending" {
			t.Fatalf("status %q, want pending", st)
		}
		// A pending member sees the community but not its members.
		var c community
		f.expect(f.do("GET", f.path(""), f.tok[tgClara], nil), 200).decode(t, &c)
		if c.Membership.Status != "pending" || c.MemberCount != 2 {
			t.Errorf("pending view %+v", c)
		}
		f.expect(f.do("GET", f.path("/members"), f.tok[tgClara], nil), 403)
		f.expect(f.do("POST", f.path("/invites"), f.tok[tgClara], `{}`), 403)
		// Members do not see pending people; moderators do and approve them.
		if _, ok := f.members(tgBoris)[f.uid[tgClara]]; ok {
			t.Error("a member sees a pending member")
		}
		if f.members(tgAnna)[f.uid[tgClara]].Status != "pending" {
			t.Error("the owner does not see the pending member")
		}
		f.expect(f.setMember(tgBoris, tgClara, `{"status":"active"}`, false), 403)
		f.expect(f.setMember(tgAnna, tgClara, `{"status":"active"}`, false), 200)
		f.expect(f.do("GET", f.path("/members"), f.tok[tgClara], nil), 200)
	})
}

func TestInviteLimits(t *testing.T) {
	f := newFixture(t, "members")
	single := f.invite(tgAnna, map[string]int{"max_uses": 1})
	f.join(tgBoris, single.Code)
	f.expect(f.do("POST", "/invites/"+single.Code+"/accept", f.tok[tgClara], nil), 410)

	short := f.invite(tgAnna, map[string]int{"expires_in_hours": 1})
	f.clock.Advance(time.Hour)
	if code := f.expect(f.do("POST", "/invites/"+short.Code+"/accept", f.tok[tgClara], nil), 410).errorCode(t); code != CodeInviteUnavailable {
		t.Errorf("code %q", code)
	}

	revoked := f.invite(tgAnna, nil)
	f.expect(f.do("DELETE", "/invites/"+revoked.Code, f.tok[tgBoris], nil), 403) // a member, not the creator
	f.expect(f.do("DELETE", "/invites/"+revoked.Code, f.tok[tgClara], nil), 404) // not a member
	f.expect(f.do("DELETE", "/invites/"+revoked.Code, f.tok[tgAnna], nil), 204)
	f.expect(f.do("POST", "/invites/"+revoked.Code+"/accept", f.tok[tgClara], nil), 410)

	own := f.invite(tgBoris, nil)
	f.expect(f.do("DELETE", "/invites/"+own.Code, f.tok[tgBoris], nil), 204) // creators revoke their own

	f.expect(f.do("GET", "/invites/aaaaaaaaaaaaaaaa", "", nil), 404)
	f.expect(f.do("GET", "/invites/not-a-code", "", nil), 404)
	f.expect(f.do("POST", "/invites/aaaaaaaaaaaaaaaa/accept", f.tok[tgClara], nil), 404)
	f.expect(f.do("POST", "/invites/"+own.Code+"/accept", "", nil), 401)
	f.expect(f.do("GET", "/invites/"+own.Code, "Bearer-less garbage", nil), 401)

	// Zero means "use the default"; these are out of range.
	for _, body := range []string{`{"max_uses":-1}`, `{"max_uses":101}`, `{"expires_in_hours":721}`, `{"expires_in_hours":-2}`} {
		f.expect(f.do("POST", f.path("/invites"), f.tok[tgAnna], body), 422)
	}
}

func TestConcurrentAcceptOfLastUse(t *testing.T) {
	f := newFixture(t, "members")
	code := f.invite(tgAnna, map[string]int{"max_uses": 1}).Code
	var wg sync.WaitGroup
	statuses := make([]int, 2)
	for i, tg := range []int64{tgBoris, tgClara} {
		wg.Go(func() { statuses[i] = f.do("POST", "/invites/"+code+"/accept", f.tok[tg], nil).status })
	}
	wg.Wait()
	ok, gone := 0, 0
	for _, s := range statuses {
		switch s {
		case 200:
			ok++
		case 410:
			gone++
		}
	}
	if ok != 1 || gone != 1 {
		t.Fatalf("statuses %v, want one 200 and one 410", statuses)
	}
}

func TestRolesAndModeration(t *testing.T) {
	f := newFixture(t, "members")
	f.invitedBy(tgAnna, tgBoris)
	f.invitedBy(tgAnna, tgClara)
	f.invitedBy(tgClara, tgDmitry)

	f.expect(f.setMember(tgBoris, tgClara, `{"role":"moderator"}`, false), 403) // members cannot moderate
	f.expect(f.setMember(tgAnna, tgBoris, `{"role":"moderator"}`, false), 200)
	f.expect(f.setMember(tgBoris, tgClara, `{"role":"moderator"}`, false), 403) // only the owner changes roles
	f.expect(f.setMember(tgAnna, tgClara, `{"role":"owner"}`, false), 422)
	f.expect(f.setMember(tgBoris, tgAnna, `{"status":"suspended"}`, false), 403) // nobody acts on the owner
	f.expect(f.setMember(tgAnna, tgAnna, `{"status":"suspended"}`, false), 403)  // or on themselves
	f.expect(f.setMember(tgBoris, tgBoris, `{"status":"suspended"}`, false), 403)
	f.expect(f.setMember(tgAnna, tgDmitry, `{"status":"pending"}`, false), 422) // no going back to pending
	f.expect(f.setMember(tgAnna, tgDmitry, `{"role":"member"}`, true), 422)     // cascade needs suspension
	f.expect(f.setMember(tgAnna, tgDmitry, `{}`, false), 422)
	f.expect(f.do("PATCH", f.path("/members/%d", 999999), f.tok[tgAnna], `{"status":"suspended"}`), 404)
	f.expect(f.do("PATCH", f.path("/members/%d?cascade=maybe", f.uid[tgDmitry]), f.tok[tgAnna], `{"status":"suspended"}`), 400)

	// Moderators suspend and reinstate members, but not other moderators.
	f.expect(f.setMember(tgAnna, tgClara, `{"role":"moderator"}`, false), 200)
	f.expect(f.setMember(tgBoris, tgClara, `{"status":"suspended"}`, false), 403)
	f.expect(f.setMember(tgBoris, tgDmitry, `{"status":"suspended"}`, false), 200)

	// A suspended member loses access, cannot rejoin, and their invites stop working.
	f.expect(f.do("GET", f.path(""), f.tok[tgDmitry], nil), 404)
	f.expect(f.do("POST", "/invites/"+f.invite(tgAnna, nil).Code+"/accept", f.tok[tgDmitry], nil), 403)
	f.expect(f.setMember(tgBoris, tgDmitry, `{"status":"active"}`, false), 200)
	code := f.invite(tgDmitry, nil).Code
	f.expect(f.setMember(tgBoris, tgDmitry, `{"status":"suspended"}`, false), 200)
	f.expect(f.do("GET", "/invites/"+code, "", nil), 410)

	// Community settings belong to the owner.
	f.expect(f.do("PATCH", f.path(""), f.tok[tgBoris], `{"title":"Mod's"}`), 403)
	f.expect(f.do("PATCH", f.path(""), f.tok[tgAnna], `{"title":""}`), 422)
	var c community
	f.expect(f.do("PATCH", f.path(""), f.tok[tgAnna], `{"title":"Maple House 12"}`), 200).decode(t, &c)
	if c.Title != "Maple House 12" || c.Slug != "maple-house" {
		t.Errorf("after patch %+v", c)
	}
}

func TestCascadeSuspension(t *testing.T) {
	// Anna → Boris → Clara → Dmitry; Boris → Emma; Anna → Gleb (moderator).
	f := newFixture(t, "members")
	f.invitedBy(tgAnna, tgBoris)
	f.invitedBy(tgBoris, tgClara)
	f.invitedBy(tgClara, tgDmitry)
	f.invitedBy(tgBoris, tgEmma)
	f.invitedBy(tgAnna, tgGleb)
	f.expect(f.setMember(tgAnna, tgGleb, `{"role":"moderator"}`, false), 200)

	t.Run("a moderator skips moderators but walks through them", func(t *testing.T) {
		f.expect(f.setMember(tgAnna, tgClara, `{"role":"moderator"}`, false), 200)
		var out struct{ Cascaded []int64 }
		f.expect(f.setMember(tgGleb, tgBoris, `{"status":"suspended"}`, true), 200).decode(t, &out)
		want := []int64{f.uid[tgDmitry], f.uid[tgEmma]}
		if diff := cmp.Diff(want, out.Cascaded); diff != "" {
			t.Errorf("cascaded (-want +got):\n%s", diff)
		}
		ms := f.members(tgAnna)
		for tg, st := range map[int64]string{tgBoris: "suspended", tgClara: "active", tgDmitry: "suspended", tgEmma: "suspended", tgGleb: "active", tgAnna: "active"} {
			if got := ms[f.uid[tg]].Status; got != st {
				t.Errorf("%d: %s, want %s", tg, got, st)
			}
		}
	})

	t.Run("the owner's cascade covers moderators too", func(t *testing.T) {
		for _, tg := range []int64{tgBoris, tgDmitry, tgEmma} {
			f.expect(f.setMember(tgAnna, tg, `{"status":"active"}`, false), 200)
		}
		var out struct{ Cascaded []int64 }
		f.expect(f.setMember(tgAnna, tgBoris, `{"status":"suspended"}`, true), 200).decode(t, &out)
		want := []int64{f.uid[tgClara], f.uid[tgDmitry], f.uid[tgEmma]}
		if diff := cmp.Diff(want, out.Cascaded); diff != "" {
			t.Errorf("cascaded (-want +got):\n%s", diff)
		}
		if f.members(tgAnna)[f.uid[tgGleb]].Status != "active" {
			t.Error("cascade reached outside the subtree")
		}
	})
}

func TestMembersCarryTheInviteTheyCameBy(t *testing.T) {
	f := newFixture(t, "members")
	first, second := f.invite(tgAnna, nil), f.invite(tgAnna, nil)
	if first.UID == "" || first.UID == second.UID || strings.Contains(first.Code, strings.ToLower(first.UID)) {
		t.Fatalf("uids %q and %q, code %q", first.UID, second.UID, first.Code)
	}
	f.join(tgBoris, first.Code)
	f.join(tgClara, first.Code)
	f.join(tgDmitry, second.Code)
	f.join(tgBoris, second.Code) // already a member: stays under the first one
	own := f.invite(tgBoris, nil)
	f.join(tgEmma, own.Code)

	for _, tc := range []struct {
		name   string
		viewer int64
		want   map[int64]string
	}{
		{"the owner sees every invite", tgAnna, map[int64]string{tgAnna: "", tgBoris: first.UID, tgClara: first.UID, tgDmitry: second.UID, tgEmma: own.UID}},
		{"an inviter sees theirs and their invitees'", tgBoris, map[int64]string{tgAnna: "", tgBoris: first.UID, tgEmma: own.UID}},
		{"an invitee does not see how their inviter got in", tgEmma, map[int64]string{tgBoris: "", tgEmma: own.UID}},
	} {
		got, want := map[int64]string{}, map[int64]string{}
		for id, m := range f.members(tc.viewer) {
			got[id] = m.InviteUID
		}
		for tg, uid := range tc.want {
			want[f.uid[tg]] = uid
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("%s (-want +got):\n%s", tc.name, diff)
		}
	}

	// The code admits people; the number must not.
	raw := string(f.do("GET", f.path("/members"), f.tok[tgAnna], nil).body)
	for _, code := range []string{first.Code, second.Code, own.Code} {
		if strings.Contains(raw, code) {
			t.Errorf("the member list leaks an invite code: %s", raw)
		}
	}
	f.expect(f.do("POST", "/invites/"+first.UID+"/accept", f.tok[tgGleb], nil), 404)
	f.expect(f.do("POST", "/invites/"+strings.ToLower(first.UID)+"/accept", f.tok[tgGleb], nil), 404)

	var list struct{ Invites []invite }
	f.expect(f.do("GET", f.path("/invites"), f.tok[tgBoris], nil), 200).decode(t, &list)
	if len(list.Invites) != 1 || list.Invites[0].UID != own.UID {
		t.Errorf("Boris's invites %+v, want uid %s", list.Invites, own.UID)
	}
}

func TestSuspendEveryoneByInvite(t *testing.T) {
	// Anna's link: Boris, Clara, Dmitry. Clara → Emma → Hanna. Another link: Gleb, Ivan.
	setup := func(t *testing.T) (*fixture, invite, invite) {
		f := newFixture(t, "members")
		bad, good := f.invite(tgAnna, nil), f.invite(tgAnna, nil)
		for _, tg := range []int64{tgBoris, tgClara, tgDmitry} {
			f.join(tg, bad.Code)
		}
		f.invitedBy(tgClara, tgEmma)
		f.invitedBy(tgEmma, tgHanna)
		f.join(tgGleb, good.Code)
		f.join(tgIvan, good.Code)
		f.expect(f.setMember(tgAnna, tgGleb, `{"role":"moderator"}`, false), 200)
		return f, bad, good
	}
	suspend := func(f *fixture, by int64, uid, body string) response {
		return f.do("POST", f.path("/invites/%s/suspend", uid), f.tok[by], body)
	}
	check := func(f *fixture, r response, want ...int64) {
		f.t.Helper()
		var out struct{ Suspended []int64 }
		f.expect(r, 200).decode(f.t, &out)
		got := map[int64]bool{}
		for _, id := range out.Suspended {
			got[id] = true
		}
		listed := map[int64]bool{}
		for _, tg := range want {
			listed[f.uid[tg]] = true
		}
		if diff := cmp.Diff(listed, got); diff != "" {
			f.t.Errorf("suspended (-want +got):\n%s", diff)
		}
		for id, m := range f.members(tgAnna) {
			if (m.Status == "suspended") != listed[id] {
				f.t.Errorf("user %d is %s", id, m.Status)
			}
		}
	}
	journal := func(f *fixture) (out struct {
		Entries []struct {
			Action, Reason string
			Target         struct{ Invitees int }
		}
		Verified bool
	}) {
		f.t.Helper()
		f.expect(f.do("GET", f.path("/journal"), f.tok[tgAnna], nil), 200).decode(f.t, &out)
		return out
	}

	t.Run("who may, and what is refused", func(t *testing.T) {
		f, bad, _ := setup(t)
		f.expect(suspend(f, tgBoris, bad.UID, `{}`), 403)
		f.expect(suspend(f, tgFyodor, bad.UID, `{}`), 403) // an instance admin is not a moderator here
		f.expect(f.do("POST", f.path("/invites/%s/suspend", bad.UID), "", `{}`), 401)
		f.expect(suspend(f, tgAnna, "0000000000", `{}`), 404)
		f.expect(suspend(f, tgAnna, bad.Code, `{}`), 404) // the number, not the code
		f.expect(suspend(f, tgAnna, bad.UID, fmt.Sprintf(`{"reason":%q}`, strings.Repeat("x", 1001))), 422)

		var other community
		f.expect(f.do("POST", "/communities", f.tok[tgAnna], map[string]string{"slug": "other", "title": "Other", "invite_policy": "members"}), 201).decode(t, &other)
		f.expect(f.do("POST", fmt.Sprintf("/communities/%d/invites/%s/suspend", other.ID, bad.UID), f.tok[tgAnna], `{}`), 404)
		f.expect(f.do("POST", fmt.Sprintf("/communities/%d/invites/%s/suspend", other.ID, bad.UID), f.tok[tgBoris], `{}`), 404)
		f.expect(f.do("GET", "/invites/"+bad.Code, "", nil), 200) // no refusal has revoked it
		for id, m := range f.members(tgAnna) {
			if m.Status != "active" {
				t.Errorf("user %d is %s", id, m.Status)
			}
		}
	})

	t.Run("takes the whole group with its chains and closes the link", func(t *testing.T) {
		f, bad, good := setup(t)
		check(f, suspend(f, tgGleb, bad.UID, `{"reason":" spam "}`), tgBoris, tgClara, tgDmitry, tgEmma, tgHanna)
		f.expect(f.do("GET", "/invites/"+bad.Code, "", nil), 410)
		f.expect(f.do("GET", "/invites/"+good.Code, "", nil), 200)

		j := journal(f)
		invitees := 0
		for _, e := range j.Entries {
			if e.Action != "member_suspended" || e.Reason != "spam" {
				t.Errorf("entry %+v", e)
			}
			invitees += e.Target.Invitees
		}
		if len(j.Entries) != 3 || invitees != 2 || !j.Verified {
			t.Errorf("journal %+v, want 3 entries with 2 invitees", j)
		}
		// Again: nobody is left, and the journal does not grow.
		var again struct{ Suspended []int64 }
		f.expect(suspend(f, tgAnna, bad.UID, `{}`), 200).decode(t, &again)
		if len(again.Suspended) != 0 || len(journal(f).Entries) != 3 {
			t.Errorf("second time: %+v", again)
		}
	})

	t.Run("a moderator skips another moderator but not their invitees", func(t *testing.T) {
		f, bad, _ := setup(t)
		f.expect(f.setMember(tgAnna, tgClara, `{"role":"moderator"}`, false), 200)
		check(f, suspend(f, tgGleb, bad.UID, `{}`), tgBoris, tgDmitry, tgEmma, tgHanna)
		if n := len(journal(f).Entries); n != 3 { // Boris, Dmitry, Emma with Hanna
			t.Errorf("%d journal entries, want 3", n)
		}
	})
}
