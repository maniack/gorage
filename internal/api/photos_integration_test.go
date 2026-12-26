//go:build integration

package api

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

type photo struct {
	ID       int64  `json:"id"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	ThumbURL string `json:"thumb_url"`
	FullURL  string `json:"full_url"`
}

func testJPEG(t *testing.T, w, h int, extra []byte) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 128, 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	if extra != nil { // an APP15 segment carrying a marker, right after SOI
		seg := append([]byte{0xFF, 0xEF, byte((len(extra) + 2) >> 8), byte(len(extra) + 2)}, extra...)
		data = append(append(append([]byte{}, data[:2]...), seg...), data[2:]...)
	}
	return data
}

func (m *market) upload(tg, listingID int64, field string, data []byte) response {
	m.t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	fw, err := w.CreateFormFile(field, "photo.jpg")
	if err != nil {
		m.t.Fatal(err)
	}
	_, _ = fw.Write(data)
	_ = w.Close()
	req, err := http.NewRequestWithContext(m.t.Context(), "POST", fmt.Sprintf("%s/listings/%d/photos", m.url, listingID), &body)
	if err != nil {
		m.t.Fatal(err)
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	if tg != 0 {
		req.Header.Set("Authorization", "Bearer "+m.tok[tg])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		m.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return response{status: resp.StatusCode, body: b, header: resp.Header}
}

// fetch GETs a signed photo path without any Authorization header.
func (m *market) fetch(path string, headers ...string) (*http.Response, []byte) {
	m.t.Helper()
	base := strings.TrimSuffix(m.url, "/api/v1")
	req, err := http.NewRequestWithContext(m.t.Context(), "GET", base+path, nil)
	if err != nil {
		m.t.Fatal(err)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		m.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, b
}

func (m *market) photosOf(tg, listingID int64) []photo {
	m.t.Helper()
	var l struct {
		Photos   []photo `json:"photos"`
		CoverURL *string `json:"cover_url"`
	}
	m.expect(m.do("GET", fmt.Sprintf("/listings/%d", listingID), m.tok[tg], nil), 200).decode(m.t, &l)
	return l.Photos
}

func TestPhotoUploadAndServe(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Lamp"})

	var p photo
	m.expect(m.upload(tgBoris, l.ID, "photo", testJPEG(t, 2400, 1600, []byte("SECRET-METADATA"))), 201).decode(t, &p)
	if p.Width != 1600 || p.Height != 1066 {
		t.Errorf("full size %dx%d", p.Width, p.Height)
	}

	// Clara sees the listing, gets her own signed URLs, and the files.
	ps := m.photosOf(tgClara, l.ID)
	if len(ps) != 1 {
		t.Fatalf("photos %+v", ps)
	}
	if ps[0].ThumbURL == p.ThumbURL {
		t.Error("URLs must be signed per viewer")
	}
	for _, u := range []string{ps[0].ThumbURL, ps[0].FullURL} {
		resp, body := m.fetch(u)
		if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/jpeg" {
			t.Fatalf("%s: %d %s", u, resp.StatusCode, resp.Header.Get("Content-Type"))
		}
		if cc := resp.Header.Get("Cache-Control"); !strings.HasPrefix(cc, "private, max-age=") {
			t.Errorf("Cache-Control %q", cc)
		}
		if bytes.Contains(body, []byte("SECRET-METADATA")) {
			t.Error("metadata survived re-encoding")
		}
		if _, err := jpeg.Decode(bytes.NewReader(body)); err != nil {
			t.Error(err)
		}
		again, _ := m.fetch(u, "If-None-Match", resp.Header.Get("ETag"))
		if again.StatusCode != http.StatusNotModified {
			t.Errorf("conditional GET: %d", again.StatusCode)
		}
	}

	// The feed card carries the cover thumbnail.
	var feed struct {
		Listings []struct {
			ID       int64   `json:"id"`
			CoverURL *string `json:"cover_url"`
		} `json:"listings"`
	}
	m.expect(m.do("GET", "/listings", m.tok[tgClara], nil), 200).decode(t, &feed)
	if len(feed.Listings) == 0 || feed.Listings[0].CoverURL == nil || *feed.Listings[0].CoverURL != ps[0].ThumbURL {
		t.Errorf("cover %+v", feed.Listings)
	}
}

func TestPhotoAccess(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Maple only"})
	m.expect(m.upload(tgBoris, l.ID, "photo", testJPEG(t, 64, 64, nil)), 201)
	clara := m.photosOf(tgClara, l.ID)[0].ThumbURL

	m.expect(m.do("GET", fmt.Sprintf("/listings/%d", l.ID), m.tok[tgEmma], nil), 404) // Emma gets no URLs at all

	u, _ := url.Parse(clara)
	q := u.Query()
	q.Set("u", fmt.Sprint(m.uid[tgEmma]))
	forged := u.Path + "?" + q.Encode()
	for name, path := range map[string]string{
		"forged viewer": forged,
		"other size":    strings.Replace(clara, "/thumb?", "/full?", 1),
		"unsigned":      u.Path,
		"unknown size":  strings.Replace(clara, "/thumb?", "/huge?", 1),
		"unknown photo": strings.Replace(clara, fmt.Sprintf("/photos/%d/", m.photosOf(tgClara, l.ID)[0].ID), "/photos/999999/", 1),
	} {
		if resp, _ := m.fetch(path); resp.StatusCode != 404 {
			t.Errorf("%s: %d", name, resp.StatusCode)
		}
	}

	t.Run("access ends with membership", func(t *testing.T) {
		m.expect(m.setMember(tgAnna, tgClara, `{"status":"suspended"}`, false), 200)
		defer func() { m.expect(m.setMember(tgAnna, tgClara, `{"status":"active"}`, false), 200) }()
		if resp, _ := m.fetch(clara); resp.StatusCode != 404 {
			t.Errorf("suspended Clara still loads the photo: %d", resp.StatusCode)
		}
	})

	t.Run("signed URLs expire", func(t *testing.T) {
		if resp, _ := m.fetch(clara); resp.StatusCode != 200 {
			t.Fatalf("before expiry: %d", resp.StatusCode)
		}
		m.clock.Advance(3 * time.Hour)
		if resp, _ := m.fetch(clara); resp.StatusCode != 404 {
			t.Errorf("after expiry: %d", resp.StatusCode)
		}
	})

	t.Run("draft photos are the seller's only", func(t *testing.T) {
		d := m.create(tgBoris, map[string]any{"title": "Draft", "status": "draft"})
		m.expect(m.upload(tgBoris, d.ID, "photo", testJPEG(t, 32, 32, nil)), 201)
		own := m.photosOf(tgBoris, d.ID)[0].ThumbURL
		if resp, _ := m.fetch(own); resp.StatusCode != 200 {
			t.Errorf("seller: %d", resp.StatusCode)
		}
		m.expect(m.do("GET", fmt.Sprintf("/listings/%d", d.ID), m.tok[tgClara], nil), 404)
	})
}

func TestPhotoManagement(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Bike"})
	img := testJPEG(t, 32, 32, nil)

	m.expect(m.upload(tgClara, l.ID, "photo", img), 403)
	m.expect(m.upload(tgEmma, l.ID, "photo", img), 404)
	m.expect(m.upload(0, l.ID, "photo", img), 401)
	m.expect(m.upload(tgBoris, l.ID, "file", img), 400)
	if code := m.expect(m.upload(tgBoris, l.ID, "photo", []byte("GIF89a not really")), 422).errorCode(t); code != CodeInvalidImage {
		t.Errorf("code %q", code)
	}
	m.expect(m.upload(tgBoris, l.ID, "photo", append(img, make([]byte, 11<<20)...)), 413)
	m.expect(m.do("POST", fmt.Sprintf("/listings/%d/photos", l.ID), m.tok[tgBoris], `{"photo":"x"}`), 400)

	var ids []int64
	for range 10 {
		var p photo
		m.expect(m.upload(tgBoris, l.ID, "photo", img), 201).decode(t, &p)
		ids = append(ids, p.ID)
	}
	m.expect(m.upload(tgBoris, l.ID, "photo", img), 422) // eleventh

	// Reorder: the last becomes the cover.
	reversed := make([]int64, len(ids))
	for i, id := range ids {
		reversed[len(ids)-1-i] = id
	}
	m.expect(m.do("PATCH", fmt.Sprintf("/listings/%d/photos", l.ID), m.tok[tgBoris], map[string]any{"photo_ids": reversed}), 200)
	if got := m.photosOf(tgClara, l.ID)[0].ID; got != ids[9] {
		t.Errorf("cover %d, want %d", got, ids[9])
	}
	m.expect(m.do("PATCH", fmt.Sprintf("/listings/%d/photos", l.ID), m.tok[tgBoris], map[string]any{"photo_ids": ids[:9]}), 422)
	m.expect(m.do("PATCH", fmt.Sprintf("/listings/%d/photos", l.ID), m.tok[tgClara], map[string]any{"photo_ids": ids}), 403)

	// Delete closes the gap and removes the files.
	gone := m.photosOf(tgBoris, l.ID)[0]
	m.expect(m.do("DELETE", fmt.Sprintf("/listings/%d/photos/%d", l.ID, gone.ID), m.tok[tgBoris], nil), 204)
	m.expect(m.do("DELETE", fmt.Sprintf("/listings/%d/photos/%d", l.ID, gone.ID), m.tok[tgBoris], nil), 404)
	if resp, _ := m.fetch(gone.ThumbURL); resp.StatusCode != 404 {
		t.Errorf("deleted photo still served: %d", resp.StatusCode)
	}
	left := m.photosOf(tgBoris, l.ID)
	if len(left) != 9 {
		t.Fatalf("%d photos left", len(left))
	}
	m.expect(m.upload(tgBoris, l.ID, "photo", img), 201) // room again

	// No photo changes once the listing is archived.
	m.expect(m.do("PATCH", fmt.Sprintf("/listings/%d", l.ID), m.tok[tgBoris], `{"status":"archived"}`), 200)
	m.expect(m.upload(tgBoris, l.ID, "photo", img), 409)
}
