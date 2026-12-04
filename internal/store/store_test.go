package store

import (
	"path/filepath"
	"testing"
)

func TestOpenSchemaTwoTables(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "nested", "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	rows, err := s.DB.Query(`SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, name)
	}
	if len(tables) != 2 || tables[0] != "job_rows" || tables[1] != "jobs" {
		t.Fatalf("diharapkan hanya tabel [job_rows jobs], didapat %v", tables)
	}
}
