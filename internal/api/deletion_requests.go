package api

import (
	"net/http"
	"time"

	"github.com/maniack/gorage/internal/app"
)

type deletionRequestJSON struct {
	Message   string     `json:"message"`
	CreatedAt time.Time  `json:"created_at"`
	RefusedAt *time.Time `json:"refused_at"`
	Refusal   string     `json:"refusal"`
}

// GET /me/deletion-request (banned people)
func (h *handlers) myDeletionRequest(w http.ResponseWriter, r *http.Request) {
	q, err := h.moderation.BannedDeletion(r.Context(), principal(r.Context()))
	var out *deletionRequestJSON
	if q != nil {
		out = &deletionRequestJSON{Message: q.Message, CreatedAt: q.CreatedAt.UTC(), RefusedAt: utcPtr(q.RefusedAt), Refusal: q.Refusal}
	}
	h.respond(w, r, http.StatusOK, map[string]any{"request": out}, err)
}

// PUT /me/deletion-request: {"message"?: "..."} (banned people)
func (h *handlers) askDeletion(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Message string `json:"message"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	h.done(w, r, h.moderation.RequestBannedDeletion(r.Context(), principal(r.Context()), body.Message))
}

// DELETE /me/deletion-request
func (h *handlers) withdrawDeletion(w http.ResponseWriter, r *http.Request) {
	h.done(w, r, h.moderation.WithdrawBannedDeletion(r.Context(), principal(r.Context())))
}

type waitingDeletionJSON struct {
	UserID      int64     `json:"user_id"`
	Name        string    `json:"display_name"`
	Message     string    `json:"message"`
	CreatedAt   time.Time `json:"created_at"`
	BannedAt    time.Time `json:"banned_at"`
	BanReason   string    `json:"ban_reason"`
	OpenReports int64     `json:"open_reports"`
}

// GET /deletion-requests (instance admins)
func (h *handlers) listDeletionRequests(w http.ResponseWriter, r *http.Request) {
	rows, err := h.moderation.DeletionRequests(r.Context(), principal(r.Context()))
	out := make([]waitingDeletionJSON, 0, len(rows))
	for _, q := range rows {
		out = append(out, waitingDeletionJSON{UserID: q.UserID, Name: q.Name, Message: q.Message, CreatedAt: q.CreatedAt.UTC(),
			BannedAt: q.BannedAt.UTC(), BanReason: q.BanReason, OpenReports: q.OpenReports})
	}
	h.respond(w, r, http.StatusOK, map[string]any{"requests": out}, err)
}

// PATCH /deletion-requests/{id}: {"approve": true} or {"approve": false, "reason": "..."}; id is the person's
func (h *handlers) answerDeletionRequest(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Approve *bool  `json:"approve"`
		Reason  string `json:"reason"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	p := principal(r.Context())
	switch {
	case body.Approve == nil:
		h.done(w, r, &app.ValidationError{Field: "approve", Message: "required"})
	case *body.Approve:
		h.done(w, r, h.moderation.ApproveDeletion(r.Context(), p, id))
	default:
		h.done(w, r, h.moderation.RefuseDeletion(r.Context(), p, id, body.Reason))
	}
}
