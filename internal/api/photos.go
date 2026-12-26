package api

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/maniack/gorage/internal/app"
	"github.com/maniack/gorage/internal/media"
)

// CodeInvalidImage: the upload is not an acceptable image.
const CodeInvalidImage = "invalid_image"

type photoJSON struct {
	ID       int64  `json:"id"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	ThumbURL string `json:"thumb_url"`
	FullURL  string `json:"full_url"`
}

func toPhotoJSON(v app.PhotoView) photoJSON {
	return photoJSON{ID: v.ID, Width: v.Width, Height: v.Height, ThumbURL: v.ThumbURL, FullURL: v.FullURL}
}

func photosJSON(vs []app.PhotoView) []photoJSON {
	out := make([]photoJSON, 0, len(vs))
	for _, v := range vs {
		out = append(out, toPhotoJSON(v))
	}
	return out
}

// POST /listings/{id}/photos: multipart/form-data with one file field "photo".
func (h *handlers) uploadPhoto(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	// Room for multipart headers around the largest accepted file.
	r.Body = http.MaxBytesReader(w, r.Body, media.MaxUploadBytes+64<<10)
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, r, http.StatusBadRequest, CodeInvalidRequest, "expected multipart/form-data with a \"photo\" file")
		return
	}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			writeError(w, r, http.StatusBadRequest, CodeInvalidRequest, "missing \"photo\" file")
			return
		}
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, r, http.StatusRequestEntityTooLarge, CodeTooLarge, media.ErrTooLarge.Error())
			return
		}
		if err != nil {
			writeError(w, r, http.StatusBadRequest, CodeInvalidRequest, "malformed multipart body")
			return
		}
		if part.FormName() != "photo" {
			_ = part.Close()
			continue
		}
		p := principal(r.Context())
		v, err := h.photos.Add(r.Context(), p, id, part)
		var invalidImage *app.ErrPhotoInvalid
		switch {
		case errors.As(err, &tooLarge), errors.Is(err, media.ErrTooLarge):
			writeError(w, r, http.StatusRequestEntityTooLarge, CodeTooLarge, media.ErrTooLarge.Error())
		case errors.As(err, &invalidImage):
			writeError(w, r, http.StatusUnprocessableEntity, CodeInvalidImage, invalidImage.Error())
		default:
			h.respond(w, r, http.StatusCreated, toPhotoJSON(v), err)
		}
		return
	}
}

// DELETE /listings/{id}/photos/{pid}
func (h *handlers) deletePhoto(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	pid, ok := pathID(w, r, "pid")
	if !ok {
		return
	}
	if err := h.photos.Delete(r.Context(), principal(r.Context()), id, pid); err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PATCH /listings/{id}/photos: {"photo_ids": [3, 1, 2]}
func (h *handlers) reorderPhotos(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		PhotoIDs []int64 `json:"photo_ids"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	vs, err := h.photos.Reorder(r.Context(), principal(r.Context()), id, body.PhotoIDs)
	h.respond(w, r, http.StatusOK, map[string]any{"photos": photosJSON(vs)}, err)
}

// GET /photos/{pid}/{size}?u=&e=&s= — no bearer token (an <img> cannot send
// one): the signed query names the viewer, and listing visibility is checked
// again for them. Any failure is a plain 404.
func (h *handlers) servePhoto(w http.ResponseWriter, r *http.Request) {
	pid, err := strconv.ParseInt(chi.URLParam(r, "pid"), 10, 64)
	if err != nil || pid <= 0 {
		notFound(w, r)
		return
	}
	ph, err := h.photos.Open(r.Context(), pid, chi.URLParam(r, "size"), r.URL.Query())
	h.writeImage(w, r, ph, err)
}

// GET /avatars/{uid}?u=&e=&s= — like photos: signed for a viewer, identity
// visibility re-checked; any failure is a 404.
func (h *handlers) serveAvatar(w http.ResponseWriter, r *http.Request) {
	uid, err := strconv.ParseInt(chi.URLParam(r, "uid"), 10, 64)
	if err != nil || uid <= 0 || h.avatars == nil {
		notFound(w, r)
		return
	}
	ph, err := h.avatars.Open(r.Context(), uid, r.URL.Query())
	h.writeImage(w, r, ph, err)
}

func (h *handlers) writeImage(w http.ResponseWriter, r *http.Request, ph app.ServedPhoto, err error) {
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	defer ph.Body.Close()
	maxAge := max(0, int(time.Until(ph.Expires).Seconds()))
	w.Header().Set("Cache-Control", "private, max-age="+strconv.Itoa(maxAge))
	w.Header().Set("ETag", ph.ETag)
	if r.Header.Get("If-None-Match") == ph.ETag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Content-Length", strconv.FormatInt(ph.Size, 10))
	if _, err := io.Copy(w, ph.Body); err != nil {
		h.logger.DebugContext(r.Context(), "photo write interrupted", "error", err)
	}
}
