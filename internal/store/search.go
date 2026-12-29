package store

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/maniack/gorage/internal/catalog"
)

// maxSearchWords bounds the condition; nobody types more.
const maxSearchWords = 8

// searchWhere is the condition for a search query typed by a person, "" if it
// has no words. Every word must be found: in some form, as the beginning or a
// part of a word, or as the name of the listing's category. Quotes and a
// leading minus work as in web search engines.
func searchWhere(q string, args map[string]any) string {
	if strings.Contains(q, `"`) || strings.HasPrefix(q, "-") || strings.Contains(q, " -") {
		args["q"] = q
		return `l.search @@ (websearch_to_tsquery('simple', search_norm(@q)) || websearch_to_tsquery('russian', search_norm(@q)) || websearch_to_tsquery('english', search_norm(@q)))`
	}
	words := strings.FieldsFunc(q, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	var all []string
	for i, w := range words[:min(len(words), maxSearchWords)] {
		name := fmt.Sprintf("q%d", i)
		args[name] = w // letters and digits only: safe in LIKE and in a tsquery
		alts := []string{
			// "для", "the": they say nothing, and need not be in the text.
			`numnode(plainto_tsquery('russian', search_norm(@` + name + `))) = 0`, `numnode(plainto_tsquery('english', search_norm(@` + name + `))) = 0`,
			`l.search @@ (plainto_tsquery('russian', search_norm(@` + name + `)) || plainto_tsquery('english', search_norm(@` + name + `)))`,
			`l.search @@ to_tsquery('simple', search_norm(@` + name + `) || ':*')`,
		}
		if len([]rune(w)) >= 3 { // shorter parts are everywhere
			alts = append(alts, `l.search_text LIKE '%' || search_norm(@`+name+`) || '%'`)
		}
		if cs := catalog.CategoriesNamed(w); len(cs) > 0 {
			args[name+"c"] = cs
			alts = append(alts, "l.category IN @"+name+"c")
		}
		all = append(all, "("+strings.Join(alts, " OR ")+")")
	}
	return strings.Join(all, " AND ")
}
