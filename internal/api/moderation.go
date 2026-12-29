package api

import (
	"net/http"
	"time"

	"github.com/maniack/gorage/internal/app"
	"github.com/maniack/gorage/internal/store"
)

type photoMatchJSON struct {
	ListingID  int64   `json:"listing_id"`
	Title      string  `json:"title"`
	SellerID   int64   `json:"seller_id"`
	SellerName *string `json:"seller_name"` // null unless the moderator may see the seller
	Distance   int     `json:"distance"`    // differing bits of 64
}

type reportJSON struct {
	ID         int64      `json:"id"`
	TargetType string     `json:"target_type"`
	TargetID   int64      `json:"target_id"`
	Reason     string     `json:"reason"`
	Status     string     `json:"status"`
	CreatedAt  time.Time  `json:"created_at"`
	ResolvedAt *time.Time `json:"resolved_at"`
	Reporter   personJSON `json:"reporter"`
	Resolver   *string    `json:"resolver_name"`
	Listing    *struct {
		Title    string `json:"title"`
		Status   string `json:"status"`
		SellerID int64  `json:"seller_id"`
		Seller   string `json:"seller_name"`
	} `json:"listing"`
	User *struct {
		Name string `json:"name"`
	} `json:"user"`
	// The reported user's (or seller's) standing in the community.
	MemberStatus *string          `json:"member_status"`
	MemberRole   *string          `json:"member_role"`
	PhotoMatches []photoMatchJSON `json:"photo_matches"`
}

func toReportJSON(v app.ReportView) reportJSON {
	r := v.ReportRow
	out := reportJSON{ID: r.ID, TargetType: r.TargetType, TargetID: r.TargetID, Reason: r.Reason, Status: r.Status,
		CreatedAt: r.CreatedAt.UTC(), Reporter: personJSON{ID: r.ReporterID, DisplayName: &r.ReporterName},
		Resolver: r.ResolverName, MemberStatus: r.MemberStatus, MemberRole: r.MemberRole, PhotoMatches: []photoMatchJSON{}}
	if r.ResolvedAt != nil {
		t := r.ResolvedAt.UTC()
		out.ResolvedAt = &t
	}
	if r.TargetType == store.TargetListing && r.ListingTitle != nil {
		out.Listing = &struct {
			Title    string `json:"title"`
			Status   string `json:"status"`
			SellerID int64  `json:"seller_id"`
			Seller   string `json:"seller_name"`
		}{Title: *r.ListingTitle, Status: deref(r.ListingStatus), SellerID: deref(r.SellerID), Seller: deref(r.SellerName)}
	}
	if r.TargetType == store.TargetUser && r.UserName != nil {
		out.User = &struct {
			Name string `json:"name"`
		}{Name: *r.UserName}
	}
	for _, m := range v.PhotoMatches {
		pm := photoMatchJSON{ListingID: m.ListingID, Title: m.Title, SellerID: m.SellerID, Distance: m.Distance}
		if m.SellerVisible {
			name := m.SellerName
			pm.SellerName = &name
		}
		out.PhotoMatches = append(out.PhotoMatches, pm)
	}
	return out
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

// POST /reports: {"target_type": "listing"|"user", "target_id": 1, "community_id"?: 2, "reason": "…"}
func (h *handlers) createReport(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TargetType  string `json:"target_type"`
		TargetID    int64  `json:"target_id"`
		CommunityID *int64 `json:"community_id"`
		Reason      string `json:"reason"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	rep, err := h.moderation.Report(r.Context(), principal(r.Context()), app.NewReport(body))
	h.respond(w, r, http.StatusCreated, map[string]any{"id": rep.ID, "community_id": rep.CommunityID}, err)
}

// GET /communities/{id}/reports?status=open|closed (moderators)
func (h *handlers) listReports(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	status := r.URL.Query().Get("status")
	if status != "" && status != "open" && status != "closed" {
		writeError(w, r, http.StatusBadRequest, CodeInvalidRequest, "status must be open or closed")
		return
	}
	views, err := h.moderation.Queue(r.Context(), principal(r.Context()), id, status != "closed")
	out := make([]reportJSON, 0, len(views))
	for _, v := range views {
		out = append(out, toReportJSON(v))
	}
	h.respond(w, r, http.StatusOK, map[string]any{"reports": out}, err)
}

// PATCH /reports/{id}: {"action": "hide_listing"|"warn_user"|"suspend_user"|"dismiss", "cascade"?: true}
func (h *handlers) resolveReport(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Action  string `json:"action"`
		Cascade bool   `json:"cascade"`
		Reason  string `json:"reason"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := h.moderation.Resolve(r.Context(), principal(r.Context()), id, body.Action, body.Cascade, body.Reason); err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PUT and DELETE /users/{id}/ban (instance admins); PUT takes {"reason": "..."}
func (h *handlers) ban(on bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		var body struct {
			Reason string `json:"reason"`
		}
		if on && !decodeJSON(w, r, &body) {
			return
		}
		if err := h.moderation.Ban(r.Context(), principal(r.Context()), id, on, body.Reason); err != nil {
			writeAppError(w, r, h.logger, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
