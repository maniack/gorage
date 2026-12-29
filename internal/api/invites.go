package api

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/maniack/gorage/internal/app"
	"github.com/maniack/gorage/internal/store"
)

type inviteJSON struct {
	Code        string     `json:"code"`
	UID         string     `json:"uid"`
	CommunityID int64      `json:"community_id"`
	CreatedBy   int64      `json:"created_by"`
	CreatorName string     `json:"creator_name"`
	CreatedAt   time.Time  `json:"created_at"`
	ExpiresAt   time.Time  `json:"expires_at"`
	MaxUses     int        `json:"max_uses"`
	Uses        int        `json:"uses"`
	RevokedAt   *time.Time `json:"revoked_at"`
	State       string     `json:"state"`
}

func toInviteJSON(inv store.InviteRow, now time.Time) inviteJSON {
	var revoked *time.Time
	if inv.RevokedAt != nil {
		t := inv.RevokedAt.UTC()
		revoked = &t
	}
	return inviteJSON{
		Code: inv.Code, UID: inv.UID, CommunityID: inv.CommunityID, CreatedBy: inv.CreatedBy, CreatorName: inv.CreatorName,
		CreatedAt: inv.CreatedAt.UTC(), ExpiresAt: inv.ExpiresAt.UTC(), MaxUses: inv.MaxUses, Uses: inv.Uses,
		RevokedAt: revoked, State: app.InviteState(inv.Invite, now),
	}
}

// POST /communities/{id}/invites: {"expires_in_hours"?: 168, "max_uses"?: 10}
func (h *handlers) createInvite(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		ExpiresInHours int `json:"expires_in_hours"`
		MaxUses        int `json:"max_uses"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	inv, err := h.communities.CreateInvite(r.Context(), principal(r.Context()), id, app.NewInvite{
		TTL: time.Duration(body.ExpiresInHours) * time.Hour, MaxUses: body.MaxUses,
	})
	h.respond(w, r, http.StatusCreated, toInviteJSON(inv, time.Now()), err)
}

// GET /communities/{id}/invites
func (h *handlers) listInvites(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	rows, err := h.communities.Invites(r.Context(), principal(r.Context()), id)
	now := time.Now()
	out := make([]inviteJSON, 0, len(rows))
	for _, inv := range rows {
		out = append(out, toInviteJSON(inv, now))
	}
	h.respond(w, r, http.StatusOK, map[string]any{"invites": out}, err)
}

// POST /communities/{id}/invites/{uid}/suspend: {"reason"?: "..."}
func (h *handlers) suspendInvited(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	ids, err := h.communities.SuspendInvited(r.Context(), principal(r.Context()), id, chi.URLParam(r, "uid"), body.Reason)
	if ids == nil {
		ids = []int64{}
	}
	h.respond(w, r, http.StatusOK, map[string]any{"suspended": ids}, err)
}

// DELETE /invites/{code}
func (h *handlers) revokeInvite(w http.ResponseWriter, r *http.Request) {
	if err := h.communities.RevokeInvite(r.Context(), principal(r.Context()), chi.URLParam(r, "code")); err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GET /invites/{code}: public preview; the caller's membership if signed in.
func (h *handlers) previewInvite(w http.ResponseWriter, r *http.Request) {
	pv, err := h.communities.PreviewInvite(r.Context(), optionalPrincipal(r.Context()), chi.URLParam(r, "code"))
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	var m *membershipJSON
	if pv.Membership != nil {
		m = &membershipJSON{Role: pv.Membership.Role, Status: pv.Membership.Status, JoinedAt: pv.Membership.JoinedAt.UTC()}
	}
	h.respond(w, r, http.StatusOK, map[string]any{
		"code": pv.Invite.Code,
		"community": map[string]any{
			"id": pv.Community.ID, "title": pv.Community.Title, "description": pv.Community.Description,
			"member_count": pv.MemberCount, "requires_approval": pv.Community.InvitePolicy == "approval",
		},
		"inviter_name": pv.InviterName,
		"expires_at":   pv.Invite.ExpiresAt.UTC(),
		"membership":   m,
		"backups":      append([]string{}, pv.Backups...), // people should know before they join
	}, nil)
}

// POST /invites/{code}/accept
func (h *handlers) acceptInvite(w http.ResponseWriter, r *http.Request) {
	m, err := h.communities.AcceptInvite(r.Context(), principal(r.Context()), chi.URLParam(r, "code"))
	h.respond(w, r, http.StatusOK, map[string]any{
		"community_id": m.CommunityID,
		"membership":   membershipJSON{Role: m.Role, Status: m.Status, JoinedAt: m.JoinedAt.UTC()},
	}, err)
}
