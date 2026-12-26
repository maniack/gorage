//go:build integration

package api

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"github.com/maniack/gorage/internal/app"
	"github.com/maniack/gorage/internal/portable"
	"github.com/maniack/gorage/internal/rescue"
)

func jpegBytes(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 40, 30)), nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// switched is a community that has moved to the backup after an outage. It
// returns the owner's rescue key.
func switched(t *testing.T) (*twoServers, telegram, *age.HybridIdentity) {
	t.Helper()
	s := newTwoServers(t)
	s.lived()
	for _, size := range []string{"full", "thumb"} {
		if err := s.main.blobs.Put(t.Context(), "photos/table/"+size+".jpg", jpegBytes(t)); err != nil {
			t.Fatal(err)
		}
	}
	s.connect()
	k := s.rescueKey(tgBoris)
	s.copy()
	tg := withTelegram(t, s.main, s.backup)
	s.outage()
	s.backup.cid = s.lead(tg, s.backup, tgBoris)
	return s, tg, k
}

func (s *twoServers) ask(tg telegram, who int64) {
	s.main.t.Helper()
	b := s.backup
	k := keptBy(b, who)[0]
	b.expect(b.do("POST", fmt.Sprintf("/kept/%d/recover", k.ID), b.tok[who], map[string]string{"init_data": tg.launch(who, k.RecoverParam, b.clock.Now())}), 204)
}

// rescue runs the owner's program with prepared answers.
func (s *twoServers) rescue(tg telegram, k *age.HybridIdentity, trusted, answers string) (string, error) {
	s.main.t.Helper()
	b := s.backup
	var out struct{ Code string }
	b.expect(b.do("POST", fmt.Sprintf("/kept/%d/rescue-code", keptBy(b, tgBoris)[0].ID), b.tok[tgBoris], nil), 201).decode(b.t, &out)
	code, err := app.ParseRescueCode(out.Code)
	if err != nil {
		b.t.Fatal(err)
	}
	var said bytes.Buffer
	err = rescue.Run(b.t.Context(), rescue.Options{Code: code, Keys: []age.Identity{k}, Trusted: []string{trusted}, In: strings.NewReader(answers), Out: &said,
		Telegram: tg.key.Public().(ed25519.PublicKey)})
	return said.String(), err
}

func (s *twoServers) opened(name string, k *age.HybridIdentity) []byte {
	s.main.t.Helper()
	data, err := portable.OpenItem(name, s.item(name), k)
	if err != nil {
		s.main.t.Fatal(err)
	}
	return data
}

func (s *twoServers) mainCode() string {
	s.main.t.Helper()
	code, err := s.main.backups.ServerCode(s.main.t.Context())
	if err != nil {
		s.main.t.Fatal(err)
	}
	return code
}

func TestRecoverData(t *testing.T) {
	s, tg, k := switched(t)
	b := s.backup
	count := func(table string) int { return int(column[int64](b.testAPI, `SELECT count(*) FROM `+table)[0]) }
	eq(t, "before", []int{count("listings"), count("conversations"), count("deals")}, []int{0, 0, 0})

	// Clara, the buyer, comes first.
	s.ask(tg, tgClara)
	eq(t, "status", keptBy(b, tgClara)[0].Recovery, "requested")
	said, err := s.rescue(tg, k, s.mainCode(), "y\n")
	if err != nil {
		t.Fatalf("%v\n%s", err, said)
	}
	for _, want := range []string{"Clara", "make sure that they really asked", "Chats opened: 0"} {
		if !strings.Contains(said, want) {
			t.Errorf("the program does not say %q:\n%s", want, said)
		}
	}
	eq(t, "status", keptBy(b, tgClara)[0].Recovery, "done")
	eq(t, "the buyer's part", []int{count("listings"), count("conversations"), count("deals"), count("reviews"), count("listing_photos")}, []int{1, 0, 1, 1, 0})
	eq(t, "no description yet", column[string](b.testAPI, `SELECT description FROM listings`)[0], "")

	// Then Boris: his listing becomes whole and the chat opens.
	s.ask(tg, tgBoris)
	said, err = s.rescue(tg, k, s.mainCode(), "y\n")
	if err != nil {
		t.Fatalf("%v\n%s", err, said)
	}
	eq(t, "both parts", []int{count("listings"), count("conversations"), count("messages"), count("deals"), count("reviews"), count("listing_photos")}, []int{1, 1, 1, 1, 1, 1})
	eq(t, "description", column[string](b.testAPI, `SELECT description FROM listings`)[0], "a scratch on the left")
	var inbox struct {
		Conversations []struct{ ID int64 }
	}
	b.expect(b.do("GET", "/conversations", b.tok[tgClara], nil), 200).decode(t, &inbox)
	eq(t, "Clara's chats", len(inbox.Conversations), 1)
	for _, key := range column[string](b.testAPI, `SELECT blob_key FROM listing_photos`) {
		for _, size := range []string{"full", "thumb"} {
			r, _, err := b.blobs.Open(t.Context(), key+"/"+size+".jpg")
			if err != nil {
				t.Fatal(err)
			}
			if err := r.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
	eq(t, "opened data is not kept twice", column[int64](b.testAPI, `SELECT count(*) FROM recovery_requests WHERE person IS NOT NULL`)[0], int64(0))

	said, err = s.rescue(tg, k, s.mainCode(), "")
	if err != nil || !strings.Contains(said, "Nobody is waiting") {
		t.Errorf("again: %v %s", err, said)
	}
}

func TestRecoveryChecks(t *testing.T) {
	s, tg, k := switched(t)
	b := s.backup
	kept := keptBy(b, tgClara)[0]
	path := fmt.Sprintf("/kept/%d", kept.ID)
	now := b.clock.Now()
	for _, c := range []struct {
		what  string
		who   int64
		param string
		by    int64
		want  int
	}{
		{"somebody else's launch", tgClara, kept.RecoverParam, tgBoris, 422},
		{"an ordinary launch", tgClara, "", tgClara, 422},
		{"not a member", tgEmma, kept.RecoverParam, tgEmma, 404},
	} {
		if r := b.do("POST", path+"/recover", b.tok[c.who], map[string]string{"init_data": tg.launch(c.by, c.param, now)}); r.status != c.want {
			t.Errorf("%s: %d %s", c.what, r.status, r.body)
		}
	}
	b.expect(b.do("GET", path+"/recoveries", b.tok[tgClara], nil), 403)
	b.expect(b.do("POST", path+"/rescue-code", b.tok[tgClara], nil), 403)
	b.expect(b.do("POST", path+"/rescue-code", b.tok[tgFyodor], nil), 404) // the server's admin
	b.expect(b.do("GET", "/rescue", b.tok[tgBoris], nil), 401)             // a session is not a rescue code

	s.ask(tg, tgClara)
	listings := func() int64 { return column[int64](b.testAPI, `SELECT count(*) FROM listings`)[0] }

	// A server the rescuer does not know, and "no".
	if _, err := s.rescue(tg, k, "AAAA-AAAA-AAAA-AAAA", "y\ny\n"); err == nil {
		t.Error("copies of an unknown server were opened")
	}
	if said, err := s.rescue(tg, k, s.mainCode(), "n\nn\n"); err != nil {
		t.Errorf("%v %s", err, said)
	}
	eq(t, "nothing opened", []any{listings(), keptBy(b, tgClara)[0].Recovery}, []any{int64(0), "requested"})

	// The new server's admin makes up a request in Anna's name, with Clara's
	// launch, and one with a key of their own.
	anna := s.personUID(tgAnna)
	b.sql(`INSERT INTO recovery_requests (link_id, person_uid, user_id, bot_id, init_data, created_at) SELECT link_id, $1, user_id, bot_id, init_data, created_at FROM recovery_requests`, anna)
	said, err := s.rescue(tg, k, s.mainCode(), "n\ny\n")
	if err != nil || !strings.Contains(said, "somebody else") || strings.Contains(said, "Anna") {
		t.Errorf("a made-up request: %v\n%s", err, said)
	}
	eq(t, "refused for good", keptBy(b, tgClara)[0].Recovery, "refused")

	// An item nobody asked for, or not made by the main server, is not taken.
	var out struct{ Code string }
	b.expect(b.do("POST", path+"/rescue-code", b.tok[tgBoris], nil), 201).decode(t, &out)
	code, err := app.ParseRescueCode(out.Code)
	if err != nil {
		t.Fatal(err)
	}
	put := func(name string, body []byte) int {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), "PUT", b.url+"/rescue/items/"+name, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+base64.RawURLEncoding.EncodeToString(code.Token))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if err := resp.Body.Close(); err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode
	}
	eq(t, "made up", put("person:"+s.personUID(tgClara), []byte("gorage-item-v1\nnonsense")), 422)
	eq(t, "not asked for", put("person:"+s.personUID(tgBoris), s.opened("person:"+s.personUID(tgBoris), k)), 403)
	b.clock.Advance(app.RescueTTL + time.Second)
	eq(t, "an expired code", put("person:"+s.personUID(tgBoris), nil), 401)
}
