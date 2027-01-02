package edition_test

import (
	"testing"

	"github.com/rabbitears-media/server/server/internal/uid"
)

// A fold keeps every profile's favorite of either movie on the movie kept,
// the one already there winning.
func TestFoldKeepsFavorites(t *testing.T) {
	x := setup(t)
	a, b := x.movie(), x.movie()
	one, two := uid.N(1), uid.N(2)
	for _, q := range []string{
		`INSERT INTO account (id, kind, name, created_at, modified_at) VALUES (?1,'adult','A',0,0), (?2,'adult','B',0,0)`,
		`INSERT INTO favorite (account_id, item_id, created_at) VALUES (?1,?4,5), (?2,?3,1), (?2,?4,9)`,
	} {
		if _, err := x.d.Exec(q, one, two, a, b); err != nil {
			t.Fatal(err)
		}
	}
	if err := x.eds.Fold(a, b); err != nil {
		t.Fatal(err)
	}
	rows, err := x.d.Query(`SELECT account_id, item_id, created_at FROM favorite ORDER BY account_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	type fav struct {
		account, item uid.ID
		at            int64
	}
	var got []fav
	for rows.Next() {
		var f fav
		if err := rows.Scan(&f.account, &f.item, &f.at); err != nil {
			t.Fatal(err)
		}
		got = append(got, f)
	}
	if len(got) != 2 || got[0] != (fav{one, a, 5}) || got[1] != (fav{two, a, 1}) {
		t.Fatalf("favorites %+v", got)
	}
}

// A fold keeps every profile's plays of either movie on the movie kept.
func TestFoldKeepsPlays(t *testing.T) {
	x := setup(t)
	a, b := x.movie(), x.movie()
	one, two := uid.N(1), uid.N(2)
	for _, q := range []string{
		`INSERT INTO account (id, kind, name, created_at, modified_at) VALUES (?1,'adult','A',0,0), (?2,'adult','B',0,0)`,
		`INSERT INTO watch_state (account_id, item_id, play_count, last_played_at, changed_at) VALUES (?1,?3,1,10,10), (?1,?4,1,20,20),
			(?2,?4,2,40,40)`,
		`INSERT INTO play (account_id, item_id, played_at) VALUES (?1,?3,10), (?1,?4,20), (?2,?4,30), (?2,?4,40)`,
	} {
		if _, err := x.d.Exec(q, one, two, a, b); err != nil {
			t.Fatal(err)
		}
	}
	if err := x.eds.Fold(a, b); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := x.d.QueryRow(`SELECT group_concat(n, ' ') FROM (SELECT (account_id = ?1) || ':' || (item_id = ?2) || ':' || played_at AS n
		FROM play ORDER BY account_id, played_at)`, one, a).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != "1:1:10 1:1:20 0:1:30 0:1:40" {
		t.Errorf("plays %s", got)
	}
}

// A fold keeps the admin's occasion picks and exclusions of either movie on
// the movie kept, the one already there winning, and every profile's place
// in a playlist or collection that stood on the folded movie.
func TestFoldKeepsOccasionsAndProgress(t *testing.T) {
	x := setup(t)
	a, b := x.movie(), x.movie()
	one := uid.N(1)
	o1, o2, o3, o4 := uid.N(901), uid.N(902), uid.N(903), uid.N(904)
	for _, q := range []string{
		`INSERT INTO account (id, kind, name, created_at, modified_at) VALUES (?1,'adult','A',0,0)`,
		`INSERT INTO occasion (id, name, month, day, days_before, days_after, created_at, modified_at)
			VALUES (?4,'O1',1,1,0,0,0,0), (?5,'O2',1,1,0,0,0,0), (?6,'O3',1,1,0,0,0,0), (?7,'O4',1,1,0,0,0,0)`,
		// O1 picks both, O2 picks b but excludes a, O3 excludes b, O4 picks a but excludes b.
		`INSERT INTO occasion_item (occasion_id, item_id) VALUES (?4,?2), (?4,?3), (?5,?3), (?7,?2)`,
		`INSERT INTO occasion_exclusion (occasion_id, item_id) VALUES (?5,?2), (?6,?3), (?7,?3)`,
		`INSERT INTO playlist (id, account_id, name, kind, created_at, modified_at) VALUES (?1,?1,'P','movies',0,0)`,
		`INSERT INTO collection (id, tmdb_id, name, created_at, modified_at) VALUES (?1,1,'C',0,0)`,
		`INSERT INTO playlist_progress (account_id, playlist_id, item_id, seq, started_at, changed_at) VALUES (?1,?1,?3,0,0,0)`,
		`INSERT INTO collection_progress (account_id, collection_id, item_id, seq, started_at, changed_at) VALUES (?1,?1,?3,0,0,0)`,
		`INSERT INTO show_progress (account_id, show_id, item_id, seq, started_at, changed_at) VALUES (?1,?2,?3,0,0,0)`,
	} {
		if _, err := x.d.Exec(q, one, a, b, o1, o2, o3, o4); err != nil {
			t.Fatal(err)
		}
	}
	if err := x.eds.Fold(a, b); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := x.d.QueryRow(`SELECT
		(SELECT group_concat(n, ' ') FROM (SELECT 'item:' || o.name || ':' || (i.item_id = ?1) AS n FROM occasion_item i JOIN occasion o ON o.id = i.occasion_id
			WHERE o.name LIKE 'O_' ORDER BY o.name)) || ' ' ||
		(SELECT group_concat(n, ' ') FROM (SELECT 'not:' || o.name || ':' || (i.item_id = ?1) AS n FROM occasion_exclusion i JOIN occasion o ON o.id = i.occasion_id
			WHERE o.name LIKE 'O_' ORDER BY o.name)) || ' ' ||
		(SELECT ifnull(item_id = ?1, 'null') FROM playlist_progress) || (SELECT ifnull(item_id = ?1, 'null') FROM collection_progress) ||
		(SELECT ifnull(item_id = ?1, 'null') FROM show_progress)`, a).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if want := "item:O1:1 item:O4:1 not:O2:1 not:O3:1 111"; got != want {
		t.Fatalf("occasions and progress %q, want %q", got, want)
	}
}
