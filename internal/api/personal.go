package api

import (
	"net/http"

	"github.com/maniack/gorage/internal/app"
	"github.com/maniack/gorage/internal/store"
)

// DELETE /listings/{id}
func (h *handlers) deleteListing(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if err := h.photos.DeleteListing(r.Context(), principal(r.Context()), id); err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GET /me/export: a ZIP archive with everything kept about the caller.
func (h *handlers) exportMe(w http.ResponseWriter, r *http.Request) {
	write, err := h.photos.Export(r.Context(), principal(r.Context()))
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="garage-sale.zip"`)
	w.Header().Set("Cache-Control", "no-store")
	if err := write(w); err != nil {
		h.logger.WarnContext(r.Context(), "export interrupted", "error", err)
		panic(http.ErrAbortHandler) // the status is sent: break the connection, so that a cut archive is not taken for a whole one
	}
}

// PUT /me/deletion: {"days": 7 | 14 | 30}
func (h *handlers) requestDeletion(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Days int `json:"days"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	u, err := h.accounts.RequestDeletion(r.Context(), principal(r.Context()), body.Days)
	h.respondMe(w, r, u, err)
}

// DELETE /me/deletion
func (h *handlers) cancelDeletion(w http.ResponseWriter, r *http.Request) {
	u, err := h.accounts.CancelDeletion(r.Context(), principal(r.Context()))
	h.respondMe(w, r, u, err)
}

func (h *handlers) respondMe(w http.ResponseWriter, r *http.Request, u store.User, err error) {
	out := h.meJSON(app.Principal{User: u, IsAdmin: principal(r.Context()).IsAdmin})
	if err == nil && h.accounts != nil {
		out.DeleteLatestAt, err = h.accounts.LatestErasure(r.Context(), u)
	}
	h.respond(w, r, http.StatusOK, out, err)
}
