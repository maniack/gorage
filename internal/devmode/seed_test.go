package devmode

import (
	"bytes"
	"image/jpeg"
	"path/filepath"
	"strings"
	"testing"
)

var seedUsers = Users{
	{TgID: 1, DisplayName: "A", Language: "en"},
	{TgID: 2, DisplayName: "B", Language: "en"},
	{TgID: 3, DisplayName: "C", Language: "ru"},
}

func TestLoadSeedDefaults(t *testing.T) {
	s, err := LoadSeed(write(t, `
currencies: {1: EUR}
communities:
  - slug: test
    title: Test
    invite_policy: members
    owner: 1
    members:
      - {tg_id: 2, invited_by: 1}
      - {tg_id: 3, invited_by: 2, role: moderator, status: pending}
`), seedUsers)
	if err != nil {
		t.Fatal(err)
	}
	m := s.Communities[0].Members
	if m[0].Role != "member" || m[0].Status != "active" || m[1].Role != "moderator" || m[1].Status != "pending" {
		t.Errorf("members %+v", m)
	}
}

func TestLoadSeedErrors(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"unknown currency user", "currencies: {9: EUR}\n", "9 is not a dev user"},
		{"bad currency", "currencies: {1: XXX}\n", "not a currency code"},
		{"unknown owner", "communities:\n  - {slug: a-b, title: T, invite_policy: members, owner: 9}\n", "owner 9"},
		{"duplicate slug", "communities:\n  - {slug: a-b, title: T, invite_policy: members, owner: 1}\n  - {slug: a-b, title: T, invite_policy: members, owner: 1}\n", "duplicate"},
		{"inviter not above", "communities:\n  - {slug: a-b, title: T, invite_policy: members, owner: 1, members: [{tg_id: 2, invited_by: 3}, {tg_id: 3, invited_by: 1}]}\n", "not listed above"},
		{"owner as member", "communities:\n  - {slug: a-b, title: T, invite_policy: members, owner: 1, members: [{tg_id: 1, invited_by: 1}]}\n", "listed twice or is the owner"},
		{"owner role", "communities:\n  - {slug: a-b, title: T, invite_policy: members, owner: 1, members: [{tg_id: 2, invited_by: 1, role: owner}]}\n", "role must be"},
		{"unknown field", "communities:\n  - {slug: a-b, title: T, owner: 1, color: red}\n", "color"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := LoadSeed(write(t, tc.body), seedUsers)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestRepositorySeedFileIsValid(t *testing.T) {
	dir := filepath.Join("..", "..", "deploy", "dev")
	users, err := LoadUsers(filepath.Join(dir, "users.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := LoadSeed(filepath.Join(dir, "seed.yaml"), users)
	if err != nil {
		t.Fatal(err)
	}
	// PLAN step 5: two communities, one user in both, one pending member.
	if len(s.Communities) != 2 {
		t.Fatalf("%d communities", len(s.Communities))
	}
	seen, pending := map[int64]int{}, 0
	for _, c := range s.Communities {
		for _, m := range c.Members {
			seen[m.TgID]++
			if m.Status == "pending" {
				pending++
			}
		}
	}
	both := 0
	for _, n := range seen {
		if n > 1 {
			both++
		}
	}
	if both == 0 || pending == 0 {
		t.Errorf("seed needs a member of both communities (%d) and a pending member (%d)", both, pending)
	}
	// PLAN step 6: ~20 listings across both communities and both visibility modes.
	vis := map[string]int{}
	for _, l := range s.Listings {
		vis[l.Visibility]++
	}
	if len(s.Listings) < 20 || vis["communities"] == 0 || vis["instance"] == 0 {
		t.Errorf("seed listings: %d, by visibility %v", len(s.Listings), vis)
	}
}

func TestPlaceholder(t *testing.T) {
	data, err := Placeholder("Стулья деревянные, 4 шт — очень длинное название для переноса строк", 1)
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 1200 || b.Dy() != 900 {
		t.Errorf("size %v", b)
	}
}
