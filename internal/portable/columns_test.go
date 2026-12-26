//go:build integration

package portable

import (
	"reflect"
	"strings"
)

// hasColumn: references are named after what they point to (seller for
// seller_id).
func hasColumn(row any, column string) bool {
	if row == nil {
		return false
	}
	t := reflect.TypeOf(row)
	for f := range t.NumField() {
		if tag := t.Field(f).Tag.Get("db"); tag == column || tag == strings.TrimSuffix(column, "_id") {
			return true
		}
	}
	return false
}
