package catalog

import "testing"

func TestCatalog(t *testing.T) {
	if !IsCategory("furniture") || IsCategory("weapons") || IsCategory("") {
		t.Error("category lookup")
	}
	if !IsCondition("like_new") || IsCondition("broken") {
		t.Error("condition lookup")
	}
	// The DB CHECK constraint on listings.condition must match this list.
	if got := Conditions(); len(got) != 5 {
		t.Errorf("conditions %v", got)
	}
}
