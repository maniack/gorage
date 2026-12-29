//go:build integration

package command

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/maniack/gorage/internal/testutil/pgtest"
)

// The dev identities of deploy/dev/users.yaml.
const (
	anna   = 100001 // instance admin, owner of Maple House
	boris  = 100002 // moderator of Maple House
	clara  = 100003 // Maple House and Old Friends
	dmitry = 100004 // Maple House
	emma   = 100005 // owner of Old Friends
	fyodor = 100006 // waits for approval in Old Friends
)

type obj = map[string]any

// walkthrough drives a running server over HTTP the way the SPA does. It is
// docs/MVP-CHECKLIST.md as a test: keep both in step.
type walkthrough struct {
	t     *testing.T
	base  string
	token map[int64]string
	id    map[int64]int64
}

func startSeeded(t *testing.T) *walkthrough {
	t.Helper()
	unsetEnv(t)
	t.Setenv("GORAGE_DB_DSN", pgtest.NewDatabase(t))
	dir := filepath.Join("..", "..", "deploy", "dev")
	app, ops := freeAddr(t), freeAddr(t)
	args := []string{"gorage", "--dev", "--listen", app, "--ops-listen", ops, "--fx-provider", "none", "--admin-tg-ids", "100001",
		"--blob-url", "file://" + t.TempDir(), "--dev-users-file", filepath.Join(dir, "users.yaml"), "--dev-seed-file", filepath.Join(dir, "seed.yaml")}
	var out, errOut syncBuffer
	if err := New("test", &out, &errOut).Run(t.Context(), append(slices.Clone(args), "dev", "seed")); err != nil {
		t.Fatalf("dev seed: %v\n%s", err, errOut.String())
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- New("test", &out, &errOut).Run(ctx, append(slices.Clone(args), "serve")) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("serve: %v", err)
		}
		if t.Failed() {
			t.Logf("server log:\n%s", errOut.String())
		}
	})
	waitStatus(t, "http://"+ops+"/readyz", http.StatusOK)
	return signedIn(t, app)
}

// signedIn signs every dev identity in to the server at app.
func signedIn(t *testing.T, app string) *walkthrough {
	t.Helper()
	w := &walkthrough{t: t, base: "http://" + app + "/api/v1", token: map[int64]string{}, id: map[int64]int64{}}
	for _, tg := range []int64{anna, boris, clara, dmitry, emma, fyodor} {
		s := w.post(0, "/auth/dev", obj{"tg_id": tg})
		w.token[tg] = s["token"].(string)
		w.id[tg] = num(s["user"].(obj)["id"])
	}
	return w
}

func num(v any) int64 { return int64(v.(float64)) }

func (w *walkthrough) send(as int64, method, path, contentType string, body io.Reader) (int, []byte) {
	w.t.Helper()
	req, err := http.NewRequestWithContext(w.t.Context(), method, w.base+path, body)
	if err != nil {
		w.t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if as != 0 {
		req.Header.Set("Authorization", "Bearer "+w.token[as])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		w.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		w.t.Fatal(err)
	}
	return resp.StatusCode, data
}

func (w *walkthrough) status(as int64, method, path string, body any) (int, obj) {
	w.t.Helper()
	var rd io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			w.t.Fatal(err)
		}
		rd = bytes.NewReader(data)
	}
	code, data := w.send(as, method, path, "application/json", rd)
	var out obj
	if len(data) > 0 {
		if err := json.Unmarshal(data, &out); err != nil {
			w.t.Fatalf("%s %s: %q: %v", method, path, data, err)
		}
	}
	return code, out
}

func (w *walkthrough) ok(as int64, method, path string, body any) obj {
	w.t.Helper()
	code, out := w.status(as, method, path, body)
	if code < 200 || code > 299 {
		w.t.Fatalf("%s %s: status %d, %v", method, path, code, out)
	}
	return out
}

func (w *walkthrough) get(as int64, path string) obj { w.t.Helper(); return w.ok(as, "GET", path, nil) }
func (w *walkthrough) post(as int64, path string, body any) obj {
	w.t.Helper()
	return w.ok(as, "POST", path, body)
}
func (w *walkthrough) patch(as int64, path string, body any) obj {
	w.t.Helper()
	return w.ok(as, "PATCH", path, body)
}

func (w *walkthrough) refused(want int, as int64, method, path string, body any) {
	w.t.Helper()
	if code, out := w.status(as, method, path, body); code != want {
		w.t.Fatalf("%s %s: status %d, want %d; %v", method, path, code, want, out)
	}
}

// feed returns the titles and ids of a feed's first page of 50.
func (w *walkthrough) feed(as int64, query string) map[string]int64 {
	w.t.Helper()
	out := map[string]int64{}
	for _, l := range w.get(as, "/listings?limit=50&"+query)["listings"].([]any) {
		out[l.(obj)["title"].(string)] = num(l.(obj)["id"])
	}
	return out
}

func (w *walkthrough) community(as int64, slug string) int64 {
	w.t.Helper()
	for _, c := range w.get(as, "/communities")["communities"].([]any) {
		if c.(obj)["slug"] == slug {
			return num(c.(obj)["id"])
		}
	}
	w.t.Fatalf("no community %s", slug)
	return 0
}

// notified waits until the notifications page shows a template for a user.
func (w *walkthrough) notified(tg int64, template string) string {
	w.t.Helper()
	for range 100 {
		for _, n := range w.get(tg, "/dev/notifications")["notifications"].([]any) {
			if n := n.(obj); num(n["user_id"]) == w.id[tg] && n["template"] == template {
				return n["text"].(string)
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	w.t.Fatalf("%d got no %s notification", tg, template)
	return ""
}

func (w *walkthrough) upload(as, listing int64) {
	w.t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 640, 480))
	for y := range 480 {
		for x := range 640 {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 90, 255})
		}
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("photo", "photo.jpg")
	if err != nil {
		w.t.Fatal(err)
	}
	if err := jpeg.Encode(part, img, nil); err != nil {
		w.t.Fatal(err)
	}
	_ = form.Close()
	if code, data := w.send(as, "POST", fmt.Sprintf("/listings/%d/photos", listing), form.FormDataContentType(), &body); code != http.StatusCreated {
		w.t.Fatalf("upload: %d %s", code, data)
	}
}

func TestMVPWalkthrough(t *testing.T) {
	w := startSeeded(t)
	maple, friends := w.community(anna, "maple-house"), w.community(emma, "old-friends")
	var sofa, chat, deal int64
	step := func(name string, fn func(t *testing.T)) {
		t.Helper()
		if !t.Run(name, func(sub *testing.T) { w.t = sub; defer func() { w.t = t }(); fn(sub) }) {
			t.FailNow() // later steps build on this one
		}
	}

	step("1 join", func(t *testing.T) {
		inv := w.post(boris, fmt.Sprintf("/communities/%d/invites", maple), obj{})["code"].(string)
		if p := w.get(0, "/invites/"+inv); p["community"].(obj)["title"] != "Maple House 12" {
			t.Errorf("preview %v", p)
		}
		w.refused(404, fyodor, "GET", fmt.Sprintf("/communities/%d", maple), nil)
		if m := w.post(fyodor, "/invites/"+inv+"/accept", nil)["membership"].(obj); m["status"] != "active" {
			t.Errorf("Maple House admits at once: %v", m)
		}
		// Old Friends needs an approval, which the seed left pending.
		if len(w.feed(fyodor, fmt.Sprintf("community=%d", maple))) == 0 {
			t.Error("a new member sees the community's listings")
		}
		w.refused(404, fyodor, "GET", fmt.Sprintf("/listings?community=%d", friends), nil)
		w.patch(emma, fmt.Sprintf("/communities/%d/members/%d", friends, w.id[fyodor]), obj{"status": "active"})
		w.notified(fyodor, "member_approved")
		w.get(fyodor, fmt.Sprintf("/listings?community=%d", friends))
	})

	step("2 list an item", func(t *testing.T) {
		l := w.post(clara, "/listings", obj{"title": "Sofa bed", "description": "Pick up only", "category": "furniture", "condition": "good",
			"price_type": "negotiable", "price_amount": "100", "currency": "EUR", "visibility": "communities", "community_ids": []int64{maple}})
		sofa = num(l["id"])
		w.upload(clara, sofa)
		path := fmt.Sprintf("/listings/%d", sofa)
		photos := w.get(dmitry, path)["photos"].([]any)
		if len(photos) != 1 {
			t.Fatalf("photos %v", photos)
		}
		thumb := strings.TrimPrefix(photos[0].(obj)["thumb_url"].(string), "/api/v1")
		if code, data := w.send(0, "GET", thumb, "", nil); code != 200 || http.DetectContentType(data) != "image/jpeg" {
			t.Errorf("thumbnail: %d", code)
		}
		w.refused(404, emma, "GET", path, nil) // not in Maple House
		w.patch(clara, path, obj{"visibility": "instance"})
		w.get(emma, path)
		w.patch(clara, path, obj{"visibility": "communities", "community_ids": []int64{maple}})
		w.refused(404, emma, "GET", path, nil)
	})

	step("3 browse", func(t *testing.T) {
		if _, ok := w.feed(dmitry, "q=стул")["Стулья деревянные, 4 шт"]; !ok {
			t.Error("search finds Russian word forms")
		}
		if got := w.feed(dmitry, "price_type=free"); len(got) == 0 || got["Sofa bed"] != 0 {
			t.Errorf("free only: %v", got)
		}
		// Dmitry prefers roubles: 100 EUR is about 8 800 RUB at the seeded rates.
		if _, ok := w.feed(dmitry, "min=8500&max=9000")["Sofa bed"]; !ok {
			t.Error("the price range converts euros to roubles")
		}
		if rates := w.get(dmitry, "/fx/rates?base=RUB"); rates["rates"].(obj)["EUR"] == nil || rates["as_of"] == nil {
			t.Errorf("rates %v", rates)
		}
		w.ok(dmitry, "PUT", fmt.Sprintf("/listings/%d/favorite", sofa), nil)
		if got := w.feed(dmitry, "favorites=true"); len(got) != 1 {
			t.Errorf("favourites %v", got)
		}
	})

	step("4 negotiate", func(t *testing.T) {
		// Every seeded user is connected to Clara, so names are checked on a
		// listing of Dmitry's, seen by someone unrelated to him.
		for _, id := range w.feed(fyodor, "q="+url.QueryEscape("Монитор")) {
			if s := w.get(fyodor, fmt.Sprintf("/listings/%d", id))["seller"].(obj); s["display_name"] != nil || s["trust"] == nil {
				t.Errorf("a stranger sees a trust card without a name: %v", s)
			}
		}
		chat = num(w.post(dmitry, fmt.Sprintf("/listings/%d/conversations", sofa), obj{"body": "Write me on Telegram, +7 900 123-45-67", "offer_amount": "80"})["conversation_id"])
		if text := w.notified(clara, "new_offer"); strings.Contains(text, "Dmitry") {
			t.Errorf("the notification names the buyer: %s", text)
		}
		msgs := w.get(clara, fmt.Sprintf("/conversations/%d/messages", chat))["messages"].([]any)
		if warnings, _ := msgs[0].(obj)["warnings"].([]any); len(warnings) == 0 {
			t.Error("a phone number before a deal is marked for the recipient")
		}
		counter := num(w.post(clara, fmt.Sprintf("/conversations/%d/messages", chat), obj{"offer_amount": "90"})["id"])
		w.ok(dmitry, "POST", fmt.Sprintf("/conversations/%d/messages/%d/accept", chat, counter), nil)
		w.notified(clara, "offer_accepted")
		w.refused(404, emma, "GET", fmt.Sprintf("/conversations/%d", chat), nil)
	})

	step("5 reserve", func(t *testing.T) {
		w.refused(403, dmitry, "POST", fmt.Sprintf("/listings/%d/deals", sofa), obj{"buyer_id": w.id[dmitry]})
		deal = num(w.post(clara, fmt.Sprintf("/listings/%d/deals", sofa), obj{"buyer_id": w.id[dmitry], "agreed_price": "90"})["id"])
		for _, tg := range []int64{clara, dmitry} {
			if d := w.get(tg, fmt.Sprintf("/deals/%d", deal)); d["contact"] == nil {
				t.Errorf("both sides get a contact: %v", d)
			}
		}
		if text := w.notified(dmitry, "deal_reserved_buyer"); !strings.Contains(text, "https://t.me/clara") {
			t.Errorf("contact exchange: %s", text)
		}
		w.notified(clara, "deal_reserved_seller")
		w.ok(boris, "PUT", fmt.Sprintf("/listings/%d/waitlist", sofa), nil)
		w.refused(404, boris, "GET", fmt.Sprintf("/deals/%d", deal), nil)
		w.refused(409, clara, "PATCH", fmt.Sprintf("/listings/%d", sofa), obj{"title": "Another sofa"})
	})

	step("6 cancel, reserve again, complete, review", func(t *testing.T) {
		w.post(dmitry, fmt.Sprintf("/deals/%d/cancel", deal), nil)
		w.notified(boris, "listing_available")
		if d := w.get(clara, fmt.Sprintf("/deals/%d", deal)); d["contact"] != nil || d["status"] != "cancelled" {
			t.Errorf("a cancelled deal hides the contact: %v", d)
		}
		deal = num(w.post(clara, fmt.Sprintf("/listings/%d/deals", sofa), obj{"buyer_id": w.id[dmitry], "agreed_price": "85.50"})["id"])
		confirm := fmt.Sprintf("/deals/%d/confirm", deal)
		w.post(clara, confirm, nil)
		w.notified(dmitry, "deal_confirm_seller")
		w.refused(409, clara, "POST", confirm, nil)
		w.post(dmitry, confirm, nil)
		if d := w.get(clara, fmt.Sprintf("/deals/%d", deal)); d["status"] != "completed" {
			t.Errorf("deal %v", d["status"])
		}
		w.notified(clara, "review_request")
		w.post(dmitry, fmt.Sprintf("/deals/%d/review", deal), obj{"positive": true, "text": "Great sofa"})
		w.refused(409, dmitry, "POST", fmt.Sprintf("/deals/%d/review", deal), obj{"positive": true})
		if p := w.get(anna, fmt.Sprintf("/users/%d", w.id[clara])); num(p["positive"]) != 1 || num(p["deals_as_seller"]) != 1 {
			t.Errorf("profile %v", p)
		}
		if w.feed(anna, "")["Sofa bed"] != 0 {
			t.Error("a sold listing leaves the feed")
		}
	})

	step("7 moderate", func(t *testing.T) {
		monitor := w.feed(clara, "q="+url.QueryEscape("Монитор"))
		if len(monitor) != 1 {
			t.Fatalf("listing to report: %v", monitor)
		}
		var target int64
		for _, id := range monitor {
			target = id
		}
		w.post(clara, "/reports", obj{"target_type": "listing", "target_id": target, "reason": "Photo from a shop"})
		w.notified(boris, "report_new")
		w.refused(403, clara, "GET", fmt.Sprintf("/communities/%d/reports?status=open", maple), nil)
		open := w.get(boris, fmt.Sprintf("/communities/%d/reports?status=open", maple))["reports"].([]any)
		w.patch(boris, fmt.Sprintf("/reports/%d", num(open[0].(obj)["id"])), obj{"action": "hide_listing", "reason": "Not the seller's photo"})
		w.notified(dmitry, "listing_hidden")
		w.refused(404, clara, "GET", fmt.Sprintf("/listings/%d", target), nil)

		// Suspending Clara together with those she brought in (Dmitry).
		w.patch(anna, fmt.Sprintf("/communities/%d/members/%d?cascade=true", maple, w.id[clara]), obj{"status": "suspended", "reason": "Test"})
		w.refused(404, dmitry, "GET", fmt.Sprintf("/listings?community=%d", maple), nil)
		w.get(fyodor, fmt.Sprintf("/listings?community=%d", maple)) // invited by Boris

		j := w.get(fyodor, fmt.Sprintf("/communities/%d/journal", maple))
		raw, err := json.Marshal(j)
		if err != nil {
			t.Fatal(err)
		}
		if j["verified"] != true || len(j["entries"].([]any)) != 2 || strings.Contains(string(raw), "Clara") {
			t.Errorf("journal %s", raw)
		}
	})
}
