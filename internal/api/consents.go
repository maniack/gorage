package api

import (
	"net/http"
	"time"
)

// PUT /backups/{id}/consent {"allow"}: may this backup read my data.
func (h *handlers) backupConsent(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Allow *bool `json:"allow"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.Allow == nil {
		writeError(w, r, http.StatusUnprocessableEntity, CodeValidation, "allow: required")
		return
	}
	if err := h.backups.Consent(r.Context(), principal(r.Context()), id, *body.Allow); err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type mineListingJSON struct {
	Title       string  `json:"title"`
	Status      string  `json:"status"`
	PriceType   string  `json:"price_type"`
	PriceAmount *string `json:"price_amount"`
	Currency    *string `json:"currency"`
}

type mineDealJSON struct {
	Title       string    `json:"title"`
	Role        string    `json:"role"` // mine: seller or buyer
	Status      string    `json:"status"`
	AgreedPrice *string   `json:"agreed_price"`
	Currency    *string   `json:"currency"`
	CreatedAt   time.Time `json:"created_at"`
	// The other side, or null if they did not allow this server.
	Counterpart *counterpartJSON `json:"counterpart"`
}

type counterpartJSON struct {
	DisplayName string  `json:"display_name"`
	TgUsername  *string `json:"tg_username"`
}

// GET /kept/{id}/mine: my data in the copy, while another server leads.
func (h *handlers) keptMine(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	m, err := h.backups.Mine(r.Context(), principal(r.Context()), id)
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	listings, deals := make([]mineListingJSON, 0, len(m.Listings)), make([]mineDealJSON, 0, len(m.Deals))
	for _, l := range m.Listings {
		listings = append(listings, mineListingJSON{Title: l.Title, Status: l.Status, PriceType: l.PriceType, PriceAmount: l.PriceAmount, Currency: l.Currency})
	}
	for _, d := range m.Deals {
		j := mineDealJSON{Title: d.Title, Role: "buyer", Status: d.Status, AgreedPrice: d.AgreedPrice, Currency: d.Currency, CreatedAt: d.CreatedAt.UTC()}
		if d.Seller {
			j.Role = "seller"
		}
		if d.Name != "" {
			j.Counterpart = &counterpartJSON{DisplayName: d.Name, TgUsername: d.Username}
		}
		deals = append(deals, j)
	}
	writeJSON(w, r, http.StatusOK, map[string]any{"listings": listings, "deals": deals})
}
