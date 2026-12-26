//go:build integration

package api

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/maniack/gorage/internal/app"
)

type shownPerson struct {
	ID          int64   `json:"id"`
	DisplayName *string `json:"display_name"`
	AvatarURL   *string `json:"avatar_url"`
	Trust       *struct {
		Deals    int64 `json:"deals"`
		Listings int64 `json:"listings"`
		Rating   *int  `json:"rating"`
		Newcomer bool  `json:"newcomer"`
	} `json:"trust"`
}

func (m *market) sellerAs(tg, listingID int64) shownPerson {
	m.t.Helper()
	var l struct{ Seller shownPerson }
	m.expect(m.do("GET", fmt.Sprintf("/listings/%d", listingID), m.tok[tg], nil), 200).decode(m.t, &l)
	return l.Seller
}

func named(p shownPerson) string {
	if p.DisplayName == nil {
		return ""
	}
	return *p.DisplayName
}

// In the market fixture Anna (owner, admin) invited Boris and Clara into
// Maple; Fyodor (admin) owns Old Friends; Clara and Boris are unrelated.
func TestIdentityIsHiddenUntilADeal(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Drill", "visibility": "communities"})

	// Clara, an ordinary member with no deal: trust card only, everywhere.
	s := m.sellerAs(tgClara, l.ID)
	if s.ID != m.uid[tgBoris] {
		t.Fatalf("seller id %d, want %d", s.ID, m.uid[tgBoris])
	}
	if s.DisplayName != nil || s.AvatarURL != nil || s.Trust == nil || s.Trust.Listings != 1 || !s.Trust.Newcomer || s.Trust.Deals != 0 {
		t.Errorf("listing seller for Clara: %+v", s)
	}
	for name, path := range map[string]string{
		"feed":    "/listings",
		"listing": fmt.Sprintf("/listings/%d", l.ID),
		"profile": fmt.Sprintf("/users/%d", m.uid[tgBoris]),
	} {
		if body := string(m.expect(m.do("GET", path, m.tok[tgClara], nil), 200).body); strings.Contains(body, "Boris") {
			t.Errorf("%s leaks the seller's name to Clara: %s", name, body)
		}
	}
	m.start(tgClara, l.ID, map[string]any{"body": "still available?"})
	for _, tg := range []int64{tgClara, tgBoris} {
		body := string(m.expect(m.do("GET", "/conversations", m.tok[tg], nil), 200).body)
		if strings.Contains(body, "Boris") || strings.Contains(body, "Clara") {
			t.Errorf("inbox of %d leaks a name before the deal: %s", tg, body)
		}
	}
	if txt := m.lastFor(tgBoris, "new_message"); strings.Contains(txt, "Clara") || !strings.Contains(txt, "A buyer") && !strings.Contains(txt, "Покупатель") {
		t.Errorf("notification before a deal: %q", txt)
	}

	// Those allowed to know: the inviter/moderator, an admin of another community.
	if named(m.sellerAs(tgAnna, l.ID)) != "Boris" {
		t.Error("Anna (owner and Boris's inviter) must see the name")
	}

	// A reservation reveals both sides; a cancellation hides them again.
	var d deal
	m.expect(m.reserve(tgBoris, l.ID, tgClara, nil), 201).decode(t, &d)
	if named(m.sellerAs(tgClara, l.ID)) != "Boris" {
		t.Error("the buyer must see the seller during the deal")
	}
	var in []struct{ Counterpart shownPerson }
	var box struct {
		Conversations []struct{ Counterpart shownPerson }
	}
	m.expect(m.do("GET", "/conversations", m.tok[tgBoris], nil), 200).decode(t, &box)
	in = box.Conversations
	if len(in) != 1 || named(in[0].Counterpart) != "Clara" {
		t.Errorf("seller's inbox during the deal: %+v", in)
	}
	m.expect(m.do("POST", fmt.Sprintf("/deals/%d/cancel", d.ID), m.tok[tgBoris], nil), 200)
	if named(m.sellerAs(tgClara, l.ID)) != "" {
		t.Error("the name must be hidden again after a cancellation")
	}
	if after := m.deal(tgClara, d.ID); after.Counterpart.DisplayName != "" {
		t.Errorf("a cancelled deal still names the partner: %+v", after.Counterpart)
	}
}

func TestAdminsSeeNamesAndMembersSeeOnlyTheirOwnBranch(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Lamp", "visibility": "instance"})
	if named(m.sellerAs(tgFyodor, l.ID)) != "Boris" { // admin, no relation to Boris
		t.Error("an instance admin sees names")
	}
	if named(m.sellerAs(tgEmma, l.ID)) != "" { // Old Friends member, no relation
		t.Error("Emma must not see the name")
	}
}

func TestReviewAuthorsAreHidden(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Desk"})
	m.start(tgClara, l.ID, map[string]any{"body": "me"})
	var d deal
	m.expect(m.reserve(tgBoris, l.ID, tgClara, nil), 201).decode(t, &d)
	m.complete(d.ID, tgBoris, tgClara)
	m.expect(m.do("POST", fmt.Sprintf("/deals/%d/review", d.ID), m.tok[tgClara], `{"positive":true,"text":"great"}`), 201)

	// Dmitry joins Maple through Anna and reads Boris's profile.
	m.invitedBy(tgAnna, tgDmitry)
	var p struct {
		DisplayName *string `json:"display_name"`
		Reviews     []struct {
			Author    shownPerson `json:"author"`
			AuthorWas string      `json:"author_was"`
		}
		Trust *struct {
			Deals  int64 `json:"deals"`
			Rating *int  `json:"rating"`
		}
	}
	m.expect(m.do("GET", fmt.Sprintf("/users/%d", m.uid[tgBoris]), m.tok[tgDmitry], nil), 200).decode(t, &p)
	if len(p.Reviews) == 1 && p.Reviews[0].Author.ID != m.uid[tgClara] {
		t.Errorf("review author id %d", p.Reviews[0].Author.ID)
	}
	if p.DisplayName != nil || len(p.Reviews) != 1 || p.Reviews[0].Author.DisplayName != nil || p.Reviews[0].AuthorWas != "buyer" {
		t.Errorf("profile for Dmitry: %+v", p)
	}
	if p.Trust == nil || p.Trust.Deals != 1 || p.Trust.Rating == nil || *p.Trust.Rating != 100 {
		t.Errorf("trust card %+v", p.Trust)
	}
}

func TestDisplayNameEditSurvivesSignIn(t *testing.T) {
	a := newTestAPI(t, app.AuthConfig{BotToken: testBotToken})
	now := a.clock.Now()
	payload := func(first, last string) map[string]any {
		fields := map[string]string{"id": "555", "first_name": first, "last_name": last, "auth_date": strconv.FormatInt(now.Unix(), 10)}
		secret := sha256.Sum256([]byte(testBotToken))
		out := map[string]any{"id": 555, "first_name": first, "last_name": last, "auth_date": now.Unix()}
		out["hash"] = sign(fields, secret[:])
		return out
	}
	var s sessionResp
	a.expect(a.do("POST", "/auth/telegram/widget", "", payload("Wanda", "Maximoff")), 200).decode(t, &s)
	if s.User.DisplayName != "Wanda M." {
		t.Errorf("default name %q, want first name and initial", s.User.DisplayName)
	}
	a.expect(a.do("PATCH", "/me", s.Token, `{"display_name":"  Scarlet   W.  "}`), 200).decode(t, &s.User)
	if s.User.DisplayName != "Scarlet W." || !s.User.NameCustom {
		t.Errorf("after edit: %+v", s.User)
	}
	a.expect(a.do("POST", "/auth/telegram/widget", "", payload("Wanda", "Maximoff")), 200).decode(t, &s)
	if s.User.DisplayName != "Scarlet W." {
		t.Errorf("sign-in overwrote the chosen name: %q", s.User.DisplayName)
	}
	for _, bad := range []string{`{"display_name":""}`, `{"display_name":"` + strings.Repeat("x", 41) + `"}`} {
		a.expect(a.do("PATCH", "/me", s.Token, bad), 422)
	}
}

// fakeTelegram serves a JPEG for any request, standing in for t.me.
type fakeTelegram struct {
	img    []byte
	status int // default 200
}

func (f fakeTelegram) RoundTrip(*http.Request) (*http.Response, error) {
	status := f.status
	if status == 0 {
		status = http.StatusOK
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(f.img)), Header: http.Header{"Content-Type": {"image/jpeg"}}}, nil
}

func TestTelegramPlaceholderIsNotAPhoto(t *testing.T) {
	a := newTestAPI(t, app.AuthConfig{BotToken: testBotToken})
	signIn := func(photo string) userJSON {
		p := widgetPayload(555777, "wanda", a.clock.Now())
		delete(p, "hash")
		p["photo_url"] = photo
		fields := map[string]string{}
		for k, v := range p {
			fields[k] = fmt.Sprint(v)
		}
		secret := sha256.Sum256([]byte(testBotToken))
		p["hash"] = sign(fields, secret[:])
		var s sessionResp
		a.expect(a.do("POST", "/auth/telegram/widget", "", p), 200).decode(t, &s)
		if !s.User.HasTelegramPhoto {
			a.expect(a.do("PATCH", "/me", s.Token, `{"avatar_consent":true}`), 422)
		}
		return s.User
	}
	for photo, want := range map[string]bool{
		"https://t.me/i/userpic/320/abc.svg": false, // initials drawn by Telegram
		"https://t.me/i/userpic/320/abc.SVG": false,
		"https://t.me/i/userpic/320/abc.jpg": true,
		"https://t.me.example.org/abc.jpg":   false,
	} {
		if got := signIn(photo).HasTelegramPhoto; got != want {
			t.Errorf("%s: has_telegram_photo %v, want %v", photo, got, want)
		}
	}
}

func TestADeadPhotoLinkIsForgotten(t *testing.T) {
	m := newMarket(t)
	const link = "https://t.me/i/userpic/320/hidden.jpg"
	if err := m.db.Gorm.Exec(`UPDATE users SET tg_photo_url = ? WHERE tg_id = ?`, link, tgBoris).Error; err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		status int
		photo  bool // still offered afterwards
	}{{503, true}, {429, true}, {404, false}} {
		m.avatars.SetFetcher(&http.Client{Transport: fakeTelegram{status: tc.status}}, func(string) bool { return true })
		m.expect(m.do("PATCH", "/me", m.tok[tgBoris], `{"avatar_consent":true}`), 422)
		var me userJSON
		m.expect(m.do("GET", "/me", m.tok[tgBoris], nil), 200).decode(t, &me)
		if me.HasTelegramPhoto != tc.photo || me.AvatarConsent {
			t.Errorf("after %d: has_telegram_photo %v, consent %v", tc.status, me.HasTelegramPhoto, me.AvatarConsent)
		}
	}
	// A late answer for an old link must not erase a newer one.
	if err := m.db.Gorm.Exec(`UPDATE users SET tg_photo_url = 'https://t.me/new.jpg' WHERE tg_id = ?`, tgBoris).Error; err != nil {
		t.Fatal(err)
	}
	if err := m.db.ForgetTelegramPhoto(t.Context(), m.uid[tgBoris], link); err != nil {
		t.Fatal(err)
	}
	var me userJSON
	m.expect(m.do("GET", "/me", m.tok[tgBoris], nil), 200).decode(t, &me)
	if !me.HasTelegramPhoto {
		t.Error("the newer link was erased")
	}
}

func TestAvatarConsent(t *testing.T) {
	m := newMarket(t)
	m.avatars.SetFetcher(&http.Client{Transport: fakeTelegram{img: testJPEG(t, 200, 200, nil)}}, func(u string) bool { return strings.HasPrefix(u, "https://t.me/") })
	if err := m.db.Gorm.Exec(`UPDATE users SET tg_photo_url = 'https://t.me/i/userpic/320/boris.jpg' WHERE tg_id = ?`, tgBoris).Error; err != nil {
		t.Fatal(err)
	}
	m.expect(m.do("PATCH", "/me", m.tok[tgClara], `{"avatar_consent":true}`), 422) // Clara has no Telegram photo

	var me userJSON
	m.expect(m.do("PATCH", "/me", m.tok[tgBoris], `{"avatar_consent":true}`), 200).decode(t, &me)
	if me.AvatarURL == nil || !strings.HasPrefix(*me.AvatarURL, "/api/v1/avatars/") || strings.Contains(*me.AvatarURL, "t.me") {
		t.Fatalf("own avatar %v", me.AvatarURL)
	}
	if resp, _ := m.fetch(*me.AvatarURL); resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("own avatar: %d", resp.StatusCode)
	}

	l := m.create(tgBoris, map[string]any{"title": "Bike"})
	if s := m.sellerAs(tgClara, l.ID); s.AvatarURL != nil {
		t.Error("Clara (no relation) must not get the avatar")
	}
	anna := m.sellerAs(tgAnna, l.ID)
	if anna.AvatarURL == nil {
		t.Fatal("Anna (inviter) gets the avatar")
	}
	if resp, b := m.fetch(*anna.AvatarURL); resp.StatusCode != 200 {
		t.Errorf("Anna's avatar URL %s: %d %s", *anna.AvatarURL, resp.StatusCode, b)
	}
	// Re-signing Anna's URL for Clara fails the signature; a valid signature
	// for Clara would still fail the identity check.
	u, _ := url.Parse(*anna.AvatarURL)
	q := u.Query()
	q.Set("u", strconv.FormatInt(m.uid[tgClara], 10))
	if resp, _ := m.fetch(u.Path + "?" + q.Encode()); resp.StatusCode != 404 {
		t.Errorf("forged avatar URL: %d", resp.StatusCode)
	}

	m.expect(m.do("PATCH", "/me", m.tok[tgBoris], `{"avatar_consent":false}`), 200).decode(t, &me)
	if me.AvatarURL != nil {
		t.Error("avatar still offered after withdrawing consent")
	}
	if resp, _ := m.fetch(*anna.AvatarURL); resp.StatusCode != 404 {
		t.Errorf("withdrawn avatar still served: %d", resp.StatusCode)
	}
}

func TestChatSafetyWarnings(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Phone"})
	conv := m.start(tgClara, l.ID, map[string]any{"body": "Is it available?"})
	m.expect(m.say(tgBoris, conv, map[string]any{"body": "Yes. Prepayment to card 4276 3800 1234 5679, or text me on WhatsApp +7 916 123-45-67"}), 201)

	type msg struct {
		Mine     bool     `json:"mine"`
		Body     string   `json:"body"`
		Warnings []string `json:"warnings"`
	}
	read := func(tg int64) []msg {
		var page struct{ Messages []msg }
		m.expect(m.do("GET", fmt.Sprintf("/conversations/%d/messages", conv), m.tok[tg], nil), 200).decode(t, &page)
		return page.Messages
	}
	got := read(tgClara)
	if diff := cmp.Diff([]string{"card", "prepayment", "phone", "messenger"}, got[0].Warnings); diff != "" {
		t.Errorf("Clara's warnings on Boris's message (-want +got):\n%s", diff)
	}
	if got[1].Warnings != nil {
		t.Errorf("own message carries warnings: %v", got[1].Warnings)
	}
	for _, mm := range read(tgBoris) {
		if mm.Warnings != nil {
			t.Errorf("the author sees warnings on %q", mm.Body)
		}
	}
	// After a reservation contacts are exchanged anyway: only payment hints stay.
	m.expect(m.reserve(tgBoris, l.ID, tgClara, nil), 201)
	if diff := cmp.Diff([]string{"card", "prepayment"}, read(tgClara)[0].Warnings); diff != "" {
		t.Errorf("after the deal (-want +got):\n%s", diff)
	}
}
