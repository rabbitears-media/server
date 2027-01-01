package item_test

import (
	"database/sql"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rabbitears-media/server/server/internal/db/dbtest"
	"github.com/rabbitears-media/server/server/internal/genre"
	"github.com/rabbitears-media/server/server/internal/item"
	"github.com/rabbitears-media/server/server/internal/uid"
)

// settings is every metadata setting an admin can store.
var settings = []item.Setting{{Source: "local", Mode: "only"}, {Source: "local", Mode: "preferred"},
	{Source: "remote", Mode: "only"}, {Source: "remote", Mode: "preferred"}}

func str(s string) *string { return &s }
func num(n int64) *int64   { return &n }

func TestResolveTakesEachFieldByTheSettings(t *testing.T) {
	local := &item.MetadataRow{Provider: "local", Status: item.Unmatched, Title: str("Local"), PosterPath: str("thumbnails/local/l.jpg"),
		FetchedAt: num(1)}
	remote := &item.MetadataRow{Provider: "tmdb", ProviderID: num(7), Status: "matched", Title: str("Remote"), Overview: str("Words"),
		PosterPath: str("/r.jpg"), BackdropPath: str("/rb.jpg"), FetchedAt: num(2), RetryAt: num(3)}
	type want = resolved
	for _, c := range []struct {
		s    item.Setting
		want want
	}{
		{settings[0], want{"Local", "", "thumbnails/local/l.jpg", "local", "local", "", item.Unmatched, num(1), nil}},
		{settings[1], want{"Local", "Words", "thumbnails/local/l.jpg", "local", "tmdb", "tmdb", "matched", num(2), num(3)}},
		{settings[2], want{"Remote", "Words", "/r.jpg", "tmdb", "tmdb", "tmdb", "matched", num(2), num(3)}},
		{settings[3], want{"Remote", "Words", "/r.jpg", "tmdb", "tmdb", "tmdb", "matched", num(2), num(3)}},
	} {
		v, ok := item.Resolve(c.s, local, remote)
		got := want{textOf(v.Title), textOf(v.Overview), textOf(v.PosterPath), v.PosterFrom, v.BackdropFrom, v.Provider, v.Status, v.FetchedAt, v.RetryAt}
		if !ok || got.String() != c.want.String() {
			t.Errorf("%+v: %v %+v, want %+v", c.s, ok, got, c.want)
		}
	}
	if _, ok := item.Resolve(settings[0], nil, remote); ok {
		t.Error("local only shows a remote row")
	}
	if _, ok := item.Resolve(settings[2], local, nil); ok {
		t.Error("remote only shows a local row")
	}
	if v, ok := item.Resolve(settings[3], local, nil); !ok || textOf(v.Title) != "Local" || v.Status != item.Unmatched || v.FetchedAt != nil {
		t.Errorf("remote preferred, local alone: %v %+v", ok, v)
	}
}

type resolved struct {
	title, overview, poster, posterFrom, backdropFrom, provider, status string
	fetched, retry                                                      *int64
}

func (r resolved) String() string {
	n := func(p *int64) any {
		if p == nil {
			return nil
		}
		return *p
	}
	return fmt.Sprint(r.title, r.overview, r.poster, r.posterFrom, r.backdropFrom, r.provider, r.status, n(r.fetched), n(r.retry))
}

func textOf(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func TestGenreSourceIsTheLeadingSourcesWhileItHasSome(t *testing.T) {
	for _, c := range []struct {
		s             item.Setting
		local, remote bool
		want          string
	}{
		{settings[0], true, true, "local"}, {settings[0], false, true, ""}, {settings[1], false, true, "remote"},
		{settings[1], false, false, "remote"}, {settings[2], true, false, ""}, {settings[2], true, true, "remote"},
		{settings[3], true, false, "local"}, {settings[3], true, true, "remote"},
	} {
		if got := item.GenreSource(c.s, c.local, c.remote); got != c.want {
			t.Errorf("%+v local %v remote %v: %q, want %q", c.s, c.local, c.remote, got, c.want)
		}
	}
}

// UsesRemoteSQL reads the stored setting as Setting.UsesRemote, and as the
// default setting while none is stored.
func TestUsesRemoteSQLAgreesWithTheSetting(t *testing.T) {
	d := dbtest.Open(t)
	var got bool
	if err := d.QueryRow(`SELECT ` + item.UsesRemoteSQL).Scan(&got); err != nil || got != item.DefaultSetting.UsesRemote() {
		t.Fatalf("no setting stored: %v %v", got, err)
	}
	for _, s := range settings {
		dbtest.Sources(t, d, s.Source, s.Mode)
		if err := d.QueryRow(`SELECT ` + item.UsesRemoteSQL).Scan(&got); err != nil || got != s.UsesRemote() {
			t.Errorf("%+v: %v %v", s, got, err)
		}
	}
}

// oldView is the CREATE VIEW statement of name in migration file: how the
// server derived what it now stores, kept as the oracle the stored rows
// must agree with.
func oldView(t *testing.T, file, name string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("..", "db", "migrations", file)) //nolint:gosec // a migration file the test names
	if err != nil {
		t.Fatal(err)
	}
	s := string(body)
	i := strings.Index(s, "CREATE VIEW "+name+" AS")
	if i < 0 {
		i = strings.Index(s, "CREATE VIEW IF NOT EXISTS "+name+" AS")
	}
	if i < 0 {
		t.Fatalf("no view %s in %s", name, file)
	}
	return s[i : i+strings.Index(s[i:], ";\n")]
}

// oracle installs, beside the shown tables, the views they replace.
func oracle(t *testing.T, d *sql.DB) {
	t.Helper()
	for _, v := range []string{"metadata_setting", "item_shown", "item_genre_shown", "credit_shown", "item_keyword_shown"} {
		if _, err := d.Exec(oldView(t, "0001_baseline.sql", v)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.Exec(oldView(t, "0002_sort_title.sql", "item_sort")); err != nil {
		t.Fatal(err)
	}
}

// agree fails the test where the stored rows differ from the views'.
func agree(t *testing.T, d *sql.DB, when string) {
	t.Helper()
	cols := []string{"item_id", "provider", "provider_id", "status", "title", "overview", "release_date", "runtime_minutes",
		"content_rating", "poster_path", "backdrop_path", "external_id", "fetched_at", "retry_at", "poster_from", "backdrop_from"}
	quoted := func(cols ...string) string {
		out := make([]string, len(cols))
		for i, c := range cols {
			out[i] = `quote(` + c + `)`
		}
		return strings.Join(out, ` || '|' || `)
	}
	for _, c := range []struct{ name, view, table string }{
		{"metadata", `SELECT ` + quoted(cols...) + ` FROM item_shown`, `SELECT ` + quoted(cols...) + ` FROM shown_metadata`},
		{"genres", `SELECT ` + quoted("item_id", "genre_id") + ` FROM item_genre_shown`, `SELECT ` + quoted("item_id", "genre_id") + ` FROM shown_genre`},
		{"credits", `SELECT quote(id) FROM credit_shown`, `SELECT quote(id) FROM credit WHERE ` + item.UsesRemoteSQL},
		{"keywords", `SELECT ` + quoted("item_id", "keyword_id") + ` FROM item_keyword_shown`, `SELECT ` + quoted("item_id", "keyword_id") + ` FROM shown_keyword`},
		{"sort articleTitles", `SELECT ` + quoted("item_id", "sort_title") + ` FROM item_sort`,
			`SELECT ` + quoted("id", "sort_title") + ` FROM item WHERE kind IN ('movie','show')`},
	} {
		want, got := lines(t, d, c.view), lines(t, d, c.table)
		if !slices.Equal(got, want) {
			t.Errorf("%s, %s:\nstored %d rows\n%s\nviews %d rows\n%s", when, c.name, len(got), strings.Join(got, "\n"), len(want),
				strings.Join(want, "\n"))
		}
	}
}

func lines(t *testing.T, d *sql.DB, q string) []string {
	t.Helper()
	rows, err := d.Query(q)
	if err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

// articleTitles lead with an article or not, in every way the sort rule reads.
var articleTitles = []string{"The Matrix", "the  lighthouse", "THE\tWire", "The The", "The", "The ", "Therapy", "A", "A Quiet Place",
	"A.I.", "An", "An Education", "an\n\nOdd", "Anna", "Ångström", "The Émigré", "Thé End", "ÄThe One", "A  ", "a b", "1917", ""}

// The shown tables hold what the views they replace showed, under every
// setting, for items with local metadata, remote, both and neither, through
// every kind of write to what they read.
func TestShownTablesAnswerAsTheViewsDid(t *testing.T) {
	d := dbtest.Open(t)
	oracle(t, d)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := d.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	rng := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // seeded, so a failure repeats
	exec(`INSERT INTO library (id, name, kind, created_at, modified_at) VALUES (?, 'L', 'movies', 0, 0), (?, 'M', 'music', 0, 0)`,
		uid.N(1), uid.N(2))
	exec(`INSERT INTO person (id, name, created_at, modified_at) VALUES (?, 'P', 0, 0)`, uid.N(1))
	for g := 1; g <= 4; g++ {
		exec(`INSERT INTO genre (id, name, created_at, modified_at) VALUES (?, ?, 0, 0)`, uid.N(g), fmt.Sprint("G", g))
	}
	// Each field NULL, empty or the source's own value, so the sources and
	// the cases of COALESCE tell apart.
	value := func(source, field string, n int) any {
		switch rng.IntN(3) {
		case 0:
			return nil
		case 1:
			return ""
		}
		return fmt.Sprintf("%s %s %d", source, field, n)
	}
	path := func(source string, n int) any {
		return []any{nil, "", fmt.Sprintf("/%s%d.jpg", source, n), fmt.Sprintf("thumbnails/local/%s%d.jpg", source, n),
			fmt.Sprintf("images/caa/%s%d.jpg", source, n)}[rng.IntN(5)]
	}
	maybe := func(n int64) any {
		if rng.IntN(2) == 0 {
			return nil
		}
		return n
	}
	writeRow := func(id uid.ID, source string, n int) {
		provider := "local"
		if source == "remote" {
			provider = []string{"tmdb", "musicbrainz", "tmdb"}[rng.IntN(3)]
		}
		title := value(source, "title", n)
		if rng.IntN(3) == 0 {
			title = articleTitles[rng.IntN(len(articleTitles))]
		}
		exec(`INSERT OR REPLACE INTO item_metadata (item_id, source, provider, provider_id, status, title, overview, release_date,
			runtime_minutes, content_rating, poster_path, backdrop_path, external_id, fetched_at, retry_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, source, provider, maybe(int64(n)),
			[]string{"matched", "unmatched"}[rng.IntN(2)], title, value(source, "overview", n), value(source, "date", n),
			maybe(int64(90+n)), []any{nil, "", "G", "R", "TV-Y"}[rng.IntN(5)], path(source, n), path(source, n),
			value(source, "external", n), maybe(int64(1000+n)), maybe(int64(2000+n)))
	}
	const items = 60
	ids := make([]uid.ID, items)
	for n := range items {
		id := uid.N(100 + n)
		ids[n] = id
		kind, lib := []string{"movie", "show", "artist"}[n%3], uid.N(1)
		if kind == "artist" {
			lib = uid.N(2)
		}
		exec(`INSERT INTO item (id, library_id, kind, parsed_title, added_at, created_at, modified_at) VALUES (?, ?, ?, ?, 0, 0, 0)`,
			id, lib, kind, articleTitles[n%len(articleTitles)])
		// Local and remote metadata in all four combinations.
		if n&1 != 0 {
			writeRow(id, "local", n)
		}
		if n&2 != 0 {
			writeRow(id, "remote", n)
		}
		for g := 1; g <= 4; g++ {
			if rng.IntN(3) == 0 {
				exec(`INSERT INTO item_genre (item_id, genre_id, source) VALUES (?, ?, ?)`, id, uid.N(g), []string{"local", "remote"}[rng.IntN(2)])
			}
		}
		if n%4 == 0 {
			exec(`INSERT INTO credit (id, item_id, person_id, kind, position, created_at, modified_at) VALUES (?, ?, ?, 'cast', 0, 0, 0)`,
				uid.N(1000+n), id, uid.N(1))
			exec(`INSERT INTO item_keyword (item_id, keyword_id) VALUES (?, ?)`, id, n)
		}
	}
	if err := item.RefreshShown(d, ids...); err != nil {
		t.Fatal(err)
	}
	agree(t, d, "no setting stored")

	// Writes of every kind, each followed by the refresh its repository
	// makes in its transaction.
	mutate := func(n int) {
		t.Helper()
		k := rng.IntN(len(ids))
		id := ids[k]
		switch rng.IntN(8) {
		case 0:
			writeRow(id, "local", 1000+n)
		case 1:
			writeRow(id, "remote", 1000+n)
		case 2:
			exec(`DELETE FROM item_metadata WHERE item_id = ? AND source = ?`, id, []string{"local", "remote"}[rng.IntN(2)])
		case 3:
			exec(`INSERT OR IGNORE INTO item_genre (item_id, genre_id, source) VALUES (?, ?, ?)`, id, uid.N(1+rng.IntN(4)),
				[]string{"local", "remote"}[rng.IntN(2)])
		case 4:
			exec(`DELETE FROM item_genre WHERE item_id = ? AND source = ?`, id, []string{"local", "remote"}[rng.IntN(2)])
		case 5:
			exec(`INSERT OR IGNORE INTO credit (id, item_id, person_id, kind, position, created_at, modified_at) VALUES (?, ?, ?, 'crew', ?, 0, 0)`,
				uid.N(5000+n), id, uid.N(1), n)
		case 6:
			exec(`DELETE FROM item_keyword WHERE item_id = ?`, id)
			exec(`INSERT INTO item_keyword (item_id, keyword_id) VALUES (?, ?)`, id, 500+n)
		case 7:
			exec(`UPDATE item_metadata SET title = ? WHERE item_id = ?`, articleTitles[rng.IntN(len(articleTitles))], id)
		}
		if err := item.RefreshShown(d, id); err != nil {
			t.Fatal(err)
		}
	}
	for i, s := range settings {
		dbtest.Sources(t, d, s.Source, s.Mode)
		agree(t, d, fmt.Sprintf("%+v", s))
		for n := range 40 {
			mutate(i*100 + n)
		}
		agree(t, d, fmt.Sprintf("%+v after writes", s))
	}
	// A deleted item, genre and credit take their shown rows with them, and
	// a genre's carriers may show the other source's.
	if err := item.New(d).Delete(ids[3]); err != nil {
		t.Fatal(err)
	}
	if err := genre.New(d).Delete(uid.N(2)); err != nil {
		t.Fatal(err)
	}
	exec(`DELETE FROM credit WHERE id = ?`, uid.N(1004))
	agree(t, d, "after deletes")
}

// SortTitleOf is the old view's rule, character for character.
func TestSortTitleOfAgreesWithTheView(t *testing.T) {
	d := dbtest.Open(t)
	oracle(t, d)
	if _, err := d.Exec(`INSERT INTO library (id, name, kind, created_at, modified_at) VALUES (?, 'L', 'movies', 0, 0)`, uid.N(1)); err != nil {
		t.Fatal(err)
	}
	for n, title := range append(articleTitles, "The\u00a0Space", "A\u3000Wide", "the\r\nEnd", "THE  ", "Thé", "An\vB") {
		if _, err := d.Exec(`INSERT INTO item (id, library_id, kind, parsed_title, added_at, created_at, modified_at) VALUES (?, ?, 'movie', ?, 0, 0, 0)`,
			uid.N(100+n), uid.N(1), title); err != nil {
			t.Fatal(err)
		}
		var want string
		if err := d.QueryRow(`SELECT sort_title FROM item_sort WHERE item_id = ?`, uid.N(100+n)).Scan(&want); err != nil {
			t.Fatal(err)
		}
		if got := item.SortTitleOf(title); got != want {
			t.Errorf("%q: %q, the view %q", title, got, want)
		}
	}
}
