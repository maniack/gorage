//go:build integration

package api

import (
	"fmt"
	"net/url"
	"slices"
	"testing"
	"time"
)

type listing struct {
	ID          int64   `json:"id"`
	Title       string  `json:"title"`
	Status      string  `json:"status"`
	PriceAmount *string `json:"price_amount"`
	Currency    *string `json:"currency"`
	Favorite    bool    `json:"favorite"`
	IsMine      bool    `json:"is_mine"`
	Communities []struct {
		ID    int64  `json:"id"`
		Title string `json:"title"`
	} `json:"communities"`
	Seller struct {
		DisplayName string `json:"display_name"`
	} `json:"seller"`
}

type page struct {
	Listings   []listing `json:"listings"`
	NextCursor *string   `json:"next_cursor"`
}

// market: Maple House (owner Anna; Boris, Clara) and Old Friends (owner
// Fyodor; Clara, Emma; Dmitry pending). Gleb belongs nowhere.
type market struct {
	*fixture
	maple, friends int64
	deals          int // completedDeal counter, for distinct titles
}

func newMarket(t *testing.T) *market {
	t.Helper()
	f := newFixture(t, "members")
	m := &market{fixture: f, maple: f.cid}
	f.invitedBy(tgAnna, tgBoris)
	f.invitedBy(tgAnna, tgClara)

	var c community
	f.expect(f.do("POST", "/communities", f.tok[tgFyodor], `{"slug":"old-friends","title":"Old Friends","invite_policy":"approval"}`), 201).decode(t, &c)
	m.friends = c.ID
	f.cid = m.friends
	for _, tg := range []int64{tgClara, tgEmma, tgDmitry} {
		f.join(tg, f.invite(tgFyodor, nil).Code)
	}
	for _, tg := range []int64{tgClara, tgEmma} {
		f.expect(f.setMember(tgFyodor, tg, `{"status":"active"}`, false), 200)
	}
	f.cid = m.maple
	return m
}

func (m *market) create(tg int64, body map[string]any) listing {
	m.t.Helper()
	full := map[string]any{"title": "Thing", "category": "furniture", "condition": "good", "price_type": "negotiable", "price_amount": "100", "currency": "EUR"}
	for k, v := range body {
		full[k] = v
	}
	var l listing
	m.expect(m.do("POST", "/listings", m.tok[tg], full), 201).decode(m.t, &l)
	return l
}

func (m *market) feed(tg int64, query string) page {
	m.t.Helper()
	var p page
	m.expect(m.do("GET", "/listings?"+query, m.tok[tg], nil), 200).decode(m.t, &p)
	return p
}

func titles(p page) []string {
	out := make([]string, 0, len(p.Listings))
	for _, l := range p.Listings {
		out = append(out, l.Title)
	}
	slices.Sort(out)
	return out
}

// sees reports whether tg can open the listing; for listings that belong
// in a feed it also checks that the feed agrees.
func (m *market) sees(tg int64, l listing) bool {
	m.t.Helper()
	status := m.do("GET", fmt.Sprintf("/listings/%d", l.ID), m.tok[tg], nil).status
	inFeed := slices.Contains(titles(m.feed(tg, "")), l.Title)
	if (status == 200) != inFeed && (l.Status == "active" || l.Status == "reserved") {
		m.t.Errorf("%d: detail %d but in feed %v for %q", tg, status, inFeed, l.Title)
	}
	return status == 200
}

func (m *market) setStatus(id int64, status string) {
	m.t.Helper()
	if err := m.db.Gorm.Exec(`UPDATE listings SET status = ? WHERE id = ?`, status, id).Error; err != nil {
		m.t.Fatal(err)
	}
}

func TestListingVisibility(t *testing.T) {
	m := newMarket(t)
	local := m.create(tgBoris, map[string]any{"title": "Maple only", "visibility": "communities"})
	global := m.create(tgBoris, map[string]any{"title": "Everyone", "visibility": "instance"})

	for _, tc := range []struct {
		name          string
		tg            int64
		local, global bool
	}{
		{"seller", tgBoris, true, true},
		{"member of the listing's community", tgClara, true, true},
		{"owner of the listing's community", tgAnna, true, true},
		{"member of another community", tgEmma, false, true},
		{"only pending somewhere", tgDmitry, false, false},
		{"member nowhere", tgGleb, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := m.sees(tc.tg, local); got != tc.local {
				t.Errorf("communities listing: %v, want %v", got, tc.local)
			}
			if got := m.sees(tc.tg, global); got != tc.global {
				t.Errorf("instance listing: %v, want %v", got, tc.global)
			}
		})
	}

	t.Run("a suspended viewer loses the community's listings", func(t *testing.T) {
		m.expect(m.setMember(tgAnna, tgClara, `{"status":"suspended"}`, false), 200)
		defer func() { m.expect(m.setMember(tgAnna, tgClara, `{"status":"active"}`, false), 200) }()
		if m.sees(tgClara, local) {
			t.Error("suspended Clara still sees the Maple listing")
		}
		if !m.sees(tgClara, global) {
			t.Error("Clara is active in Old Friends and must still see instance listings")
		}
	})

	t.Run("a suspended seller's listings disappear", func(t *testing.T) {
		m.expect(m.setMember(tgAnna, tgBoris, `{"status":"suspended"}`, false), 200)
		defer func() { m.expect(m.setMember(tgAnna, tgBoris, `{"status":"active"}`, false), 200) }()
		for _, tg := range []int64{tgAnna, tgClara, tgEmma} {
			if m.sees(tg, local) || m.sees(tg, global) {
				t.Errorf("%d still sees listings of a suspended seller", tg)
			}
		}
		if !m.sees(tgBoris, local) {
			t.Error("the seller always sees their own listing")
		}
	})

	t.Run("a banned seller's listings disappear", func(t *testing.T) {
		if err := m.db.Gorm.Exec(`UPDATE users SET banned_at = now() WHERE tg_id = ?`, tgBoris).Error; err != nil {
			t.Fatal(err)
		}
		defer m.db.Gorm.Exec(`UPDATE users SET banned_at = NULL WHERE tg_id = ?`, tgBoris)
		if m.sees(tgClara, global) {
			t.Error("Clara sees a banned seller's listing")
		}
	})

	t.Run("drafts and archived listings are the seller's only", func(t *testing.T) {
		draft := m.create(tgBoris, map[string]any{"title": "Draft", "status": "draft"})
		archived := m.create(tgBoris, map[string]any{"title": "Archived"})
		m.expect(m.do("PATCH", fmt.Sprintf("/listings/%d", archived.ID), m.tok[tgBoris], `{"status":"archived"}`), 200).decode(t, &archived)
		for _, l := range []listing{draft, archived} {
			if m.sees(tgClara, l) {
				t.Errorf("Clara sees %q", l.Title)
			}
			if !m.sees(tgBoris, l) {
				t.Errorf("the seller does not see %q", l.Title)
			}
		}
		mine := titles(m.feed(tgBoris, "mine=true"))
		if !slices.Contains(mine, "Draft") || !slices.Contains(mine, "Archived") {
			t.Errorf("mine = %v", mine)
		}
		if got := titles(m.feed(tgBoris, "mine=true&status=draft")); !slices.Equal(got, []string{"Draft"}) {
			t.Errorf("mine drafts = %v", got)
		}
		m.expect(m.do("GET", "/listings?status=draft", m.tok[tgClara], nil), 400)
	})

	t.Run("hidden listings: seller and the community's moderators", func(t *testing.T) {
		hidden := m.create(tgBoris, map[string]any{"title": "Hidden"})
		m.setStatus(hidden.ID, "hidden")
		hidden.Status = "hidden"
		if m.sees(tgClara, hidden) {
			t.Error("a member sees a hidden listing")
		}
		if !m.sees(tgAnna, hidden) || !m.sees(tgBoris, hidden) {
			t.Error("the owner and the seller must see a hidden listing")
		}
		if slices.Contains(titles(m.feed(tgAnna, "")), "Hidden") {
			t.Error("hidden listings are not part of the feed")
		}
	})

	t.Run("a sold listing stays reachable but leaves the feed", func(t *testing.T) {
		sold := m.create(tgBoris, map[string]any{"title": "Sold"})
		m.setStatus(sold.ID, "sold")
		sold.Status = "sold"
		if !m.sees(tgClara, sold) || slices.Contains(titles(m.feed(tgClara, "")), "Sold") {
			t.Error("sold listing")
		}
	})

	t.Run("communities shown are those the viewer shares", func(t *testing.T) {
		both := m.create(tgClara, map[string]any{"title": "Both"})
		var l listing
		m.expect(m.do("GET", fmt.Sprintf("/listings/%d", both.ID), m.tok[tgEmma], nil), 200).decode(t, &l)
		if len(l.Communities) != 1 || l.Communities[0].Title != "Old Friends" {
			t.Errorf("Emma sees communities %+v", l.Communities)
		}
		m.expect(m.do("GET", fmt.Sprintf("/listings/%d", both.ID), m.tok[tgClara], nil), 200).decode(t, &l)
		if len(l.Communities) != 2 {
			t.Errorf("the seller sees communities %+v", l.Communities)
		}
	})
}

func TestListingEditing(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Chair", "status": "draft"})
	path := fmt.Sprintf("/listings/%d", l.ID)

	m.expect(m.do("PATCH", path, m.tok[tgClara], `{"title":"Mine now"}`), 404) // a draft is invisible to Clara
	m.expect(m.do("PATCH", path, m.tok[tgBoris], `{"status":"active"}`), 200)
	if code := m.expect(m.do("PATCH", path, m.tok[tgClara], `{"title":"Mine now"}`), 403).errorCode(t); code != CodeForbidden {
		t.Errorf("code %q", code)
	}
	var got listing
	m.expect(m.do("PATCH", path, m.tok[tgBoris], `{"title":"Chair, oak","price_type":"free"}`), 200).decode(t, &got)
	if got.Title != "Chair, oak" || got.PriceAmount != nil || got.Currency != nil {
		t.Errorf("after patch %+v", got)
	}
	m.expect(m.do("PATCH", path, m.tok[tgBoris], `{"status":"sold"}`), 422)
	m.expect(m.do("PATCH", path, m.tok[tgBoris], `{"status":"archived"}`), 200)
	m.expect(m.do("PATCH", path, m.tok[tgBoris], `{"status":"active"}`), 409) // archived is final in this step
	m.expect(m.do("PATCH", "/listings/999999", m.tok[tgBoris], `{"title":"x"}`), 404)

	t.Run("publishing a draft bumps it", func(t *testing.T) {
		d := m.create(tgBoris, map[string]any{"title": "Late draft", "status": "draft"})
		m.create(tgBoris, map[string]any{"title": "Newer"})
		m.clock.Advance(time.Minute)
		m.expect(m.do("PATCH", fmt.Sprintf("/listings/%d", d.ID), m.tok[tgBoris], `{"status":"active"}`), 200)
		if first := m.feed(tgClara, "").Listings[0].Title; first != "Late draft" {
			t.Errorf("feed starts with %q", first)
		}
	})
}

func TestListingValidation(t *testing.T) {
	m := newMarket(t)
	for _, tc := range []struct {
		name   string
		tg     int64
		body   map[string]any
		status int
	}{
		{"no title", tgBoris, map[string]any{"title": " "}, 422},
		{"long title", tgBoris, map[string]any{"title": string(make([]rune, 121))}, 422},
		{"unknown category", tgBoris, map[string]any{"category": "weapons"}, 422},
		{"unknown condition", tgBoris, map[string]any{"condition": "broken"}, 422},
		{"unknown price type", tgBoris, map[string]any{"price_type": "auction"}, 422},
		{"zero price", tgBoris, map[string]any{"price_amount": "0"}, 422},
		{"negative price", tgBoris, map[string]any{"price_amount": "-5"}, 422},
		{"price is not a number", tgBoris, map[string]any{"price_amount": "ten"}, 422},
		{"price as a JSON number", tgBoris, map[string]any{"price_amount": 10}, 400},
		{"no price", tgBoris, map[string]any{"price_amount": nil}, 422},
		{"kopecks beyond two places", tgBoris, map[string]any{"price_amount": "10.123", "currency": "RUB"}, 422},
		{"yen has no minor units", tgBoris, map[string]any{"price_amount": "100.5", "currency": "JPY"}, 422},
		{"unknown currency", tgBoris, map[string]any{"currency": "XXX"}, 422},
		{"lowercase currency", tgBoris, map[string]any{"currency": "eur"}, 422},
		{"foreign community", tgBoris, map[string]any{"community_ids": []int64{m.friends}}, 422},
		{"unknown visibility", tgBoris, map[string]any{"visibility": "public"}, 422},
		{"born sold", tgBoris, map[string]any{"status": "sold"}, 422},
		{"member nowhere", tgGleb, map[string]any{}, 403},
		{"only pending", tgDmitry, map[string]any{}, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			full := map[string]any{"title": "Thing", "category": "furniture", "condition": "good", "price_type": "fixed", "price_amount": "100", "currency": "EUR"}
			for k, v := range tc.body {
				if v == nil {
					delete(full, k)
				} else {
					full[k] = v
				}
			}
			m.expect(m.do("POST", "/listings", m.tok[tc.tg], full), tc.status)
		})
	}

	ok := m.create(tgBoris, map[string]any{"price_amount": "1500", "currency": "RUB"})
	if *ok.PriceAmount != "1500.00" || *ok.Currency != "RUB" {
		t.Errorf("price %v %v", *ok.PriceAmount, *ok.Currency)
	}
	yen := m.create(tgBoris, map[string]any{"price_amount": "1500", "currency": "JPY"})
	if *yen.PriceAmount != "1500" {
		t.Errorf("yen %v", *yen.PriceAmount)
	}
	free := m.create(tgBoris, map[string]any{"price_type": "free", "price_amount": "5"})
	if free.PriceAmount != nil {
		t.Errorf("free listing kept a price: %v", *free.PriceAmount)
	}
}

func TestSearchAndFilters(t *testing.T) {
	m := newMarket(t)
	m.create(tgBoris, map[string]any{"title": "Стулья деревянные, 4 шт", "description": "Крепкие, со спинками", "price_amount": "2000", "currency": "RUB"})
	m.create(tgBoris, map[string]any{"title": "iPhone 13 Pro", "category": "electronics", "price_amount": "450"})
	m.create(tgClara, map[string]any{"title": "Детская коляска", "category": "kids", "price_type": "free"})
	m.create(tgClara, map[string]any{"title": "Lamp", "description": "Desk lamp with a chair clamp", "price_type": "negotiable", "price_amount": "15"})

	for _, tc := range []struct {
		query string
		want  []string
	}{
		{"q=" + url.QueryEscape("стул"), []string{"Стулья деревянные, 4 шт"}},
		{"q=" + url.QueryEscape("крепкий"), []string{"Стулья деревянные, 4 шт"}}, // word form in the description
		{"q=iphone", []string{"iPhone 13 Pro"}},
		{"q=" + url.QueryEscape("коляски"), []string{"Детская коляска"}},
		{"q=chair", []string{"Lamp"}},
		{"q=" + url.QueryEscape("диван"), []string{}},
		{"q=" + url.QueryEscape(`"desk lamp"`), []string{"Lamp"}},
		// However it is typed, and by a part of a word.
		{"q=" + url.QueryEscape("СТУЛЬЯ"), []string{"Стулья деревянные, 4 шт"}},
		{"q=" + url.QueryEscape("детская КОЛЯСКА"), []string{"Детская коляска"}},
		{"q=IPHONE", []string{"iPhone 13 Pro"}},
		{"q=phone", []string{"iPhone 13 Pro"}},
		{"q=" + url.QueryEscape("деревян"), []string{"Стулья деревянные, 4 шт"}},
		{"q=" + url.QueryEscape("коляс"), []string{"Детская коляска"}},
		{"q=chairs", []string{"Lamp"}},
		{"q=" + url.QueryEscape("стулья для кухни"), []string{}}, // both words count
		{"q=" + url.QueryEscape("стулья со спинкой"), []string{"Стулья деревянные, 4 шт"}},
		{"q=" + url.QueryEscape("крёпкие"), []string{"Стулья деревянные, 4 шт"}}, // ё and е
		{"q=" + url.QueryEscape("электроника"), []string{"iPhone 13 Pro"}},       // the category
		{"q=" + url.QueryEscape("lamp -desk"), []string{}},
		{"q=" + url.QueryEscape("%_'\\ :*&|!"), []string{"Lamp", "iPhone 13 Pro", "Детская коляска", "Стулья деревянные, 4 шт"}}, // no words
		{"q=" + url.QueryEscape("lamp' | :*"), []string{"Lamp"}},
		{"category=kids", []string{"Детская коляска"}},
		{"price_type=free", []string{"Детская коляска"}},
		{"min=100&max=1000", []string{"iPhone 13 Pro"}},
		{"max=20", []string{"Lamp"}},
		{fmt.Sprintf("community=%d", m.friends), []string{"Lamp", "Детская коляска"}},
	} {
		t.Run(tc.query, func(t *testing.T) {
			if got := titles(m.feed(tgClara, tc.query)); !slices.Equal(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}

	// Emma shares only Old Friends with Clara and nothing with Boris.
	if got := titles(m.feed(tgEmma, "")); !slices.Equal(got, []string{"Lamp", "Детская коляска"}) {
		t.Errorf("Emma's feed %v", got)
	}
	m.expect(m.do("GET", fmt.Sprintf("/listings?community=%d", m.maple), m.tok[tgEmma], nil), 404)
	for _, q := range []string{"category=weapons", "price_type=auction"} {
		m.expect(m.do("GET", "/listings?"+q, m.tok[tgClara], nil), 422)
	}
	for _, q := range []string{"min=abc", "max=-1", "mine=maybe", "limit=0", "limit=51", "cursor=!!", "community=x"} {
		m.expect(m.do("GET", "/listings?"+q, m.tok[tgClara], nil), 400)
	}
}

func TestFeedPagination(t *testing.T) {
	m := newMarket(t)
	var want []string
	for i := range 7 {
		title := fmt.Sprintf("Item %d", i)
		m.create(tgBoris, map[string]any{"title": title})
		want = append(want, title)
	}
	var got []string
	cursor := ""
	for pages := 0; ; pages++ {
		if pages > 10 {
			t.Fatal("pagination does not end")
		}
		p := m.feed(tgClara, "limit=3"+cursor)
		for _, l := range p.Listings {
			got = append(got, l.Title)
		}
		if p.NextCursor == nil {
			break
		}
		cursor = "&cursor=" + *p.NextCursor
	}
	slices.Reverse(want) // newest first
	if !slices.Equal(got, want) {
		t.Errorf("pages %v, want %v", got, want)
	}
}

func TestFavorites(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Bike"})
	draft := m.create(tgBoris, map[string]any{"title": "Draft", "status": "draft"})
	fav := fmt.Sprintf("/listings/%d/favorite", l.ID)

	m.expect(m.do("PUT", fav, m.tok[tgClara], nil), 204)
	m.expect(m.do("PUT", fav, m.tok[tgClara], nil), 204) // idempotent
	if got := titles(m.feed(tgClara, "favorites=true")); !slices.Equal(got, []string{"Bike"}) {
		t.Errorf("favorites %v", got)
	}
	var got listing
	m.expect(m.do("GET", fmt.Sprintf("/listings/%d", l.ID), m.tok[tgClara], nil), 200).decode(t, &got)
	if !got.Favorite || got.IsMine {
		t.Errorf("listing %+v", got)
	}
	m.expect(m.do("DELETE", fav, m.tok[tgClara], nil), 204)
	if got := titles(m.feed(tgClara, "favorites=true")); len(got) != 0 {
		t.Errorf("favorites after removal %v", got)
	}
	m.expect(m.do("PUT", fmt.Sprintf("/listings/%d/favorite", draft.ID), m.tok[tgClara], nil), 404)
	m.expect(m.do("PUT", fav, m.tok[tgEmma], nil), 404)
	m.expect(m.do("PUT", fav, "", nil), 401)
}
