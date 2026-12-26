package api

import (
	"net/http"
	"time"
)

type rescuerJSON struct {
	UserID      int64      `json:"user_id"`
	DisplayName string     `json:"display_name"`
	Role        string     `json:"role"`
	KeyAddedAt  *time.Time `json:"key_added_at"` // null: cannot open anything yet
}

// GET /communities/{id}/rescuers
func (h *handlers) listRescuers(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	rows, err := h.backups.Rescuers(r.Context(), principal(r.Context()), id)
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	out := make([]rescuerJSON, 0, len(rows))
	for _, x := range rows {
		x.KeyAddedAt = utcPtr(x.KeyAddedAt)
		out = append(out, rescuerJSON(x))
	}
	code, err := h.backups.ServerCode(r.Context())
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	// server_code goes into the key file, to recognise this server's copies.
	writeJSON(w, r, http.StatusOK, map[string]any{"rescuers": out, "server_code": code})
}

// PUT and DELETE /communities/{id}/rescuers/{userID}
func (h *handlers) setRescuer(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	userID, ok := pathID(w, r, "userID")
	if !ok {
		return
	}
	if err := h.backups.SetRescuer(r.Context(), principal(r.Context()), id, userID, r.Method == http.MethodPut); err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PUT /communities/{id}/rescue-key {"public_key"}: one's own.
func (h *handlers) setRescueKey(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		PublicKey string `json:"public_key"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := h.backups.SetRescueKey(r.Context(), principal(r.Context()), id, body.PublicKey); err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /backups/{id}/copy: the backup's admin, after disconnecting.
func (h *handlers) deleteCopy(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if err := h.backups.DeleteCopy(r.Context(), principal(r.Context()), id); err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
