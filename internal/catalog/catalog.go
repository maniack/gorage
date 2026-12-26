// Package catalog holds the fixed listing categories and conditions
// (DESIGN §4). catalog.json is shared with the SPA, which localizes the names.
package catalog

import (
	_ "embed"
	"encoding/json"
	"slices"
)

//go:embed catalog.json
var raw []byte

var doc = func() struct {
	Categories []string `json:"categories"`
	Conditions []string `json:"conditions"`
} {
	var d struct {
		Categories []string `json:"categories"`
		Conditions []string `json:"conditions"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		panic("catalog: " + err.Error())
	}
	return d
}()

func Categories() []string { return slices.Clone(doc.Categories) }
func Conditions() []string { return slices.Clone(doc.Conditions) }

func IsCategory(s string) bool  { return slices.Contains(doc.Categories, s) }
func IsCondition(s string) bool { return slices.Contains(doc.Conditions, s) }
