//go:build integration

package api

import (
	"fmt"
	"strings"
	"testing"
)

func TestHandoverCode(t *testing.T) {
	type view struct {
		Status    string
		Code      *string `json:"handover_code"`
		CodeWorks bool    `json:"code_works"`
		Met       bool
	}
	setup := func(t *testing.T) (*market, int64, func(int64) view, func(int64, string) response) {
		m := newMarket(t)
		l := m.create(tgBoris, map[string]any{"title": "Lamp"})
		m.start(tgClara, l.ID, map[string]any{"body": "hi"})
		var d deal
		m.expect(m.reserve(tgBoris, l.ID, tgClara, nil), 201).decode(t, &d)
		look := func(tg int64) (v view) {
			t.Helper()
			m.expect(m.do("GET", fmt.Sprintf("/deals/%d", d.ID), m.tok[tg], nil), 200).decode(t, &v)
			return v
		}
		enter := func(tg int64, code string) response {
			t.Helper()
			return m.do("POST", fmt.Sprintf("/deals/%d/handover", d.ID), m.tok[tg], map[string]string{"code": code})
		}
		return m, d.ID, look, enter
	}
	other := func(code string) string { return strings.Map(func(r rune) rune { return '0' + (r-'0'+1)%10 }, code) }

	t.Run("completes the deal for both", func(t *testing.T) {
		m, id, look, enter := setup(t)
		buyer, seller := look(tgClara), look(tgBoris)
		if buyer.Code == nil || len(*buyer.Code) != 6 || !buyer.CodeWorks {
			t.Fatalf("the buyer has no code: %+v", buyer)
		}
		if seller.Code != nil || !seller.CodeWorks {
			t.Errorf("the seller sees %+v", seller)
		}
		m.expect(m.do("POST", fmt.Sprintf("/deals/%d/handover", id), "", `{"code":"1"}`), 401)
		m.expect(enter(tgClara, *buyer.Code), 403) // one's own code proves nothing
		m.expect(enter(tgAnna, *buyer.Code), 404)
		if code := m.expect(enter(tgBoris, other(*buyer.Code)), 422).errorCode(t); code != CodeWrongCode {
			t.Errorf("wrong code: %q", code)
		}
		var done view
		m.expect(enter(tgBoris, *buyer.Code), 200).decode(t, &done)
		if done.Status != "completed" || !done.Met || done.CodeWorks {
			t.Errorf("after the code: %+v", done)
		}
		if v := look(tgClara); v.Code != nil {
			t.Error("a used code is still shown")
		}
		m.expect(enter(tgBoris, *buyer.Code), 409)
		for _, tg := range []int64{tgBoris, tgClara} {
			var p struct {
				Trust struct {
					Deals int
					Met   int `json:"met_deals"`
				}
			}
			m.expect(m.do("GET", fmt.Sprintf("/users/%d", m.uid[tg]), m.tok[tgAnna], nil), 200).decode(t, &p)
			if p.Trust.Deals != 1 || p.Trust.Met != 1 {
				t.Errorf("trust %+v", p.Trust)
			}
			m.lastFor(tg, "review_request")
		}
	})

	t.Run("cannot be guessed", func(t *testing.T) {
		m, id, look, enter := setup(t)
		code := *look(tgClara).Code
		for range 5 {
			m.expect(enter(tgBoris, other(code)), 422)
		}
		m.expect(enter(tgBoris, code), 422) // off, even the right one
		if v := look(tgClara); v.CodeWorks || v.Code != nil || v.Status != "reserved" {
			t.Errorf("after five mistakes: %+v", v)
		}
		m.complete(id, tgBoris, tgClara) // the buttons still work
		if v := look(tgClara); v.Status != "completed" || v.Met {
			t.Errorf("by the buttons: %+v", v)
		}
	})
}
