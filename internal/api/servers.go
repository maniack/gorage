package api

import (
	"encoding/hex"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
)

type knownServerJSON struct {
	Name       string    `json:"name"`
	URL        string    `json:"url"`
	Former     []string  `json:"former"` // addresses, the latest first
	LastSeenAt time.Time `json:"last_seen_at"`
	// For the admin only.
	Key          string `json:"key,omitempty"`
	Linked       bool   `json:"linked,omitempty"`
	Blocked      bool   `json:"blocked,omitempty"`
	Private      bool   `json:"private,omitempty"` // it did not agree to be shown to others
	IntroducedBy string `json:"introduced_by,omitempty"`
}

// GET /servers: where the servers this one knows are now.
func (h *handlers) knownServers(w http.ResponseWriter, r *http.Request) {
	p := principal(r.Context())
	rows, err := h.backups.KnownServers(r.Context(), p)
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	out := make([]knownServerJSON, 0, len(rows))
	for _, s := range rows {
		j := knownServerJSON{Name: s.Name, URL: s.URL, Former: s.Former, LastSeenAt: s.LastSeenAt.UTC()}
		if j.Former == nil {
			j.Former = []string{}
		}
		if p.IsAdmin {
			j.Key, j.Linked, j.Blocked, j.Private, j.IntroducedBy = hex.EncodeToString(s.Key), s.Linked, s.BlockedAt != nil, !s.Introduce, s.IntroducedBy
		}
		out = append(out, j)
	}
	writeJSON(w, r, http.StatusOK, map[string]any{"servers": out})
}

// PUT /server/introduce {"introduce"}: instance admin.
func (h *handlers) setIntroduce(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Introduce *bool `json:"introduce"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.Introduce == nil {
		writeError(w, r, http.StatusUnprocessableEntity, CodeValidation, "introduce: required")
		return
	}
	if err := h.backups.SetIntroduce(r.Context(), principal(r.Context()), *body.Introduce); err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PUT and DELETE /servers/{key}/block: instance admin.
func (h *handlers) blockServer(on bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key, err := hex.DecodeString(chi.URLParam(r, "key"))
		if err != nil {
			writeError(w, r, http.StatusNotFound, CodeNotFound, "not found")
			return
		}
		if err := h.backups.Block(r.Context(), principal(r.Context()), key, on); err != nil {
			writeAppError(w, r, h.logger, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
