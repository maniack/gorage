package api

import (
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/maniack/gorage/internal/app"
	"github.com/maniack/gorage/internal/store"
)

type communityJSON struct {
	ID           int64           `json:"id"`
	Slug         string          `json:"slug"`
	Title        string          `json:"title"`
	Description  string          `json:"description"`
	InvitePolicy string          `json:"invite_policy"`
	InviteQuota  bool            `json:"invite_quota"`
	MemberCount  int             `json:"member_count"`
	CreatedAt    time.Time       `json:"created_at"`
	Membership   *membershipJSON `json:"membership"`
	// The caller's invite quota; only on a single community, null when no
	// quota applies to the caller.
	Invites *allowanceJSON `json:"invites,omitempty"`
	Moved   bool           `json:"moved"` // another server leads it; read-only here
	// Only on a single community, for the owner and whom the role is offered to.
	OwnershipOffer *ownershipOfferJSON `json:"ownership_offer,omitempty"`
}

type allowanceJSON struct {
	Allowance int        `json:"allowance"`
	Used      int        `json:"used"`
	Left      int        `json:"left"`
	NextAt    *time.Time `json:"next_at"`
}

type membershipJSON struct {
	Role     string    `json:"role"`
	Status   string    `json:"status"`
	JoinedAt time.Time `json:"joined_at"`
}

func toCommunityJSON(c store.Community, members int, m *store.Membership) communityJSON {
	out := communityJSON{
		ID: c.ID, Slug: c.Slug, Title: c.Title, Description: c.Description,
		InvitePolicy: c.InvitePolicy, InviteQuota: c.InviteQuota, MemberCount: members, CreatedAt: c.CreatedAt.UTC(), Moved: c.MovedTo != nil,
	}
	if m != nil {
		out.Membership = &membershipJSON{Role: m.Role, Status: m.Status, JoinedAt: m.JoinedAt.UTC()}
	}
	return out
}

// memberJSON has no Telegram id or username: contacts are disclosed only
// through deals (DESIGN §4).
type memberJSON struct {
	UserID      int64     `json:"user_id"`
	DisplayName string    `json:"display_name"`
	AvatarURL   *string   `json:"avatar_url"`
	Role        string    `json:"role"`
	Status      string    `json:"status"`
	InvitedBy   *int64    `json:"invited_by"`
	InviteUID   *string   `json:"invite_uid"` // never the code
	JoinedAt    time.Time `json:"joined_at"`
}

// pathID parses a positive int64 path parameter; anything else is a 404.
func pathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, name), 10, 64)
	if err != nil || id <= 0 {
		notFound(w, r)
		return 0, false
	}
	return id, true
}

func (h *handlers) respond(w http.ResponseWriter, r *http.Request, status int, body any, err error) {
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, r, status, body)
}

// GET /communities
func (h *handlers) listCommunities(w http.ResponseWriter, r *http.Request) {
	list, err := h.communities.Mine(r.Context(), principal(r.Context()))
	out := make([]communityJSON, 0, len(list))
	for _, c := range list {
		m := store.Membership{Role: c.Role, Status: c.Status, JoinedAt: c.JoinedAt}
		out = append(out, toCommunityJSON(c.Community, c.MemberCount, &m))
	}
	h.respond(w, r, http.StatusOK, map[string]any{"communities": out}, err)
}

func viewJSON(v app.CommunityView) communityJSON {
	out := toCommunityJSON(v.Community, v.MemberCount, v.Membership)
	if q := v.Invites; q.Limited {
		out.Invites = &allowanceJSON{Allowance: q.Allowance, Used: q.Used, Left: q.Left, NextAt: q.NextAt}
	}
	if o := v.Offer; o != nil {
		out.OwnershipOffer = &ownershipOfferJSON{UserID: o.UserID, DisplayName: o.DisplayName, ExpiresAt: o.ExpiresAt.UTC()}
	}
	return out
}

// POST /communities (instance admin)
func (h *handlers) createCommunity(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Slug         string `json:"slug"`
		Title        string `json:"title"`
		Description  string `json:"description"`
		InvitePolicy string `json:"invite_policy"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	v, err := h.communities.Create(r.Context(), principal(r.Context()), app.NewCommunity(body))
	h.respond(w, r, http.StatusCreated, viewJSON(v), err)
}

// GET /communities/{id}
func (h *handlers) getCommunity(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	v, err := h.communities.Get(r.Context(), principal(r.Context()), id)
	h.respond(w, r, http.StatusOK, viewJSON(v), err)
}

// PATCH /communities/{id} (owner)
func (h *handlers) patchCommunity(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Title        *string `json:"title"`
		Description  *string `json:"description"`
		InvitePolicy *string `json:"invite_policy"`
		InviteQuota  *bool   `json:"invite_quota"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	v, err := h.communities.Update(r.Context(), principal(r.Context()), id, app.CommunityPatch(body))
	h.respond(w, r, http.StatusOK, viewJSON(v), err)
}

// GET /communities/{id}/members
func (h *handlers) listMembers(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	p := principal(r.Context())
	rows, err := h.communities.Members(r.Context(), p, id)
	out := make([]memberJSON, 0, len(rows))
	for _, m := range rows {
		var avatar *string
		if h.avatars != nil {
			avatar = h.avatars.URL(m.UserID, m.AvatarKey, m.AvatarConsent, p.User.ID)
		}
		out = append(out, memberJSON{
			UserID: m.UserID, DisplayName: m.DisplayName, AvatarURL: avatar,
			Role: m.Role, Status: m.Status, InvitedBy: m.InvitedBy, InviteUID: m.InviteUID, JoinedAt: m.JoinedAt.UTC(),
		})
	}
	h.respond(w, r, http.StatusOK, map[string]any{"members": out}, err)
}

// PATCH /communities/{id}/members/{uid}?cascade=true
func (h *handlers) patchMember(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	uid, ok := pathID(w, r, "uid")
	if !ok {
		return
	}
	var body struct {
		Role   *string `json:"role"`
		Status *string `json:"status"`
		Reason string  `json:"reason"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	cascade := r.URL.Query().Get("cascade")
	if cascade != "" && cascade != "true" && cascade != "false" {
		writeError(w, r, http.StatusBadRequest, CodeInvalidRequest, "cascade must be true or false")
		return
	}
	ch, err := h.communities.UpdateMember(r.Context(), principal(r.Context()), id, uid, app.MemberPatch{
		Role: body.Role, Status: body.Status, Cascade: cascade == "true", Reason: body.Reason,
	})
	cascaded := ch.Cascaded
	if cascaded == nil {
		cascaded = []int64{}
	}
	h.respond(w, r, http.StatusOK, map[string]any{
		"member":   membershipJSON{Role: ch.Member.Role, Status: ch.Member.Status, JoinedAt: ch.Member.JoinedAt.UTC()},
		"cascaded": cascaded,
	}, err)
}
