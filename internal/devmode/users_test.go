package devmode

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "users.yaml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadUsers(t *testing.T) {
	got, err := LoadUsers(write(t, `
users:
  - tg_id: 100001
    display_name: Anna
    username: anna
    language: ru
  - tg_id: 100002
    display_name: Ben
    language: en
`))
	if err != nil {
		t.Fatal(err)
	}
	want := Users{{TgID: 100001, DisplayName: "Anna", Username: "anna", Language: "ru"}, {TgID: 100002, DisplayName: "Ben", Language: "en"}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
	if u, ok := got.Find(100002); !ok || u.DisplayName != "Ben" {
		t.Errorf("Find(100002) = %v, %v", u, ok)
	}
	if _, ok := got.Find(1); ok {
		t.Error("Find(1) found a user")
	}
}

func TestLoadUsersEmptyFile(t *testing.T) {
	got, err := LoadUsers(write(t, ""))
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestLoadUsersErrors(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"unknown field", "users:\n  - tg_id: 1\n    display_name: A\n    language: en\n    admin: true\n", "admin"},
		{"unknown top-level", "people: []\n", "people"},
		{"duplicate id", "users:\n  - {tg_id: 1, display_name: A, language: en}\n  - {tg_id: 1, display_name: B, language: en}\n", "duplicate tg_id"},
		{"non-positive id", "users:\n  - {tg_id: 0, display_name: A, language: en}\n", "tg_id must be positive"},
		{"no name", "users:\n  - {tg_id: 1, language: en}\n", "display_name is required"},
		{"bad language", "users:\n  - {tg_id: 1, display_name: A, language: de}\n", "language must be ru or en"},
		{"malformed", "users: [\n", "parse"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := LoadUsers(write(t, tc.body))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want mention of %q", err, tc.want)
			}
		})
	}
	if _, err := LoadUsers(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Error("missing file accepted")
	}
}

func TestRepositoryDevUsersFileIsValid(t *testing.T) {
	us, err := LoadUsers(filepath.Join("..", "..", "deploy", "dev", "users.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(us) < 6 {
		t.Errorf("deploy/dev/users.yaml has %d users; the seed needs an admin and 5 members", len(us))
	}
}
