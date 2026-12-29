package api

import (
	"net/http"
	"time"
)

type warningJSON struct {
	ID           int64     `json:"id"`
	Reason       string    `json:"reason"`
	Community    *string   `json:"community"` // null: on the whole server
	CreatedAt    time.Time `json:"created_at"`
	Withdrawable bool      `json:"withdrawable"`
}

// GET /users/{id}/warnings: one's own, or what the caller moderates
func (h *handlers) listWarnings(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	v, err := h.moderation.Warnings(r.Context(), principal(r.Context()), id)
	out, in := make([]warningJSON, 0, len(v.Warnings)), make([]communityRefJSON, 0, len(v.In))
	for _, x := range v.Warnings {
		out = append(out, warningJSON{ID: x.ID, Reason: x.Reason, Community: x.Community, CreatedAt: x.CreatedAt.UTC(), Withdrawable: x.Withdrawable})
	}
	for _, c := range v.In {
		in = append(in, communityRefJSON(c))
	}
	h.respond(w, r, http.StatusOK, map[string]any{"warnings": out, "can_warn_in": in, "can_warn_on_server": v.Server}, err)
}

// POST /users/{id}/warnings: {"community_id"?: 1, "reason": "..."}
func (h *handlers) warn(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		CommunityID *int64 `json:"community_id"`
		Reason      string `json:"reason"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	h.done(w, r, h.moderation.Warn(r.Context(), principal(r.Context()), id, body.CommunityID, body.Reason))
}

// DELETE /warnings/{id}
func (h *handlers) withdrawWarning(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	h.done(w, r, h.moderation.WithdrawWarning(r.Context(), principal(r.Context()), id))
}
