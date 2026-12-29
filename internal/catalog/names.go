package catalog

import (
	"slices"
	"strings"
)

// names are words people search a category by; its label in the UI is in the
// web app's locales.
var names = map[string][]string{
	"furniture":   {"мебель", "furniture"},
	"electronics": {"электроника", "electronics"},
	"appliances":  {"техника", "appliances"},
	"kitchen":     {"кухня", "посуда", "kitchen"},
	"clothing":    {"одежда", "обувь", "clothing", "clothes", "shoes"},
	"kids":        {"детское", "игрушки", "kids", "toys"},
	"books":       {"книги", "books"},
	"sports":      {"спорт", "sports"},
	"hobby":       {"хобби", "hobby"},
	"garden":      {"сад", "огород", "garden"},
	"tools":       {"инструменты", "tools"},
	"auto":        {"авто", "автомобиль", "машина", "cars"},
	"pets":        {"животные", "питомцы", "pets"},
}

// CategoriesNamed lists the categories a word names, in about any form:
// all but the last two letters must agree, and at least four (or all, in a
// shorter name).
func CategoriesNamed(word string) []string {
	w := []rune(strings.ToLower(word))
	var out []string
	for _, c := range doc.Categories {
		if slices.ContainsFunc(names[c], func(name string) bool {
			n := []rune(name)
			same := 0
			for same < min(len(n), len(w)) && n[same] == w[same] {
				same++
			}
			shorter := min(len(n), len(w))
			return same == len(n) && same == len(w) || same >= max(4, shorter-2)
		}) {
			out = append(out, c)
		}
	}
	return out
}
