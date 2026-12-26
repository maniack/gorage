package notify

import (
	"strings"
	"testing"
)

func TestEveryTemplateRendersInEveryLanguage(t *testing.T) {
	for name, spec := range Specs {
		for _, lang := range Languages {
			t.Run(name+"/"+lang, func(t *testing.T) {
				r, err := Render(lang, name, spec.Sample())
				if err != nil {
					t.Fatal(err)
				}
				if r.Text == "" || r.ButtonText == "" || !strings.HasPrefix(r.ButtonPath, "/") {
					t.Fatalf("incomplete: %+v", r)
				}
				if strings.Contains(r.Text, "<no value>") {
					t.Fatalf("missing data: %q", r.Text)
				}
			})
		}
	}
}

func TestLanguagesDiffer(t *testing.T) {
	en, _ := Render("en", MemberApproved, Specs[MemberApproved].Sample())
	ru, _ := Render("ru", MemberApproved, Specs[MemberApproved].Sample())
	if en.Text == ru.Text {
		t.Error("ru and en render the same text")
	}
	de, err := Render("de", MemberApproved, Specs[MemberApproved].Sample())
	if err != nil || de.Text != en.Text {
		t.Errorf("unknown language must fall back to English: %v %q", err, de.Text)
	}
}

func TestUserTextIsEscaped(t *testing.T) {
	r, err := Render("en", MemberPending, map[string]any{"Member": `<script>alert(1)</script> & "Bob"`, "Community": "A&B", "CommunityID": 1})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(r.Text, "<script>") || !strings.Contains(r.Text, "&lt;script&gt;") || !strings.Contains(r.Text, "A&amp;B") {
		t.Errorf("not escaped: %s", r.Text)
	}
}

func TestMissingDataFails(t *testing.T) {
	if _, err := Render("en", MemberPending, map[string]any{"CommunityID": 1}); err == nil {
		t.Error("rendering without required data succeeded")
	}
	if _, err := Render("en", "nope", nil); err == nil {
		t.Error("unknown template rendered")
	}
}

func TestContactLinks(t *testing.T) {
	for url, ok := range map[string]bool{
		"https://t.me/boris":          true,
		"tg://user?id=100004":         true,
		"javascript:alert(1)":         false,
		"https://evil.example/t.me/x": false,
	} {
		data := map[string]any{"Counterpart": "B", "Listing": "L", "DealID": 1, "ContactName": "B", "ContactURL": url}
		r, err := Render("en", DealReservedBuyer, data)
		if (err == nil) != ok {
			t.Errorf("%s: err = %v", url, err)
		}
		if ok && !strings.Contains(r.Text, `href="`+url+`"`) {
			t.Errorf("%s: link not rendered: %s", url, r.Text)
		}
	}
}
