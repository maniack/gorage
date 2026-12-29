//go:build integration

package store

import (
	"slices"
	"strings"
	"testing"

	"github.com/maniack/gorage/internal/testutil/pgtest"
)

// notInExport: tables that refer to people and stay out of their export.
var notInExport = []string{
	"rescue_sessions", // an hour's access of a program, by its token's hash
}

// A new table about people fails this until somebody decides on the export.
func TestExportCoversEveryTable(t *testing.T) {
	db := open(t, pgtest.NewDatabase(t))
	if _, err := migrator(t, db).Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	var tables []string
	if err := db.Gorm.WithContext(t.Context()).Raw(`SELECT DISTINCT conrelid::regclass::text FROM pg_constraint
		WHERE contype = 'f' AND confrelid = 'users'::regclass`).Scan(&tables).Error; err != nil {
		t.Fatal(err)
	}
	if len(tables) < 10 {
		t.Fatalf("only %v refer to people", tables)
	}
	var all strings.Builder
	for _, sql := range personalSections {
		all.WriteString(sql + " ")
	}
	words := strings.FieldsFunc(all.String(), func(r rune) bool { return r != '_' && (r < 'a' || r > 'z') })
	for _, table := range tables {
		if !slices.Contains(words, table) && !slices.Contains(notInExport, table) {
			t.Errorf("table %s is neither exported nor listed as left out", table)
		}
	}
}
