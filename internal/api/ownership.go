package api

import (
	"net/http"
	"time"
)

type ownershipOfferJSON struct {
	UserID      int64     `json:"user_id"`
	DisplayName string    `json:"display_name"`
	ExpiresAt   time.Time `json:"expires_at"`
}

// POST /communities/{id}/ownership-offer {"user_id"} (owner)
func (h *handlers) offerOwnership(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		UserID int64 `json:"user_id"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	h.done(w, r, h.communities.OfferOwnership(r.Context(), principal(r.Context()), id, body.UserID))
}

// DELETE /communities/{id}/ownership-offer: the owner withdraws, the other declines.
func (h *handlers) cancelOwnershipOffer(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	h.done(w, r, h.communities.CancelOwnershipOffer(r.Context(), principal(r.Context()), id))
}

// POST /communities/{id}/ownership-offer/accept
func (h *handlers) acceptOwnership(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	h.done(w, r, h.communities.AcceptOwnership(r.Context(), principal(r.Context()), id))
}

func (h *handlers) done(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
