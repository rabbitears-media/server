package session

import (
	"strings"
	"testing"

	"github.com/rabbitears-media/server/server/internal/db/dbtest"
)

// Every session end prunes old samples, so the prune seeks by time rather
// than scanning the table.
func TestPruneSamplesUsesIndex(t *testing.T) {
	d := dbtest.Open(t)
	rows, err := d.Query(`EXPLAIN QUERY PLAN `+pruneSamples, 0)
	if err != nil {
		t.Fatal(err)
	}
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	_ = rows.Close()
	if got := strings.Join(plan, "\n"); !strings.Contains(got, "INDEX throughput_sample_at") {
		t.Fatalf("the prune does not seek by time:\n%s", got)
	}
}
