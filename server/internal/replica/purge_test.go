package replica_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/rabbitears-media/server/server/internal/db"
	"github.com/rabbitears-media/server/server/internal/person"
	"github.com/rabbitears-media/server/server/internal/replica"
	"github.com/rabbitears-media/server/server/internal/uid"
)

// Purging forgets tombstones and actions past the retention, and raises the
// purged version over the forgotten tombstones, so a client behind it
// snapshots rather than miss a deletion.
func TestPurge(t *testing.T) {
	d := seeded(t)
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	old, fresh := db.Ms(now.Add(-replica.Retention-time.Minute)), db.Ms(now.Add(-replica.Retention+time.Minute))
	mustExec(t, d, `INSERT INTO sync_tombstone (tbl, k1, version, at) VALUES ('item', uid(7), 40, ?), ('item', uid(8), 30, ?), ('item', uid(9), 50, ?)`,
		old, old, fresh)
	mustExec(t, d, `INSERT INTO sync_action (device_id, uuid, result, processed_at) VALUES
		(uid(1), x'00000000000000000000000000000001', 'accepted', ?), (uid(1), x'00000000000000000000000000000002', 'rejected', ?)`, old, fresh)
	sum, err := replica.Purge(d, now)
	if err != nil {
		t.Fatal(err)
	}
	if sum != "2 tombstones and 1 action purged" {
		t.Errorf("summary %q", sum)
	}
	nine := uid.N(9)
	if got := strs(t, d, `SELECT hex(k1) FROM sync_tombstone UNION ALL SELECT hex(uuid) FROM sync_action`); len(got) != 2 ||
		got[0] != fmt.Sprintf("%X", nine[:]) || got[1] != "00000000000000000000000000000002" {
		t.Errorf("kept %v", got)
	}
	if got := stamp(t, d, `SELECT purged_version FROM sync_clock`); got != 40 {
		t.Errorf("purged version %d", got)
	}
	// A purge that finds nothing old never lowers it.
	if _, err := replica.Purge(d, now); err != nil {
		t.Fatal(err)
	}
	if got := stamp(t, d, `SELECT purged_version FROM sync_clock`); got != 40 {
		t.Errorf("purged version %d after an empty purge", got)
	}
}

// People purged for being credited on nothing leave every replica: page by
// page as a diff, or as a snapshot when they were most of what it holds.
func TestPurgedPeopleLeaveReplicas(t *testing.T) {
	d := twoHouseholds(t)
	s := syncOf(t, d)
	crowd := func(from, to int) {
		t.Helper()
		mustExec(t, d, `WITH RECURSIVE n(i) AS (VALUES (?) UNION ALL SELECT i + 1 FROM n WHERE i < ?)
			INSERT INTO person (id, tmdb_id, name, created_at, modified_at) SELECT uid(i), iif(i % 2, i, NULL), 'P' || i, 0, 0 FROM n`, from, to)
	}
	c := copyOf{}
	crowd(1000, 1019)
	since, err := pull(context.Background(), s, uid.N(201), c, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(c["person"]); n != 21 {
		t.Fatalf("a replica of %d people", n)
	}
	purge := func(want string) {
		t.Helper()
		if sum, err := person.New(d).PurgeUncredited(time.Now()); err != nil || sum != want {
			t.Fatalf("%q %v, want %q", sum, err, want)
		}
	}
	purge("20 people purged")
	if tombstone(t, d, "person", uid.N(1000)) == 0 || tombstone(t, d, "person", uid.N(1)) != 0 {
		t.Error("the purged are not the ones tombstoned")
	}
	since = diffPull(t, s, uid.N(201), c, since, "after a purge")
	converged(t, d, uid.N(201), c, since, "after a purge")
	if len(c["person"]) != 1 || c["person"][key(1)] == "" {
		t.Errorf("left %v", c["person"])
	}

	crowd(2000, 2999)
	if since, err = pull(context.Background(), s, uid.N(201), c, since); err != nil {
		t.Fatal(err)
	}
	purge("1000 people purged")
	if p := changes(t, s, uid.N(201), since, "", 1000); p.Mode != replica.Snapshot {
		t.Errorf("most of the replica purged: %s", p.Mode)
	}
	if since, err = pull(context.Background(), s, uid.N(201), c, since); err != nil {
		t.Fatal(err)
	}
	converged(t, d, uid.N(201), c, since, "after most was purged")
}
