package service_test

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rabbitears-media/server/server/internal/account"
	"github.com/rabbitears-media/server/server/internal/db"
	"github.com/rabbitears-media/server/server/internal/db/dbtest"
	"github.com/rabbitears-media/server/server/internal/db/seed"
	"github.com/rabbitears-media/server/server/internal/item"
	"github.com/rabbitears-media/server/server/internal/playlist"
	"github.com/rabbitears-media/server/server/internal/progress"
	"github.com/rabbitears-media/server/server/internal/replica"
	"github.com/rabbitears-media/server/server/internal/service"
	"github.com/rabbitears-media/server/server/internal/station"
	"github.com/rabbitears-media/server/server/internal/uid"
)

// beforeShowRuns is the last schema version whose Home took shows from what
// was watched.
const beforeShowRuns = 54

// upgrade is a database made at beforeShowRuns, its rows in that version's
// SQL: the repos write the newest schema. Shows have one season, and an
// episode is named "<show>/<number>".
type upgrade struct {
	t      *testing.T
	d      *sql.DB
	tv     uid.ID
	shows  map[string]uid.ID
	eps    map[string]uid.ID
	titles map[uid.ID]string
}

func newUpgrade(t *testing.T) *upgrade {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	seed.Must(t, err)
	t.Cleanup(func() { _ = d.Close() })
	seed.Must(t, db.MigrateTo(d, beforeShowRuns))
	x := &upgrade{t, d, uid.New(), map[string]uid.ID{}, map[string]uid.ID{}, map[uid.ID]string{}}
	x.exec(`INSERT INTO library (id, name, kind, created_at, modified_at) VALUES (?, 'tv', 'tv', 0, 0)`, x.tv)
	return x
}

func (x *upgrade) exec(q string, args ...any) {
	x.t.Helper()
	_, err := x.d.Exec(q, args...)
	seed.Must(x.t, err)
}

// migrate brings the schema to the newest, as a start does before it makes
// runs.
func (x *upgrade) migrate() {
	x.t.Helper()
	seed.Must(x.t, replica.Migrate(x.d, "1"))
	dbtest.Sources(x.t, x.d, "local", "preferred") // so that remote ratings show
}

// adult adds an adult, who may hide kids' content.
func (x *upgrade) adult(name string, hideKids bool) uid.ID {
	x.t.Helper()
	id := uid.New()
	x.exec(`INSERT INTO account (id, kind, email, name, password_hash, hide_kids_content, created_at, modified_at)
		VALUES (?, 'adult', ?, ?, 'x', ?, 0, 0)`, id, name+"@example.test", name, hideKids)
	return id
}

func (x *upgrade) item(library uid.ID, parent *uid.ID, kind, title string, season, episode *int) uid.ID {
	x.t.Helper()
	id := uid.New()
	x.exec(`INSERT INTO item (id, library_id, parent_id, kind, parsed_title, season_number, episode_number, sort_title, added_at, created_at, modified_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, 0, 0)`, id, library, parent, kind, title, season, episode, item.SortTitleOf(title))
	return id
}

// show adds a show of n episodes rated rating.
func (x *upgrade) show(title, rating string, n int) {
	x.t.Helper()
	show := x.item(x.tv, nil, item.Show, title, nil, nil)
	x.exec(`INSERT INTO item_metadata (item_id, status, title, content_rating) VALUES (?, 'matched', ?, ?)`, show, title, rating)
	season := x.item(x.tv, &show, item.Season, title, new(1), nil)
	x.shows[title], x.titles[show] = show, title
	for i := 1; i <= n; i++ {
		name := fmt.Sprintf("%s/%d", title, i)
		x.eps[name] = x.item(x.tv, &season, item.Episode, title, nil, &i)
		x.titles[x.eps[name]] = name
	}
}

// state stores the profile's state of an episode as last played at second s.
func (x *upgrade) state(who uid.ID, ep string, watched bool, positionMs int64, s int) {
	x.t.Helper()
	x.exec(`INSERT INTO watch_state (account_id, item_id, position_ms, watched, last_played_at, changed_at) VALUES (?1, ?2, ?3, ?4, ?5, ?5)
		ON CONFLICT DO UPDATE SET position_ms = ?3, watched = ?4, last_played_at = ?5, changed_at = ?5`, who, x.eps[ep], positionMs, watched, db.Ms(at(s)))
}

func (x *upgrade) watched(who uid.ID, s int, eps ...string) {
	x.t.Helper()
	for _, ep := range eps {
		x.state(who, ep, true, 0, s)
	}
}

// playlistAt makes the profile a playlist of items whose run moved to row i
// at second s.
func (x *upgrade) playlistAt(who uid.ID, name, kind string, i, s int, items ...uid.ID) {
	x.t.Helper()
	id, run := uid.New(), uid.ID{}
	x.titles[id] = name
	x.exec(`INSERT INTO playlist (id, account_id, name, kind, created_at, modified_at) VALUES (?, ?, ?, ?, 0, 0)`, id, who, name, kind)
	for n, it := range items {
		entry := uid.New()
		x.exec(`INSERT INTO playlist_entry (id, playlist_id, item_id, rank, added_at, created_at, modified_at) VALUES (?, ?, ?, ?, 0, 0, 0)`,
			entry, id, it, string(rune('b'+n)))
		if n == i {
			run = entry
		}
	}
	x.exec(`INSERT INTO playlist_progress (account_id, playlist_id, entry_id, item_id, seq, started_at, changed_at) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?6)`,
		who, id, run, items[i], i, db.Ms(at(s)))
}

// viewer is the profile as a request makes it.
func (x *upgrade) viewer(who uid.ID) station.Viewer {
	x.t.Helper()
	a, err := account.New(x.d).Get(who)
	seed.Must(x.t, err)
	return station.Viewer{ProfileID: who, Audience: service.BrowseAudienceFor(a)}
}

// row is a row of the profile's Home, each tile as its item, with the
// playlist it plays in.
func (x *upgrade) row(who uid.ID, kind string) []string {
	x.t.Helper()
	rows, err := service.New(x.d).Home.Home(x.viewer(who), at(0), []string{kind})
	seed.Must(x.t, err)
	out := []string{}
	for _, r := range rows {
		for _, en := range r.Entries {
			out = append(out, x.tile(en))
		}
	}
	return out
}

// earlier is the profile's Next up as the rules before runs make it.
func (x *upgrade) earlier(who uid.ID) []string {
	x.t.Helper()
	row, err := service.New(x.d).Home.EarlierNextUp(x.viewer(who))
	seed.Must(x.t, err)
	out := []string{}
	for _, en := range row {
		out = append(out, x.tile(en))
	}
	return out
}

func (x *upgrade) tile(en service.HomeEntry) string {
	s := x.titles[en.Item.ID]
	if en.Container != nil {
		s += " in " + x.titles[en.Container.ContainerID]
	}
	return s
}

// runs are the profile's runs of shows as "<episode>@<second>".
func (x *upgrade) runs(who uid.ID) []string {
	x.t.Helper()
	all, err := progress.Shows(x.d).List(who)
	seed.Must(x.t, err)
	out := []string{}
	for _, p := range all {
		ep := "complete"
		if p.ItemID != nil {
			ep = x.titles[*p.ItemID]
			if want := x.eps[ep]; x.shows[strings.Split(ep, "/")[0]] != p.ContainerID || want != *p.ItemID || fmt.Sprint(p.Seq+1) != strings.Split(ep, "/")[1] {
				x.t.Errorf("run of %s at %s, seq %d", x.titles[p.ContainerID], ep, p.Seq)
			}
		}
		out = append(out, fmt.Sprintf("%s@%d", ep, int(p.ChangedAt.Sub(at(0)).Seconds())))
	}
	slices.Sort(out)
	return out
}

// dump is every row of a table, but for its sync version.
func (x *upgrade) dump(table string) []string {
	x.t.Helper()
	rows, err := x.d.Query(`SELECT * FROM ` + table) //nolint:gosec // a name the test wrote
	seed.Must(x.t, err)
	cols, err := rows.Columns()
	seed.Must(x.t, err)
	out, err := db.Collect(rows, nil, func(s db.Scanner) (string, error) {
		vals, ptrs := make([]any, len(cols)), make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		err := s.Scan(ptrs...)
		vals[slices.Index(cols, "sync_version")] = nil
		return fmt.Sprintf("%x", vals), err
	})
	seed.Must(x.t, err)
	slices.Sort(out)
	return out
}

func (x *upgrade) same(what string, got, want []string) {
	x.t.Helper()
	if !slices.Equal(got, want) {
		x.t.Errorf("%s\n%q\nwant\n%q", what, got, want)
	}
}

// library is the shows and profiles of an upgrade with every kind of tile:
// an adult with more candidates than Next up holds, a kid on ratings and an
// adult hiding kids' content.
func (x *upgrade) library() (adult, kid, hiding uid.ID) {
	x.t.Helper()
	adult, hiding, kid = x.adult("adult", false), x.adult("hiding", true), uid.New()
	home := uid.New()
	x.exec(`INSERT INTO household (id, name, adult_id, created_at, modified_at) VALUES (?, 'Home', ?, 0, 0)`, home, adult)
	x.exec(`INSERT INTO account (id, kind, name, household_id, tv_ceiling, birthday, created_at, modified_at)
		VALUES (?, 'kid', 'Kid', ?, 'TV-PG', '2017-12-01', 0, 0)`, kid, home)

	// Marked watched in one go, each through: the earliest episode is the
	// latest played. Made out of title order, which the row takes on a tie.
	x.show("The Zoo", "TV-MA", 3)
	x.show("Abbey", "TV-PG", 3)
	x.watched(adult, 90, "The Zoo/1", "The Zoo/2", "The Zoo/3", "Abbey/1", "Abbey/2", "Abbey/3")
	x.show("Partly", "TV-G", 3)
	x.watched(adult, 80, "Partly/1")
	// A watched show played again, its second episode part way.
	x.show("Going", "TV-MA", 3)
	x.watched(adult, 10, "Going/1", "Going/2", "Going/3")
	x.state(adult, "Going/2", true, 60_000, 85)
	// Nothing watched yet, the first episode part way.
	x.show("Begun", "TV-MA", 2)
	x.state(adult, "Begun/1", false, 60_000, 84)
	// Its next episode has no file left.
	x.show("Missing", "TV-MA", 3)
	x.watched(adult, 79, "Missing/1")
	file, edition := uid.New(), uid.New()
	x.exec(`INSERT INTO media_file (id, path, size_bytes, file_modified_at, missing_at, created_at, modified_at) VALUES (?, '/tv/missing.mkv', 1, 0, 1, 0, 0)`, file)
	x.exec(`INSERT INTO edition (id, item_id, created_at, modified_at) VALUES (?, ?, 0, 0)`, edition, x.eps["Missing/2"])
	x.exec(`INSERT INTO edition_file (edition_id, media_file_id) VALUES (?, ?)`, edition, file)
	// A playlist is at the show's next episode, moved there before the show
	// was played last.
	x.show("Shared", "TV-MA", 3)
	x.watched(adult, 78, "Shared/1")
	x.playlistAt(adult, "Binge", playlist.TV, 0, 20, x.eps["Shared/2"])
	films := uid.New()
	x.exec(`INSERT INTO library (id, name, kind, created_at, modified_at) VALUES (?, 'movies', 'movies', 0, 0)`, films)
	heat, ronin := x.item(films, nil, item.Movie, "Heat", nil, nil), x.item(films, nil, item.Movie, "Ronin", nil, nil)
	x.titles[heat], x.titles[ronin] = "Heat", "Ronin"
	x.playlistAt(adult, "Marathon", playlist.Movies, 1, 77, heat, ronin)
	// Watched through, and set back to unwatched: neither has a tile.
	x.show("Done", "TV-MA", 2)
	x.watched(adult, 75, "Done/1")
	x.watched(adult, 76, "Done/2")
	x.show("Unwatched", "TV-MA", 2)
	x.state(adult, "Unwatched/1", false, 0, 76)
	for i := range 8 {
		title := fmt.Sprintf("Show %d", i)
		x.show(title, "TV-MA", 2)
		x.watched(adult, 50-i, title+"/1")
	}

	for _, who := range []uid.ID{kid, hiding} {
		x.watched(who, 30, "Abbey/1")
		x.watched(who, 31, "The Zoo/1")
		x.watched(who, 32, "Partly/2")
	}
	return adult, kid, hiding
}

var (
	adultRow = []string{"Abbey/2", "The Zoo/2", "Partly/2", "Missing/3", "Shared/2 in Binge", "Ronin in Marathon",
		"Show 0/2", "Show 1/2", "Show 2/2", "Show 3/2", "Show 4/2", "Show 5/2"}
	kidRow    = []string{"Partly/3", "Abbey/2"}
	hidingRow = []string{"The Zoo/2", "Abbey/2"}
)

// The first start after the upgrade gives each show with a tile in Next up a
// run at the episode its tile shows, and each one part way through its
// current episode a run there, as of when the show was last played, so Home
// stays as it was. It touches nothing else, and no later start brings back
// a run since ended.
func TestShowRunsStartAtWhatNextUpShowed(t *testing.T) {
	x := newUpgrade(t)
	adult, kid, hiding := x.library()
	rows := func(when string) {
		t.Helper()
		x.same("the adult's Next up "+when, x.row(adult, service.HomeNextUp), adultRow)
		x.same("their Continue watching "+when, x.row(adult, service.HomeContinueWatching), []string{"Going/2", "Begun/1"})
		x.same("the kid's Next up "+when, x.row(kid, service.HomeNextUp), kidRow)
		x.same("the Next up of who hides kids' content "+when, x.row(hiding, service.HomeNextUp), hidingRow)
	}
	x.migrate()
	states, lists := x.dump("watch_state"), x.dump("playlist_progress")
	x.same("the adult's row by the earlier rules", x.earlier(adult), adultRow)
	x.same("the kid's row by the earlier rules", x.earlier(kid), kidRow)
	x.same("the row of who hides kids' content by the earlier rules", x.earlier(hiding), hidingRow)

	seed.Must(t, service.StartShowRuns(x.d))
	rows("after the upgrade")
	x.same("the adult's runs", x.runs(adult), []string{"Abbey/2@90", "Begun/1@84", "Going/2@85", "Missing/3@79", "Partly/2@80", "Shared/2@78",
		"Show 0/2@50", "Show 1/2@49", "Show 2/2@48", "Show 3/2@47", "Show 4/2@46", "Show 5/2@45", "The Zoo/2@90"})
	x.same("the kid's runs", x.runs(kid), []string{"Abbey/2@30", "Partly/3@32"})
	x.same("the runs of who hides kids' content", x.runs(hiding), []string{"Abbey/2@30", "The Zoo/2@31"})
	x.same("watch state", x.dump("watch_state"), states)
	x.same("playlists' runs", x.dump("playlist_progress"), lists)

	runs := x.dump("show_progress")
	seed.Must(t, service.StartShowRuns(x.d))
	x.same("runs after a second start", x.dump("show_progress"), runs)
	rows("after a second start")

	seed.Must(t, progress.Shows(x.d).DeleteAt(adult, x.shows["Abbey"], time.Now()))
	runs = x.dump("show_progress")
	seed.Must(t, service.StartShowRuns(x.d))
	x.same("runs once one ended", x.dump("show_progress"), runs)
	x.same("the row once it ended", x.row(adult, service.HomeNextUp), adultRow[1:])
}

// A start cut short leaves no run, and the next one makes them all.
func TestShowRunsStartAllOrNone(t *testing.T) {
	x := newUpgrade(t)
	adult, kid, _ := x.library()
	x.migrate()
	x.exec(`CREATE TRIGGER cut BEFORE INSERT ON show_progress WHEN (SELECT COUNT(*) FROM show_progress) = 14
		BEGIN SELECT RAISE(ABORT, 'cut short'); END`)
	if err := service.StartShowRuns(x.d); err == nil || !strings.Contains(err.Error(), "cut short") {
		t.Fatalf("got %v, want it cut short", err)
	}
	if got := x.dump("show_progress"); len(got) != 0 {
		t.Fatalf("left behind: %q", got)
	}
	x.exec(`DROP TRIGGER cut`)
	seed.Must(t, service.StartShowRuns(x.d))
	x.same("the adult's", x.row(adult, service.HomeNextUp), adultRow)
	x.same("the kid's", x.row(kid, service.HomeNextUp), kidRow)
}

// A show that has a run, complete or not, keeps it.
func TestShowRunsStartKeepsARun(t *testing.T) {
	x := newUpgrade(t)
	a := x.adult("a", false)
	for _, title := range []string{"Alpha", "Beta", "Gamma"} {
		x.show(title, "TV-MA", 4)
		x.watched(a, 50, title+"/1")
	}
	save := func(title string, ep any, seq int) {
		t.Helper()
		x.exec(`INSERT INTO show_progress (account_id, show_id, item_id, seq, started_at, changed_at) VALUES (?1, ?2, ?3, ?4, ?5, ?5)`,
			a, x.shows[title], ep, seq, db.Ms(at(5)))
	}
	save("Alpha", x.eps["Alpha/4"], 3)
	save("Beta", nil, progress.Ended)
	x.migrate()
	seed.Must(t, service.StartShowRuns(x.d))
	x.same("runs", x.runs(a), []string{"Alpha/4@5", "Gamma/2@50", "complete@5"})
}

// A new database, and a profile made since the upgrade, start with no run,
// whatever is watched before the next start.
func TestShowRunsStartOnlyForProfilesUpgraded(t *testing.T) {
	x := dexter(t)
	x.watched(101)
	seed.Must(t, service.StartShowRuns(x.d))
	got, err := progress.Shows(x.d).List(x.who.ID)
	if err != nil || len(got) != 0 {
		t.Fatalf("a new database: %+v, %v", got, err)
	}

	u := newUpgrade(t)
	u.show("Alpha", "TV-MA", 2)
	u.migrate()
	since := seed.Adult(t, u.d, "since@example.test")
	u.watched(since.ID, 50, "Alpha/1")
	seed.Must(t, service.StartShowRuns(u.d))
	u.same("a profile made since", u.runs(since.ID), nil)
}
