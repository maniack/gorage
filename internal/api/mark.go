package api

import (
	"math"
	"net/http"

	"github.com/maniack/gorage/internal/store"
)

type markJSON struct {
	Marked    bool               `json:"marked"`
	OptedOut  bool               `json:"opted_out"`
	Total     float64            `json:"total"`
	Threshold float64            `json:"threshold"`
	Points    map[string]float64 `json:"points"` // by reason; those without points are left out
}

// GET /users/{id}/mark: instance admins, about others
func (h *handlers) explainMark(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	s, threshold, err := h.marks.Explain(r.Context(), principal(r.Context()), id)
	h.respond(w, r, http.StatusOK, toMarkJSON(s, threshold), err)
}

func toMarkJSON(s store.TrustScore, threshold float64) markJSON {
	out := markJSON{Marked: s.Marked, OptedOut: s.OptedOut, Total: tenth(s.Total), Threshold: threshold, Points: map[string]float64{}}
	for reason, v := range map[string]float64{"deals": s.Deals, "met": s.Met, "good_reviews": s.GoodReviews, "time": s.Time, "invitees": s.Invitees,
		"bad_reviews": s.BadReviews, "cancelled": s.Cancelled, "hidden": s.Hidden, "warnings": s.Warnings, "bad_invitees": s.BadInvitees} {
		if v = tenth(v); v != 0 {
			out.Points[reason] = v
		}
	}
	return out
}

func tenth(v float64) float64 { return math.Round(v*10) / 10 }
