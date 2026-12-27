//go:build integration

package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"github.com/maniack/gorage/internal/portable"
)

func (s *twoServers) allow(who int64, yes bool) {
	s.main.t.Helper()
	m := s.main
	link := s.list(who)[0].ID
	m.expect(m.do("PUT", fmt.Sprintf("/backups/%d/consent", link), m.tok[who], map[string]bool{"allow": yes}), 204)
}

func (s *twoServers) later(d time.Duration) { s.main.clock.Advance(d); s.backup.clock.Advance(d) }

// withPhotos is a connected community whose pictures are real ones.
func withPhotos(t *testing.T) (*twoServers, *age.HybridIdentity) {
	t.Helper()
	s := newTwoServers(t)
	s.lived()
	for _, size := range []string{"full", "thumb"} {
		if err := s.main.blobs.Put(t.Context(), "photos/table/"+size+".jpg", jpegBytes(t)); err != nil {
			t.Fatal(err)
		}
	}
	s.connect()
	return s, s.rescueKey(tgBoris)
}

func TestConsentDecidesWhatIsReadable(t *testing.T) {
	s, _ := withPhotos(t)
	m := s.main
	link := s.list(tgBoris)[0]
	eq(t, "no answer", link.Consent, (*bool)(nil))
	path := fmt.Sprintf("/backups/%d/consent", link.ID)
	yes := map[string]bool{"allow": true}
	m.expect(m.do("PUT", path, "", yes), 401)
	m.expect(m.do("PUT", path, m.tok[tgEmma], yes), 404)
	m.expect(m.do("PUT", path, m.tok[tgBoris], map[string]any{}), 422)
	m.expect(m.do("PUT", "/backups/999/consent", m.tok[tgBoris], yes), 404)
	// The backup cannot answer for anybody.
	kept := column[int64](s.backup.testAPI, `SELECT id FROM backup_links`)[0]
	s.backup.expect(s.backup.do("PUT", fmt.Sprintf("/backups/%d/consent", kept), s.backup.tok[tgFyodor], yes), 404)

	person := func(tg int64) string { return "person:" + s.personUID(tg) }
	chat := "chat:" + column[string](m.testAPI, `SELECT uid::text FROM conversations`)[0]
	photo := "photo:" + column[string](m.testAPI, `SELECT uid::text FROM listing_photos`)[0]
	readable := func() (out []bool) {
		t.Helper()
		s.later(time.Minute)
		s.copy()
		eq(t, "problem", s.problem(), "")
		for _, n := range []string{person(tgBoris), person(tgClara), chat, photo} {
			out = append(out, portable.Readable(s.item(n)))
		}
		return out
	}
	eq(t, "silence", readable(), []bool{false, false, false, false})

	s.allow(tgBoris, true)
	eq(t, "the seller allowed", readable(), []bool{true, false, false, true})
	boris := string(s.item(person(tgBoris)))
	if !strings.Contains(boris, "a scratch on the left") {
		t.Error("the seller's listing is not there")
	}
	for _, secret := range []string{s.personUID(tgClara), "Clara", "meet at the back door"} {
		if strings.Contains(boris, secret) {
			t.Errorf("the seller's data gives away %q of somebody who was silent", secret)
		}
	}

	s.allow(tgClara, true)
	eq(t, "both allowed", readable(), []bool{true, true, true, true})
	eq(t, "the answer", *s.list(tgClara)[0].Consent, true)
	s.allow(tgClara, false)
	eq(t, "the buyer changed their mind", readable(), []bool{true, false, false, true})

	// Readable data does not wait for the hour.
	m.sql(`UPDATE listings SET description = 'now with two scratches'`)
	s.later(5 * time.Minute)
	s.copy()
	if !bytes.Contains(s.item(person(tgBoris)), []byte("two scratches")) {
		t.Error("the change has not arrived after five minutes")
	}

	// Whoever leaves and comes back is asked again.
	m.sql(`DELETE FROM memberships WHERE user_id = $1 AND community_id = $2`, m.uid[tgClara], m.cid)
	eq(t, "answers left", column[int64](m.testAPI, `SELECT count(*) FROM backup_consents WHERE user_id = ?`, m.uid[tgClara])[0], int64(0))
}

func TestMembersAreAskedForAWeek(t *testing.T) {
	s, _ := withPhotos(t)
	asked := func() int64 {
		t.Helper()
		for range 2 { // the job runs often
			if err := s.main.backups.AskMembers(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		return column[int64](s.main.testAPI, `SELECT count(*) FROM outbox WHERE payload->>'template' = 'backup_ask'`)[0]
	}
	eq(t, "at once", asked(), int64(3))
	s.allow(tgClara, false)
	s.later(73 * time.Hour)
	eq(t, "first reminder, not to who answered", asked(), int64(5))
	s.later(73 * time.Hour)
	eq(t, "second reminder", asked(), int64(7))
	s.later(30 * 24 * time.Hour)
	eq(t, "no more", asked(), int64(7))
	s.main.sql(`INSERT INTO memberships (community_id, user_id) VALUES ($1, $2)`, s.main.cid, s.main.uid[tgEmma]) // the sessions have expired
	eq(t, "a newcomer", asked(), int64(8))
}

func TestAllowedMembersGoOnAfterASwitch(t *testing.T) {
	s, _ := withPhotos(t)
	s.main.sql(`UPDATE users SET tg_username = 'clara_x' WHERE tg_id = $1`, tgClara)
	s.allow(tgBoris, true)
	s.allow(tgClara, true)
	s.copy()
	tg := withTelegram(t, s.main, s.backup)
	b := s.backup

	// Before anybody switches they can look.
	k := keptBy(b, tgBoris)[0]
	eq(t, "allowed", []bool{k.Allowed, keptBy(b, tgAnna)[0].Allowed}, []bool{true, false})
	mine := fmt.Sprintf("/kept/%d/mine", k.ID)
	var look struct {
		Listings []mineListingJSON
		Deals    []mineDealJSON
	}
	b.expect(b.do("GET", mine, b.tok[tgBoris], nil), 200).decode(t, &look)
	if len(look.Listings) != 1 || len(look.Deals) != 1 || look.Deals[0].Role != "seller" || look.Deals[0].Counterpart == nil || *look.Deals[0].Counterpart.TgUsername != "clara_x" {
		t.Fatalf("what the seller sees: %+v", look)
	}
	b.expect(b.do("GET", mine, b.tok[tgAnna], nil), 403)
	b.expect(b.do("GET", mine, b.tok[tgEmma], nil), 404)

	s.outage()
	b.cid = s.lead(tg, b, tgBoris)
	count := func(table string) int64 { return column[int64](b.testAPI, `SELECT count(*) FROM `+table)[0] }
	eq(t, "at once", []int64{count("listings"), count("conversations"), count("messages"), count("deals"), count("reviews")}, []int64{1, 1, 1, 1, 1})
	b.expect(b.do("GET", mine, b.tok[tgBoris], nil), 409)
	for range 2 {
		if err := b.backups.MergeAll(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	eq(t, "pictures, once", count("listing_photos"), int64(1))
	eq(t, "nothing to recover", keptBy(b, tgClara)[0].Recovery, "done")
	eq(t, "somebody silent", keptBy(b, tgAnna)[0].Recovery, "")
	conv := column[int64](b.testAPI, `SELECT id FROM conversations`)[0]
	b.expect(b.do("POST", fmt.Sprintf("/conversations/%d/messages", conv), b.tok[tgClara], map[string]string{"body": "hello again"}), 201)
}

// One side allowed the backup, the other recovers later: the deal, the
// listing and the review end up with the right people.
func TestRecoveryTakesTheNamelessPlace(t *testing.T) {
	for _, c := range []struct {
		what            string
		allowed, silent int64
	}{{"the buyer was silent", tgBoris, tgClara}, {"the seller was silent", tgClara, tgBoris}} {
		t.Run(c.what, func(t *testing.T) {
			s, k := withPhotos(t)
			s.allow(c.allowed, true)
			s.copy()
			tg := withTelegram(t, s.main, s.backup)
			s.outage()
			b := s.backup
			b.cid = s.lead(tg, b, tgBoris)
			parties := func() []int64 {
				return column[int64](b.testAPI, `SELECT coalesce(u.tg_id, 0) FROM deals d JOIN listings l ON l.id = d.listing_id JOIN reviews r ON r.deal_id = d.id,
					LATERAL (VALUES (1, l.seller_id), (2, d.buyer_id), (3, r.author_id), (4, r.target_id)) v(n, id) JOIN users u ON u.id = v.id ORDER BY n`)
			}
			hidden := func(tg int64) int64 {
				if tg == c.silent {
					return 0
				}
				return tg
			}
			eq(t, "before", parties(), []int64{hidden(tgBoris), hidden(tgClara), hidden(tgBoris), hidden(tgClara)})

			s.ask(tg, c.silent)
			said, err := s.rescue(tg, k, s.mainCode(), "y\n")
			if err != nil {
				t.Fatalf("%v\n%s", err, said)
			}
			eq(t, "after", parties(), []int64{tgBoris, tgClara, tgBoris, tgClara})
			eq(t, "nameless left", column[int64](b.testAPI, `SELECT count(*) FROM users WHERE tg_id IS NULL`)[0], int64(0))
			eq(t, "the chat opened", column[int64](b.testAPI, `SELECT count(*) FROM messages`)[0], int64(1))
			eq(t, "listing", column[string](b.testAPI, `SELECT description FROM listings`), []string{"a scratch on the left"})
			if err := b.backups.MergeAll(t.Context()); err != nil {
				t.Fatal(err)
			}
			eq(t, "still, after the job", parties(), []int64{tgBoris, tgClara, tgBoris, tgClara})
		})
	}
}

func TestConsentInTheIndex(t *testing.T) {
	s, _ := withPhotos(t)
	s.allow(tgClara, true)
	s.copy()
	var ix portable.Index
	if err := json.Unmarshal(s.item("index"), &ix); err != nil {
		t.Fatal(err)
	}
	eq(t, "allowed", ix.Allowed, []string{s.personUID(tgClara)})
}
