//go:build integration

package command

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/maniack/gorage/internal/testutil/pgtest"
)

// The path of FEDERATION §7 as an operator walks it: a key, an export from a
// running server, a restore on an empty one, and members sign in there.
func TestMoveCommunityToAnotherServer(t *testing.T) {
	old := startSeeded(t)
	listing := old.post(boris, "/listings", obj{"title": "Lamp", "category": "furniture", "condition": "good", "price_type": "fixed",
		"price_amount": "10", "currency": "EUR", "status": "active"})
	old.post(clara, fmt.Sprintf("/listings/%d/conversations", num(listing["id"])), obj{"body": "Is it still here?"})

	dir := t.TempDir()
	keyFile, export := filepath.Join(dir, "rescue.key"), filepath.Join(dir, "maple.age")
	run := func(args ...string) (string, error) {
		var out, errOut syncBuffer
		err := New("test", &out, &errOut).Run(t.Context(), append([]string{"gorage"}, args...))
		return out.String(), err
	}
	public, err := run("rescue-key", "create", keyFile)
	if err != nil {
		t.Fatal(err)
	}
	public = strings.TrimSpace(public)
	if st, err := os.Stat(keyFile); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("key file: %v, %v", st, err)
	}
	if _, err := run("rescue-key", "create", keyFile); err == nil {
		t.Error("an existing key was overwritten")
	}
	if _, err := run("community", "export", "--community", "maple-house", "--to", public, "--file", export); err != nil {
		t.Fatal(err)
	}
	if _, err := run("community", "export", "--community", "maple-house", "--to", public, "--file", export); err == nil {
		t.Error("an existing export was overwritten")
	}
	if _, err := run("community", "export", "--community", "nowhere", "--to", public); err == nil {
		t.Error("exported an unknown community")
	}
	secret, err := os.ReadFile(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	mistaken := strings.TrimSpace(string(secret[bytes.LastIndex(bytes.TrimSpace(secret), []byte("\n"))+1:]))
	if _, err := run("community", "export", "--community", "maple-house", "--to", mistaken); err == nil || strings.Contains(err.Error(), mistaken) {
		t.Errorf("a secret key given as --to: %v", err)
	}

	// The new server: nothing but an empty database.
	t.Setenv("GORAGE_DB_DSN", pgtest.NewDatabase(t))
	blobs := "file://" + filepath.Join(dir, "blobs")
	for range 2 {
		if _, err := run("--blob-url", blobs, "community", "restore", "--key", keyFile, "--file", export); err != nil {
			t.Fatal(err)
		}
	}
	app, ops := freeAddr(t), freeAddr(t)
	args := []string{"gorage", "--dev", "--listen", app, "--ops-listen", ops, "--fx-provider", "none", "--blob-url", blobs,
		"--dev-users-file", filepath.Join("..", "..", "deploy", "dev", "users.yaml"), "serve"}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	var out, errOut syncBuffer
	go func() { done <- New("test", &out, &errOut).Run(ctx, args) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("serve: %v", err)
		}
	})
	waitStatus(t, "http://"+ops+"/readyz", http.StatusOK)
	fresh := signedIn(t, app)

	titles := func(w *walkthrough, as int64) []string {
		return slices.Sorted(maps.Keys(w.feed(as, "")))
	}
	// Dmitry is only in Maple House. The bookshelf is for the whole old
	// server, by Emma, who is not in it: it stays behind.
	want := slices.DeleteFunc(titles(old, dmitry), func(s string) bool { return s == "IKEA bookshelf BILLY" })
	if got := titles(fresh, dmitry); !slices.Equal(got, want) {
		t.Errorf("Dmitry sees %q, want %q", got, want)
	}
	if got := titles(fresh, emma); len(got) != 0 {
		t.Errorf("Emma, who is not a member, sees %q", got)
	}
	inbox := fresh.get(boris, "/conversations")["conversations"].([]any)
	if len(inbox) != 1 {
		t.Errorf("Boris has %d conversations", len(inbox))
	}
	communities := fresh.get(anna, "/communities")["communities"].([]any)
	if len(communities) != 1 || communities[0].(obj)["membership"].(obj)["role"] != "owner" {
		t.Errorf("Anna's communities: %v", communities)
	}
	journal := fresh.get(anna, fmt.Sprintf("/communities/%d/journal", fresh.community(anna, "maple-house")))
	if journal["verified"] != true {
		t.Errorf("journal: %v", journal)
	}
}
