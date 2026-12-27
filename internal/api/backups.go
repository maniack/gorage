package api

import (
	"crypto/ed25519"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/maniack/gorage/internal/app"
	"github.com/maniack/gorage/internal/federation"
	"github.com/maniack/gorage/internal/store"
)

type serverJSON struct {
	Name string  `json:"name"`
	URL  string  `json:"url"`
	Bot  *string `json:"bot,omitempty"` // its username
}

type backupJSON struct {
	ID        int64       `json:"id"`
	Community string      `json:"community"` // title
	Status    string      `json:"status"`
	Server    *serverJSON `json:"server"`
	// When the server last answered.
	LastSeenAt  *time.Time `json:"last_seen_at"`
	CreatedAt   time.Time  `json:"created_at"`
	ConnectedAt *time.Time `json:"connected_at"`
	// The last complete copy, and why there is no newer one.
	CopiedAt    *time.Time `json:"copied_at"`
	CopyProblem *string    `json:"copy_problem"`
	Size        int64      `json:"size"` // backup side: bytes stored
	// Whether I let it read my data; null without an answer.
	Consent *bool `json:"consent,omitempty"`
}

func toBackupJSON(r store.BackupLinkRow) backupJSON {
	out := backupJSON{ID: r.ID, Community: r.CommunityTitle, Status: r.Status, LastSeenAt: utcPtr(r.LastSeenAt), CreatedAt: r.CreatedAt.UTC(), ConnectedAt: utcPtr(r.ConnectedAt),
		CopiedAt: utcPtr(r.CopiedAt), CopyProblem: r.CopyProblem, Size: r.Size}
	if r.ServerKey != nil {
		out.Server = &serverJSON{Name: r.ServerName, URL: r.ServerURL, Bot: r.ServerBot}
	}
	return out
}

func toBackupsJSON(rows []store.BackupLinkRow) []backupJSON {
	out := make([]backupJSON, 0, len(rows))
	for _, r := range rows {
		out = append(out, toBackupJSON(r))
	}
	return out
}

// GET /communities/{id}/backups
func (h *handlers) listBackups(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	rows, err := h.backups.List(r.Context(), principal(r.Context()), id)
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	mine, err := h.backups.Consents(r.Context(), principal(r.Context()), id)
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	out := toBackupsJSON(rows)
	for i := range out {
		if v, ok := mine[out[i].ID]; ok {
			out[i].Consent = &v
		}
	}
	writeJSON(w, r, http.StatusOK, map[string]any{"backups": out})
}

// POST /communities/{id}/backups: the owner asks for a backup server.
func (h *handlers) requestBackup(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	row, err := h.backups.Request(r.Context(), principal(r.Context()), id)
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	writeJSON(w, r, http.StatusCreated, toBackupJSON(row))
}

// POST /backups/{id}/approve: the instance admin allows it.
func (h *handlers) approveBackup(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	row, err := h.backups.Approve(r.Context(), principal(r.Context()), id)
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	writeJSON(w, r, http.StatusOK, toBackupJSON(row))
}

// POST /backups/{id}/code: a one-time code for the other server's admin.
func (h *handlers) backupCode(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	code, expires, err := h.backups.Code(r.Context(), principal(r.Context()), id)
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	writeJSON(w, r, http.StatusCreated, map[string]any{"code": code, "expires_at": expires})
}

// POST /backups/{id}/confirm {"reply_code"}
func (h *handlers) confirmBackup(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		ReplyCode string `json:"reply_code"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	row, err := h.backups.Confirm(r.Context(), principal(r.Context()), id, body.ReplyCode)
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	writeJSON(w, r, http.StatusOK, toBackupJSON(row))
}

// DELETE /backups/{id}: either side.
func (h *handlers) disconnectBackup(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if err := h.backups.Disconnect(r.Context(), principal(r.Context()), id); err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GET /server/backups: instance admin.
func (h *handlers) serverBackups(w http.ResponseWriter, r *http.Request) {
	v, err := h.backups.ForServer(r.Context(), principal(r.Context()))
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	writeJSON(w, r, http.StatusOK, map[string]any{"reply_code": v.ReplyCode, "kept": toBackupsJSON(v.Kept), "requested": toBackupsJSON(v.Requested), "introduce": v.Introduce})
}

// POST /server/backups {"code", "accept"}: without accept it only shows what
// the code is about.
func (h *handlers) acceptBackup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code   string `json:"code"`
		Accept bool   `json:"accept"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	o, err := h.backups.Accept(r.Context(), principal(r.Context()), body.Code, body.Accept)
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	writeJSON(w, r, http.StatusOK, map[string]any{"community": o.CommunityTitle, "members": o.Members,
		"server": serverJSON{Name: o.Server.Name, URL: o.Server.URL}, "reply_code": o.ReplyCode})
}

// mountFederation adds the endpoints other servers call. They are signed with
// server keys; people's sessions mean nothing here.
func mountFederation(r chi.Router, backups *app.Backups, logger *slog.Logger) {
	handle := func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		key, _, err := backups.Self(ctx)
		if err != nil {
			writeAppError(w, r, logger, err)
			return
		}
		from, body, err := federation.Authenticate(w, r, key.Public().(ed25519.PublicKey), time.Now(),
			func(from ed25519.PublicKey) int64 { return backups.BodyLimit(ctx, from, r.URL.Path) })
		if err != nil {
			writeError(w, r, http.StatusUnauthorized, CodeUnauthorized, "not signed for this server")
			return
		}
		status := http.StatusOK
		out, err := backups.Receive(ctx, from, r.URL.Path, body)
		var refusal *app.ErrRefuse
		switch {
		case errors.As(err, &refusal):
			status, out = refusal.Status, struct{}{}
		case err != nil:
			logger.ErrorContext(ctx, "request from another server failed", "error", err, "request_id", RequestID(ctx))
			status, out = http.StatusInternalServerError, struct{}{}
		}
		if err := federation.Respond(w, r, key, status, out); err != nil {
			logger.DebugContext(ctx, "answer another server", "error", err)
		}
	}
	for _, path := range []string{app.PathCard, app.PathPair, app.PathHello, app.PathCopy} {
		r.Post(path, handle)
	}
}
