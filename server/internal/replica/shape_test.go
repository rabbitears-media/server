package replica_test

import (
	"database/sql"
	"flag"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/rabbitears-media/server/server/internal/uid"
)

var update = flag.Bool("update", false, "rewrite shape.txt from a built snapshot")

// shapeFile is read by cmd/spec-compat, which compares it with the previous
// release's.
const shapeFile = "shape.txt"

// shape lists every table and view in r, one line per column: kind, name,
// column, declared type and primary-key position, tab-separated and sorted.
func shape(t *testing.T, r *sql.DB) string {
	t.Helper()
	rows, err := r.Query(`SELECT s.type, s.name, c.name, c.type, c.pk
		FROM sqlite_schema s, pragma_table_info(s.name) c
		WHERE s.type IN ('table', 'view') AND s.name NOT LIKE 'sqlite_%'
		ORDER BY s.name, c.name`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var b strings.Builder
	b.WriteString("# The replica's tables and views, from a built snapshot. Regenerate:\n")
	b.WriteString("# go test ./internal/replica -run TestShapeFileIsCurrent -update\n")
	for rows.Next() {
		var kind, name, col, typ string
		var pk int
		if err := rows.Scan(&kind, &name, &col, &typ, &pk); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&b, "%s\t%s\t%s\t%s\t%d\n", kind, name, col, typ, pk)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestShapeFileIsCurrent(t *testing.T) {
	r, _ := snapshotOf(t, syncOf(t, twoHouseholds(t)), uid.N(201))
	got := shape(t, r)
	if *update {
		if err := os.WriteFile(shapeFile, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(shapeFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != got {
		t.Fatalf("%s is stale; regenerate it: go test ./internal/replica -run TestShapeFileIsCurrent -update", shapeFile)
	}
}
