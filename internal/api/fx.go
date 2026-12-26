package api

import (
	"net/http"
	"time"

	"github.com/shopspring/decimal"
)

// fxJSON: one unit of base costs rates[code] units of code. Rates too old to
// show are left out, so a client shows an estimate exactly when it has one.
type fxJSON struct {
	Base  string                     `json:"base"`
	Rates map[string]decimal.Decimal `json:"rates"`
	AsOf  *time.Time                 `json:"as_of"`
}

// GET /fx/rates?base=
func (h *handlers) fxRates(w http.ResponseWriter, r *http.Request) {
	v, err := h.fx.Rates(r.Context(), r.URL.Query().Get("base"))
	h.respond(w, r, http.StatusOK, fxJSON(v), err)
}
