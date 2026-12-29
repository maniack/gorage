// Package api is the HTTP layer of the app listener: routing, middleware,
// request validation and the JSON error shape (DESIGN §6).
package api

import (
	"io/fs"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/maniack/gorage/internal/app"
	"github.com/maniack/gorage/internal/events"
	"github.com/maniack/gorage/internal/notify"
	"github.com/maniack/gorage/internal/webui"
)

// Deps are the collaborators of the HTTP layer.
type Deps struct {
	Logger  *slog.Logger
	Metrics *Metrics
	// Web is the built SPA; nil serves JSON 404s for every non-API path.
	Web fs.FS
	// Auth may be nil in tests of routing alone; API routes then are absent.
	Auth          *app.Auth
	Communities   *app.Communities
	Listings      *app.Listings
	Photos        *app.Photos
	Conversations *app.Conversations
	Deals         *app.Deals
	Moderation    *app.Moderation
	Avatars       *app.Avatars
	FX            *app.FX
	Backups       *app.Backups
	Accounts      *app.Accounts
	Marks         *app.TrustMarks
	Guard         *app.Guard      // nil: no rate limits on reads
	Hub           *events.Hub     // nil: no /events
	DevSink       *notify.DevSink // non-nil only with --dev
	// TelegramWebhook receives POST /telegram/webhook (--telegram-mode=webhook).
	TelegramWebhook http.Handler
	// Public is what GET /api/v1/config tells the SPA before sign-in.
	Public PublicConfig
}

// PublicConfig is the SPA's view of the instance settings.
type PublicConfig struct {
	// Federation: communities can have backup servers here.
	Federation  bool   `json:"federation"`
	TelegramBot string `json:"telegram_bot_username,omitempty"` // Login Widget, start links
	Dev         bool   `json:"dev"`
	Version     string `json:"version,omitempty"`
	// For the privacy page: who runs the server, and its retention periods.
	AdminName         string `json:"admin_name,omitempty"`
	AdminContact      string `json:"admin_contact,omitempty"`
	ChatRetentionDays int    `json:"chat_retention_days"`
	BanRetentionDays  int    `json:"ban_retention_days"`
}

type handlers struct {
	logger        *slog.Logger
	auth          *app.Auth
	communities   *app.Communities
	listings      *app.Listings
	photos        *app.Photos
	conversations *app.Conversations
	deals         *app.Deals
	moderation    *app.Moderation
	avatars       *app.Avatars
	fx            *app.FX
	backups       *app.Backups
	accounts      *app.Accounts
	marks         *app.TrustMarks
	guard         *app.Guard
	hub           *events.Hub
	devSink       *notify.DevSink
}

// NewRouter builds the app handler: the API under /api/v1 and the SPA for
// every other path.
func NewRouter(deps Deps) http.Handler {
	r := chi.NewRouter()
	r.Use(securityHeaders, requestID, traceRequests, accessLog(deps.Logger, deps.Metrics), recoverPanic(deps.Logger))
	if deps.Web != nil {
		r.NotFound(webui.Handler(deps.Web, http.HandlerFunc(notFound)).ServeHTTP)
	} else {
		r.NotFound(notFound)
	}
	r.MethodNotAllowed(methodNotAllowed)

	if deps.TelegramWebhook != nil {
		r.Method(http.MethodPost, "/telegram/webhook", deps.TelegramWebhook)
	}
	if deps.Backups != nil && deps.Backups.Enabled() {
		mountFederation(r, deps.Backups, deps.Logger)
	}
	r.Route("/api/v1", func(r chi.Router) {
		r.NotFound(notFound)
		r.MethodNotAllowed(methodNotAllowed)
		public := deps.Public
		r.Get("/config", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, r, http.StatusOK, public) })
		if deps.Auth != nil {
			mountAPI(r, &handlers{logger: deps.Logger, auth: deps.Auth, communities: deps.Communities, listings: deps.Listings, photos: deps.Photos, conversations: deps.Conversations, deals: deps.Deals, moderation: deps.Moderation, avatars: deps.Avatars, fx: deps.FX, backups: deps.Backups, accounts: deps.Accounts, marks: deps.Marks, guard: deps.Guard,
				hub: deps.Hub, devSink: deps.DevSink})
		}
	})
	return r
}

func mountAPI(r chi.Router, h *handlers) {
	r.Post("/auth/telegram/widget", h.signInWidget)
	r.Post("/auth/telegram/webapp", h.signInWebApp)
	// Dev routes do not exist at all without --dev, so they answer like any
	// unknown path.
	if h.auth.DevSignInEnabled() {
		r.Post("/auth/dev", h.signInDev)
		r.Get("/dev/users", h.devUsers)
	}
	if h.devSink != nil {
		r.Get("/dev/notifications", h.devNotifications)
	}
	r.With(h.optionalUser).Get("/invites/{code}", h.previewInvite)
	r.Get("/photos/{pid}/{size}", h.servePhoto)
	r.Get("/avatars/{uid}", h.serveAvatar)
	if h.backups != nil && h.backups.Enabled() {
		h.mountRescue(r)
	}
	r.Group(func(r chi.Router) {
		r.Use(h.requireAccount)
		r.Delete("/auth/session", h.signOut)
		r.Get("/me", h.getMe)
		if h.photos != nil {
			r.With(h.readLimit).Get("/me/export", h.exportMe)
		}
		if h.accounts != nil {
			r.Put("/me/deletion", h.requestDeletion)
			r.Delete("/me/deletion", h.cancelDeletion)
		}
		if h.moderation != nil {
			r.Get("/me/deletion-request", h.myDeletionRequest)
			r.Put("/me/deletion-request", h.askDeletion)
			r.Delete("/me/deletion-request", h.withdrawDeletion)
		}
	})
	r.Group(func(r chi.Router) {
		r.Use(h.requireUser)
		if h.hub != nil {
			r.Get("/events", h.streamEvents)
		}
		r.Patch("/me", h.patchMe)

		r.Get("/fx/rates", h.fxRates)

		r.Get("/communities", h.listCommunities)
		r.Post("/communities", h.createCommunity)
		r.Get("/communities/{id}", h.getCommunity)
		r.Patch("/communities/{id}", h.patchCommunity)
		r.With(h.readLimit).Get("/communities/{id}/members", h.listMembers)
		r.Get("/communities/{id}/journal", h.journal)
		r.Patch("/communities/{id}/members/{uid}", h.patchMember)
		r.Post("/communities/{id}/ownership-offer", h.offerOwnership)
		r.Delete("/communities/{id}/ownership-offer", h.cancelOwnershipOffer)
		r.Post("/communities/{id}/ownership-offer/accept", h.acceptOwnership)
		r.Post("/communities/{id}/invites", h.createInvite)
		r.Get("/communities/{id}/invites", h.listInvites)
		r.Post("/communities/{id}/invites/{uid}/suspend", h.suspendInvited)
		r.Delete("/invites/{code}", h.revokeInvite)
		r.Post("/invites/{code}/accept", h.acceptInvite)

		if h.backups != nil && h.backups.Enabled() {
			r.Get("/communities/{id}/backups", h.listBackups)
			r.Post("/communities/{id}/backups", h.requestBackup)
			r.Post("/backups/{id}/approve", h.approveBackup)
			r.Post("/backups/{id}/code", h.backupCode)
			r.Post("/backups/{id}/confirm", h.confirmBackup)
			r.Delete("/backups/{id}", h.disconnectBackup)
			r.Delete("/backups/{id}/copy", h.deleteCopy)
			r.Get("/communities/{id}/rescuers", h.listRescuers)
			r.Put("/communities/{id}/rescuers/{userID}", h.setRescuer)
			r.Delete("/communities/{id}/rescuers/{userID}", h.setRescuer)
			r.Put("/communities/{id}/rescue-key", h.setRescueKey)
			r.Get("/communities/{id}/moved", h.communityMoved)
			r.Get("/communities/{id}/lead-claim", h.leadClaim)
			r.Post("/communities/{id}/lead-claim", h.decideLeadClaim)
			r.Put("/backups/{id}/consent", h.backupConsent)
			r.Get("/kept", h.keptCommunities)
			r.Get("/kept/{id}/mine", h.keptMine)
			r.Post("/kept/{id}/lead", h.takeLead)
			r.Post("/kept/{id}/recover", h.askRecovery)
			r.Get("/kept/{id}/recoveries", h.listRecoveries)
			r.Post("/kept/{id}/rescue-code", h.rescueCode)
			r.Get("/server/backups", h.serverBackups)
			r.Get("/servers", h.knownServers)
			r.Put("/server/introduce", h.setIntroduce)
			r.Put("/servers/{key}/block", h.blockServer(true))
			r.Delete("/servers/{key}/block", h.blockServer(false))
			r.Post("/server/backups", h.acceptBackup)
		}

		r.With(h.readLimit).Get("/listings", h.listListings)
		r.Post("/listings", h.createListing)
		r.With(h.readLimit).Get("/listings/{id}", h.getListing)
		r.Patch("/listings/{id}", h.patchListing)
		r.Delete("/listings/{id}", h.deleteListing)
		r.Put("/listings/{id}/favorite", h.favorite(true))
		r.Delete("/listings/{id}/favorite", h.favorite(false))
		r.Post("/listings/{id}/photos", h.uploadPhoto)
		r.Patch("/listings/{id}/photos", h.reorderPhotos)
		r.Delete("/listings/{id}/photos/{pid}", h.deletePhoto)
		r.Post("/listings/{id}/conversations", h.startConversation)
		r.Get("/conversations", h.listConversations)
		r.Get("/conversations/{id}", h.getConversation)
		r.Get("/conversations/{id}/messages", h.listMessages)
		r.Post("/conversations/{id}/messages", h.postMessage)
		r.Post("/conversations/{id}/messages/{messageID}/accept", h.acceptOffer)
		r.Post("/listings/{id}/deals", h.reserve)
		r.Put("/listings/{id}/waitlist", h.waitlist(true))
		r.Delete("/listings/{id}/waitlist", h.waitlist(false))
		r.Get("/deals/{id}", h.getDeal)
		r.Post("/deals/{id}/confirm", h.closeDeal(true))
		r.Post("/deals/{id}/handover", h.handOver)
		r.Post("/deals/{id}/cancel", h.closeDeal(false))
		r.Post("/deals/{id}/review", h.review)
		r.With(h.readLimit).Get("/users/{id}", h.getProfile)
		r.Put("/users/{id}/ban", h.ban(true))
		r.With(h.readLimit).Get("/users/{id}/warnings", h.listWarnings)
		r.Post("/users/{id}/warnings", h.warn)
		if h.marks != nil {
			r.Get("/users/{id}/mark", h.explainMark)
		}
		r.Delete("/warnings/{id}", h.withdrawWarning)
		r.Delete("/users/{id}/ban", h.ban(false))
		r.Get("/deletion-requests", h.listDeletionRequests)
		r.Patch("/deletion-requests/{id}", h.answerDeletionRequest)
		r.Post("/reports", h.createReport)
		r.Get("/communities/{id}/reports", h.listReports)
		r.Patch("/reports/{id}", h.resolveReport)
	})
}

func notFound(w http.ResponseWriter, r *http.Request) {
	writeError(w, r, http.StatusNotFound, CodeNotFound, "not found")
}

func methodNotAllowed(w http.ResponseWriter, r *http.Request) {
	writeError(w, r, http.StatusMethodNotAllowed, CodeMethodNotAllowed, "method not allowed")
}
