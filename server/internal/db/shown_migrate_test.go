package db_test

import (
	"database/sql"
	"slices"
	"testing"

	"github.com/rabbitears-media/server/server/internal/db"
	"github.com/rabbitears-media/server/server/internal/item"
	"github.com/rabbitears-media/server/server/internal/uid"
)

// shownRows is what the views showed before the upgrade, and the tables
// after it, in one form.
func shownRows(t *testing.T, d *sql.DB, metadata, genres, credits, keywords string) []string {
	t.Helper()
	var out []string
	for _, q := range []string{
		`SELECT 'm ' || quote(item_id) || quote(provider) || quote(provider_id) || quote(status) || quote(title) || quote(overview) ||
			quote(release_date) || quote(runtime_minutes) || quote(content_rating) || quote(poster_path) || quote(backdrop_path) ||
			quote(external_id) || quote(fetched_at) || quote(retry_at) || quote(poster_from) || quote(backdrop_from) FROM ` + metadata,
		`SELECT 'g ' || quote(item_id) || quote(genre_id) FROM ` + genres,
		`SELECT 'c ' || quote(` + credits + `) FROM ` + map[string]string{"id": "credit_shown", "credit_id": "shown_credit"}[credits],
		`SELECT 'k ' || quote(item_id) || quote(keyword_id) FROM ` + keywords,
		`SELECT 's ' || quote(id) || quote(sort_title) FROM item`,
	} {
		rows, err := d.Query(q)
		got, err := db.Collect(rows, err, db.Column[string])
		if err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		out = append(out, got...)
	}
	slices.Sort(out)
	return out
}

// A server upgraded to the shown tables holds in them what its views
// showed, keeps every sort title, and serves from them before any write:
// recomputing them changes nothing.
func TestMigrationStoresWhatTheViewsShowed(t *testing.T) {
	d := open(t)
	if err := db.MigrateTo(d, 45); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO server_info (id, name, metadata_source, metadata_mode, created_at, modified_at) VALUES (1, 'S', 'local', 'preferred', 0, 0)`,
		`INSERT INTO library (id, name, kind, created_at, modified_at) VALUES (?1, 'Films', 'movies', 0, 0)`,
		`INSERT INTO item (id, library_id, kind, parsed_title, added_at, created_at, modified_at) VALUES
			(?2, ?1, 'movie', 'matrix', 0, 0, 0), (?3, ?1, 'show', 'The Office', 0, 0, 0), (?4, ?1, 'movie', 'A Bare One', 0, 0, 0)`,
		`INSERT INTO item_metadata (item_id, source, provider, title, poster_path, fetched_at) VALUES
			(?2, 'local', 'local', 'The Matrix', 'thumbnails/local/m.jpg', 5)`,
		`INSERT INTO item_metadata (item_id, source, provider, provider_id, status, title, overview, backdrop_path, content_rating, fetched_at,
			retry_at) VALUES (?2, 'remote', 'tmdb', 603, 'matched', 'Matrix', 'Neo', '/mb.jpg', 'R', 6, 7),
			(?3, 'remote', 'tmdb', 2316, 'matched', 'The Office', NULL, NULL, 'TV-14', 8, NULL)`,
		`INSERT INTO genre (id, name, created_at, modified_at) VALUES (?1, 'Action', 0, 0), (?2, 'Comedy', 0, 0)`,
		`INSERT INTO item_genre (item_id, genre_id, source) VALUES (?2, ?1, 'local'), (?2, ?2, 'remote'), (?3, ?2, 'remote')`,
		`INSERT INTO person (id, name, created_at, modified_at) VALUES (?1, 'Keanu', 0, 0)`,
		`INSERT INTO credit (id, item_id, person_id, kind, position, created_at, modified_at) VALUES (?1, ?2, ?1, 'cast', 0, 0, 0)`,
		`INSERT INTO item_keyword (item_id, keyword_id) VALUES (?2, 310), (?3, 9)`,
	} {
		if _, err := d.Exec(q, uid.N(1), uid.N(2), uid.N(3), uid.N(4)); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	before := shownRows(t, d, "item_shown", "item_genre_shown", "id", "item_keyword_shown")
	if len(before) != 10 {
		t.Fatalf("the fixture shows %d rows: %q", len(before), before)
	}
	if err := db.Migrate(d); err != nil {
		t.Fatal(err)
	}
	after := shownRows(t, d, "shown_metadata", "shown_genre", "credit_id", "shown_keyword")
	if !slices.Equal(after, before) {
		t.Errorf("stored\n%q\nthe views showed\n%q", after, before)
	}
	if err := item.RefreshAllShown(d); err != nil {
		t.Fatal(err)
	}
	if again := shownRows(t, d, "shown_metadata", "shown_genre", "credit_id", "shown_keyword"); !slices.Equal(again, before) {
		t.Errorf("recomputed\n%q\nmigrated\n%q", again, before)
	}
	rows, err := d.Query(`SELECT name FROM sqlite_schema WHERE type IN ('view', 'trigger') AND (name LIKE 'item\_%' ESCAPE '\'
		OR name IN ('metadata_setting', 'credit_shown', 'profile_home_row'))`)
	left, err := db.Collect(rows, err, db.Column[string])
	if err != nil || len(left) != 0 {
		t.Errorf("left behind: %v %v", left, err)
	}
}
