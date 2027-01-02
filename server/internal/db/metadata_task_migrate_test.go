package db_test

import (
	"testing"

	"github.com/rabbitears-media/server/server/internal/db"
	"github.com/rabbitears-media/server/server/internal/uid"
)

func TestMetadataTaskGoesDailyUnlessItsIntervalWasChanged(t *testing.T) {
	for from, want := range map[int]int{3600: 86400, 7200: 7200} {
		d := open(t)
		if err := db.MigrateTo(d, 50); err != nil {
			t.Fatal(err)
		}
		exec(t, d, `INSERT INTO task (id, name, kind, interval_seconds, enabled, created_at, modified_at)
			VALUES (?, 'Refresh metadata', 'metadata', ?, 1, 0, 0), (?, 'Smart lists', 'smart', 3600, 1, 0, 0)`, uid.N(1), from, uid.N(2))
		if err := db.Migrate(d); err != nil {
			t.Fatal(err)
		}
		var metadata, smart int
		if err := d.QueryRow(`SELECT (SELECT interval_seconds FROM task WHERE kind = 'metadata'),
			(SELECT interval_seconds FROM task WHERE kind = 'smart')`).Scan(&metadata, &smart); err != nil {
			t.Fatal(err)
		}
		if metadata != want || smart != 3600 {
			t.Errorf("from %d: metadata every %d, smart every %d; want %d and 3600", from, metadata, smart, want)
		}
	}
}
