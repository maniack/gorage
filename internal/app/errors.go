// Package app holds the use cases. Handlers in internal/api call it; it owns
// transactions and authorization decisions and talks to internal/store.
package app

import "errors"

// Errors the API layer maps to HTTP statuses.
var (
	ErrUnauthorized = errors.New("unauthorized")
	ErrBanned       = errors.New("banned")
	ErrNotFound     = errors.New("not found")
	// ErrDisabled means the feature is not configured on this instance.
	ErrDisabled = errors.New("disabled")
	// ErrForbidden: the caller can see the object but may not do this.
	// Objects the caller cannot see are ErrNotFound instead.
	ErrForbidden = errors.New("forbidden")
	// ErrOwnsCommunity: an owner first hands the community over.
	ErrOwnsCommunity = errors.New("owns a community")
	// ErrOpenDeals: reservations must be completed or cancelled first.
	ErrOpenDeals = errors.New("open deals")
	// ErrConflict: the request clashes with existing state (e.g. a taken slug).
	ErrConflict = errors.New("conflict")
	// ErrInviteUnavailable: the invite exists but is revoked, expired, used
	// up, or its creator may no longer invite.
	ErrInviteUnavailable = errors.New("invite unavailable")
	// ErrServerUnreachable: another gorage server gave no valid answer.
	ErrServerUnreachable = errors.New("server unreachable")
	// ErrQuotaExhausted: the member has no invites left this window.
	ErrQuotaExhausted = errors.New("invite quota exhausted")
)

// BannedError is ErrBanned with the reason, for the person themselves.
type BannedError struct{ Reason string }

func (e *BannedError) Error() string { return ErrBanned.Error() }
func (e *BannedError) Unwrap() error { return ErrBanned }

// ValidationError reports an invalid input field.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return e.Field + ": " + e.Message }

func invalid(field, msg string) error { return &ValidationError{Field: field, Message: msg} }
