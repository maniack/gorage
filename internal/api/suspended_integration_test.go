//go:build integration

package api

import (
	"strings"
	"testing"
)

func TestSuspendedPeopleAreTold(t *testing.T) {
	m := newMarket(t)
	m.invitedBy(tgClara, tgGleb)
	m.expect(m.setMember(tgAnna, tgClara, `{"status":"suspended","reason":"sold a <broken> lamp"}`, true), 200)
	text := m.lastFor(tgClara, "member_suspended")
	for _, want := range []string{"Maple House", "sold a &lt;broken&gt; lamp"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in %q", want, text)
		}
	}
	// The reason is about Clara, not about the person she brought in.
	if text := m.lastFor(tgGleb, "member_suspended"); !strings.Contains(text, "Maple House") || strings.Contains(text, "lamp") || strings.Contains(text, "Clara") {
		t.Errorf("suspended along: %q", text)
	}

	// Again, after a reinstatement: another notification.
	before := m.count(`outbox WHERE payload->>'template' = 'member_suspended'`)
	m.expect(m.setMember(tgAnna, tgClara, `{"status":"active"}`, false), 200)
	m.clock.Advance(day)
	m.expect(m.setMember(tgAnna, tgClara, `{"status":"suspended"}`, false), 200)
	m.expect(m.setMember(tgAnna, tgClara, `{"status":"suspended"}`, false), 200) // no change, no notification
	if n := m.count(`outbox WHERE payload->>'template' = 'member_suspended'`); n != before+1 {
		t.Errorf("%d new notifications, want 1", n-before)
	}

	m.cid = m.friends
	m.expect(m.setMember(tgFyodor, tgDmitry, `{"status":"suspended"}`, false), 200)
	if how := column[string](m.testAPI, `SELECT payload->'data'->>'How' FROM outbox WHERE payload->>'user_id' = CAST(CAST(? AS bigint) AS text) AND payload->>'template' = 'member_suspended'`, m.uid[tgDmitry]); len(how) != 1 || how[0] != "rejected" {
		t.Errorf("a declined request: %v", how)
	}
}
