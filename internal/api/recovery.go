package api

import (
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/maniack/gorage/internal/app"
	"github.com/maniack/gorage/internal/federation"
)

// POST /kept/{id}/recover {"init_data"}: I want my data here.
func (h *handlers) askRecovery(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		InitData string `json:"init_data"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := h.backups.AskRecovery(r.Context(), principal(r.Context()), id, body.InitData); err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type recoveryJSON struct {
	DisplayName string    `json:"display_name"`
	Username    *string   `json:"tg_username"` // the rescuer must be able to ask them
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
}

// GET /kept/{id}/recoveries: owner and rescuers.
func (h *handlers) listRecoveries(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	rows, err := h.backups.Recoveries(r.Context(), principal(r.Context()), id)
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	out := make([]recoveryJSON, 0, len(rows))
	for _, x := range rows {
		out = append(out, recoveryJSON{DisplayName: x.DisplayName, Username: x.TgUsername, Status: x.Status, CreatedAt: x.CreatedAt.UTC()})
	}
	writeJSON(w, r, http.StatusOK, map[string]any{"recoveries": out})
}

// POST /kept/{id}/rescue-code: for `gorage rescue open`.
func (h *handlers) rescueCode(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	code, expires, err := h.backups.NewRescueCode(r.Context(), principal(r.Context()), id)
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	writeJSON(w, r, http.StatusCreated, map[string]any{"code": code, "expires_at": expires.UTC()})
}

// mountRescue adds what the rescuer's program calls, with the token of a
// rescue code instead of a session.
func (h *handlers) mountRescue(r chi.Router) {
	with := func(fn func(w http.ResponseWriter, r *http.Request, rescue *app.Rescue)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			rescue, err := h.backups.OpenRescue(r.Context(), bearerToken(r))
			if err != nil {
				writeAppError(w, r, h.logger, err)
				return
			}
			fn(w, r, rescue)
		}
	}
	r.Get("/rescue", with(func(w http.ResponseWriter, r *http.Request, rescue *app.Rescue) {
		job, err := rescue.Job(r.Context())
		if err != nil {
			writeAppError(w, r, h.logger, err)
			return
		}
		writeJSON(w, r, http.StatusOK, job)
	}))
	r.Get("/rescue/items/{name}", with(func(w http.ResponseWriter, r *http.Request, rescue *app.Rescue) {
		data, err := rescue.Item(r.Context(), chi.URLParam(r, "name"))
		if err != nil {
			writeAppError(w, r, h.logger, err)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Cache-Control", "no-store")
		if _, err := w.Write(data); err != nil { //nolint:gosec // sealed bytes, served as an octet stream
			h.logger.DebugContext(r.Context(), "write item", "error", err)
		}
	}))
	r.Put("/rescue/items/{name}", with(func(w http.ResponseWriter, r *http.Request, rescue *app.Rescue) {
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, federation.MaxCopy))
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				writeError(w, r, http.StatusRequestEntityTooLarge, CodeTooLarge, "the item is too large")
			} else {
				writeError(w, r, http.StatusBadRequest, CodeInvalidRequest, "the item was cut short")
			}
			return
		}
		if err := rescue.Put(r.Context(), chi.URLParam(r, "name"), data); err != nil {
			writeAppError(w, r, h.logger, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	r.Post("/rescue/people/{uid}", with(func(w http.ResponseWriter, r *http.Request, rescue *app.Rescue) {
		var body struct {
			Status string `json:"status"`
		}
		if !decodeJSON(w, r, &body) {
			return
		}
		if err := rescue.Decide(r.Context(), chi.URLParam(r, "uid"), body.Status); err != nil {
			writeAppError(w, r, h.logger, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
}
