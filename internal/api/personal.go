package api

import (
	"net/http"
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
