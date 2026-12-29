package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/maniack/gorage/internal/app"
	"github.com/maniack/gorage/internal/store"
)

// Error codes are part of the API contract (DESIGN §6); clients switch on them.
const (
	CodeNotFound         = "not_found"
	CodeMethodNotAllowed = "method_not_allowed"
	CodeInternal         = "internal"
	CodeUnauthorized     = "unauthorized"
	CodeBanned           = "banned"
	CodeInvalidRequest   = "invalid_request"
	CodeValidation       = "validation_failed"
	CodeTooLarge         = "too_large"
	CodeForbidden        = "forbidden"
	CodeConflict         = "conflict"
	CodeRateLimited      = "rate_limited"
	// CodeInviteUnavailable: the invite was revoked, expired, used up, or its
	// creator can no longer invite.
	CodeInviteUnavailable = "invite_unavailable"
	// CodeServerUnreachable: the other gorage server does not answer.
	CodeServerUnreachable = "server_unreachable"
	// CodeAccountClosing: the account waits to be erased; only that can be cancelled.
	CodeAccountClosing = "account_closing"
	// CodeOwnsCommunity, CodeOpenDeals: why an account cannot be deleted yet.
	CodeOwnsCommunity = "owns_community"
	CodeOpenDeals     = "open_deals"
	// CodeMoved: another server leads the community; here it is read-only.
	CodeMoved = "community_moved"
	// CodeQuotaExhausted: the member has no invites left in the quota window.
	CodeQuotaExhausted = "invite_quota_exhausted"
)

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Reason  string `json:"reason,omitempty"` // of a ban, in the admin's words
}

// writeError writes the uniform error shape. Callers pass a client-safe
// message; 5xx details belong in the log, not here.
func writeError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	writeJSON(w, r, status, errorBody{Error: errorDetail{Code: code, Message: message}})
}

// writeAppError maps use-case errors to responses. Unknown errors are logged
// and answered with a bare 500.
func writeAppError(w http.ResponseWriter, r *http.Request, logger *slog.Logger, err error) {
	var verr *app.ValidationError
	var banned *app.BannedError
	switch {
	case store.IsMoved(err):
		writeError(w, r, http.StatusConflict, CodeMoved, "the community has moved to another server")
	case errors.As(err, &verr):
		writeError(w, r, http.StatusUnprocessableEntity, CodeValidation, verr.Error())
	case errors.Is(err, app.ErrUnauthorized):
		writeError(w, r, http.StatusUnauthorized, CodeUnauthorized, "authentication required")
	case errors.As(err, &banned):
		writeJSON(w, r, http.StatusForbidden, errorBody{Error: errorDetail{Code: CodeBanned, Message: "account is banned", Reason: banned.Reason}})
	case errors.Is(err, app.ErrBanned):
		writeError(w, r, http.StatusForbidden, CodeBanned, "account is banned")
	case errors.Is(err, app.ErrForbidden):
		writeError(w, r, http.StatusForbidden, CodeForbidden, "not allowed")
	case errors.Is(err, app.ErrOwnsCommunity):
		writeError(w, r, http.StatusConflict, CodeOwnsCommunity, "hand your community over first")
	case errors.Is(err, app.ErrOpenDeals):
		writeError(w, r, http.StatusConflict, CodeOpenDeals, "complete or cancel your reservations first")
	case errors.Is(err, app.ErrConflict):
		writeError(w, r, http.StatusConflict, CodeConflict, "already exists")
	case errors.Is(err, app.ErrServerUnreachable):
		writeError(w, r, http.StatusBadGateway, CodeServerUnreachable, "the other server does not answer")
	case errors.Is(err, app.ErrQuotaExhausted):
		writeError(w, r, http.StatusConflict, CodeQuotaExhausted, "no invites left for now")
	case errors.Is(err, app.ErrInviteUnavailable):
		writeError(w, r, http.StatusGone, CodeInviteUnavailable, "this invite can no longer be used")
	case errors.Is(err, app.ErrNotFound), errors.Is(err, app.ErrDisabled):
		writeError(w, r, http.StatusNotFound, CodeNotFound, "not found")
	default:
		logger.ErrorContext(r.Context(), "request failed", "error", err, "request_id", RequestID(r.Context()))
		writeError(w, r, http.StatusInternalServerError, CodeInternal, "internal error")
	}
}

func writeJSON(w http.ResponseWriter, r *http.Request, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store") // personal data, session tokens
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		// The client went away mid-write; nothing else can be sent.
		slog.DebugContext(r.Context(), "write response", "error", err)
	}
}
