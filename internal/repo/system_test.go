package repo

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

// A column that is missing in picturesInUse would lose its pictures after a day.
func TestEveryPictureColumnCountsAsUse(t *testing.T) {
	conn, err := Open(t.Context(), filepath.Join(t.TempDir(), "kitchen.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	columns, err := collect(t.Context(), conn, func(rows *sql.Rows) (string, error) {
		var column string
		return column, rows.Scan(&column)
	}, `SELECT c.name || ' FROM ' || t.name FROM sqlite_schema t, pragma_table_info(t.name) c
		WHERE t.type = 'table' AND c.name LIKE '%\_path' ESCAPE '\' AND c.name <> 'local_video_path'`)
	if err != nil || len(columns) == 0 {
		t.Fatalf("columns = %v, %v", columns, err)
	}
	query := strings.ReplaceAll(picturesInUse, " AS name", "")
	for _, column := range columns {
		if !strings.Contains(query, "SELECT "+column+"\n") {
			t.Errorf("picturesInUse does not SELECT %s", column)
		}
	}
}
