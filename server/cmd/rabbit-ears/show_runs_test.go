package main

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/rabbitears-media/server/server/internal/db"
	"github.com/rabbitears-media/server/server/internal/db/seed"
	"github.com/rabbitears-media/server/server/internal/progress"
	"github.com/rabbitears-media/server/server/internal/uid"
)

// The first start on a database from before shows had runs makes them
// before it serves, and a run ended since stays ended at the next.
func TestStartMakesShowRunsOnce(t *testing.T) {
	dir := t.TempDir()
	d, err := db.Open(filepath.Join(dir, "t.db"))
	seed.Must(t, err)
	defer func() { _ = d.Close() }()
	seed.Must(t, db.MigrateTo(d, 54))
	// In that version's SQL: the repos write the newest schema.
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := d.Exec(q, args...)
		seed.Must(t, err)
	}
	who, lib, show, season := uid.New(), uid.New(), uid.New(), uid.New()
	exec(`INSERT INTO account (id, kind, email, name, password_hash, created_at, modified_at) VALUES (?, 'adult', 'a@example.test', 'a', 'x', 0, 0)`, who)
	exec(`INSERT INTO library (id, name, kind, created_at, modified_at) VALUES (?, 'tv', 'tv', 0, 0)`, lib)
	add := `INSERT INTO item (id, library_id, parent_id, kind, parsed_title, season_number, episode_number, sort_title, added_at, created_at, modified_at)
		VALUES (?, ?, ?, ?, 'Alpha', ?, ?, 'alpha', 0, 0, 0)`
	exec(add, show, lib, nil, "show", nil, nil)
	exec(add, season, lib, show, "season", 1, nil)
	for n := range 2 {
		ep := uid.New()
		exec(add, ep, lib, season, "episode", nil, n+1)
		if n == 0 {
			exec(`INSERT INTO watch_state (account_id, item_id, watched, last_played_at, changed_at) VALUES (?, ?, 1, 1, 1)`, who, ep)
		}
	}
	runs := func() int {
		t.Helper()
		all, err := progress.Shows(d).List(who)
		seed.Must(t, err)
		return len(all)
	}

	cmd, exited, _ := serve(t, dir)
	if n := runs(); n != 1 {
		t.Fatalf("%d runs once it serves, want 1", n)
	}
	seed.Must(t, progress.Shows(d).DeleteAt(who, show, time.Now()))
	seed.Must(t, cmd.Process.Signal(syscall.SIGTERM))
	if err := <-exited; err != nil {
		t.Fatal(err)
	}
	serve(t, dir)
	if n := runs(); n != 0 {
		t.Fatalf("%d runs at the next start, want none", n)
	}
}
