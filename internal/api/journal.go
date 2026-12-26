package api

import (
	"encoding/hex"
	"net/http"
	"time"
)

type journalTargetJSON struct {
	Kind     string    `json:"kind"`
	Deals    int64     `json:"deals"`
	Rating   *int      `json:"rating"`
	Since    time.Time `json:"since"`
	Invitees int       `json:"invitees"`
}

type journalEntryJSON struct {
	ID        int64             `json:"id"`
	Action    string            `json:"action"`
	Reason    string            `json:"reason"`
	Target    journalTargetJSON `json:"target"`
	CreatedAt time.Time         `json:"created_at"`
	Hash      string            `json:"hash"`
}

// GET /communities/{id}/journal
func (h *handlers) journal(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	v, err := h.communities.Journal(r.Context(), principal(r.Context()), id)
	if err != nil {
		h.respond(w, r, http.StatusOK, nil, err)
		return
	}
	entries := make([]journalEntryJSON, 0, len(v.Entries))
	for _, e := range v.Entries {
		t := e.Target
		entries = append(entries, journalEntryJSON{ID: e.ID, Action: e.Action, Reason: e.Reason, CreatedAt: e.CreatedAt.UTC(),
			Hash:   hex.EncodeToString(e.Hash),
			Target: journalTargetJSON{Kind: t.Kind, Deals: t.Deals, Rating: rating(t.Positive, t.Negative), Since: t.Since.UTC(), Invitees: t.Invitees}})
	}
	h.respond(w, r, http.StatusOK, map[string]any{"verified": v.Verified, "entries": entries}, nil)
}
