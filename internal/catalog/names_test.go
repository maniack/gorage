package catalog

import (
	"slices"
	"testing"
)

func TestCategoriesNamed(t *testing.T) {
	for c := range names {
		if !IsCategory(c) {
			t.Errorf("no such category: %s", c)
		}
	}
	for word, want := range map[string][]string{
		"мебель": {"furniture"}, "мебели": {"furniture"}, "МЕБЕЛЬЮ": {"furniture"}, "книга": {"books"}, "Kitchen": {"kitchen"}, "сад": {"garden"},
		"игрушка": {"kids"}, "диван": nil, "одеяло": nil, "книжный": nil, "сада": nil, "ме": nil, "инструкция": nil,
	} {
		if got := CategoriesNamed(word); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", word, got, want)
		}
	}
}
