package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/maniack/gorage/internal/app"
)

type keptJSON struct {
	ID          int64       `json:"id"`
	Community   string      `json:"community"`
	Server      serverJSON  `json:"server"` // where it is copied from
	CopiedAt    *time.Time  `json:"copied_at"`
	Role        string      `json:"role"`
	Rescuer     bool        `json:"rescuer"`
	Allowed     bool        `json:"allowed"` // I let this server read my data
	CanLead     bool        `json:"can_lead"`
	LeadParam   string      `json:"lead_param"`   // the startapp value that proves the decision
	CommunityID *int64      `json:"community_id"` // set once this server leads
	MovedTo     *serverJSON `json:"moved_to"`
	// My request for my data: "", requested, done or refused.
	Recovery     string `json:"recovery"`
	RecoverParam string `json:"recover_param"`
}

// GET /kept: communities of mine this server keeps for others.
func (h *handlers) keptCommunities(w http.ResponseWriter, r *http.Request) {
	rows, err := h.backups.Kept(r.Context(), principal(r.Context()))
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	out := make([]keptJSON, 0, len(rows))
	for _, k := range rows {
		j := keptJSON{ID: k.ID, Community: k.CommunityTitle, Server: serverJSON{Name: k.ServerName, URL: k.ServerURL}, CopiedAt: utcPtr(k.CopiedAt),
			Role: k.Role, Rescuer: k.Rescuer, Allowed: k.Allowed, CanLead: k.CanLead, LeadParam: k.LeadParam, CommunityID: k.CommunityID}
		if j.Recovery, j.RecoverParam, err = h.backups.RecoveryStatus(r.Context(), k); err != nil {
			writeAppError(w, r, h.logger, err)
			return
		}
		if k.MovedTo != nil {
			j.MovedTo = &serverJSON{Name: k.MovedTo.Name, URL: k.MovedTo.URL}
		}
		out = append(out, j)
	}
	writeJSON(w, r, http.StatusOK, map[string]any{"kept": out})
}

// POST /kept/{id}/lead {"init_data"}: make this server the main one.
func (h *handlers) takeLead(w http.ResponseWriter, r *http.Request) {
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
	community, err := h.backups.TakeLead(r.Context(), principal(r.Context()), id, body.InitData)
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	writeJSON(w, r, http.StatusOK, map[string]any{"community_id": community})
}

type uncopiedJSON struct {
	Kind  string `json:"kind"` // listing, message, deal or ownership
	ID    int64  `json:"id"`   // of the listing, conversation, deal or, for ownership, the community
	Title string `json:"title"`
	Count int    `json:"count"`
}

// GET /communities/{id}/moved: where it went, and my changes that did not.
func (h *handlers) communityMoved(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	m, err := h.backups.MovedTo(r.Context(), principal(r.Context()), id)
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	if m == nil {
		writeJSON(w, r, http.StatusOK, map[string]any{"server": nil})
		return
	}
	lost := make([]uncopiedJSON, 0, len(m.Uncopied))
	for _, u := range m.Uncopied {
		lost = append(lost, uncopiedJSON(u))
	}
	writeJSON(w, r, http.StatusOK, map[string]any{"server": serverJSON{Name: m.Server.Name, URL: m.Server.URL}, "at": m.At.UTC(), "uncopied": lost})
}

// GET /communities/{id}/lead-claim: another server says it leads; 204 if none
// does, which is the usual case.
func (h *handlers) leadClaim(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	c, err := h.backups.PendingClaim(r.Context(), principal(r.Context()), id)
	if errors.Is(err, app.ErrNoClaim) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	writeJSON(w, r, http.StatusOK, map[string]any{"server": serverJSON{Name: c.Server.Name, URL: c.Server.URL}, "by": c.ByName, "by_owner": c.ByOwner, "at": c.SignedAt.UTC(), "owner_outdated": c.OwnerOutdated})
}

// POST /communities/{id}/lead-claim {"accept"}: the owner's decision.
func (h *handlers) decideLeadClaim(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Accept *bool `json:"accept"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.Accept == nil {
		writeError(w, r, http.StatusUnprocessableEntity, CodeValidation, "accept: required")
		return
	}
	if err := h.backups.DecideClaim(r.Context(), principal(r.Context()), id, *body.Accept); err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
