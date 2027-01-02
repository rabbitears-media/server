package service_test

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/rabbitears-media/server/server/internal/account"
	"github.com/rabbitears-media/server/server/internal/db"
	"github.com/rabbitears-media/server/server/internal/db/dbtest"
	"github.com/rabbitears-media/server/server/internal/db/seed"
	"github.com/rabbitears-media/server/server/internal/item"
	"github.com/rabbitears-media/server/server/internal/library"
	"github.com/rabbitears-media/server/server/internal/live"
	"github.com/rabbitears-media/server/server/internal/mediafile"
	"github.com/rabbitears-media/server/server/internal/progress"
	"github.com/rabbitears-media/server/server/internal/service"
	"github.com/rabbitears-media/server/server/internal/uid"
	"github.com/rabbitears-media/server/server/internal/watchstate"
)

// series is an adult and a show of episodes named by season and number:
// 101 to 103, 201 and 202, and the special 1, made out of play order.
type series struct {
	t      *testing.T
	d      *sql.DB
	s      *service.Services
	who    *account.Account
	lib    uid.ID
	show   uid.ID
	season map[int]uid.ID
	ep     map[int]uid.ID
	cursor string
}

func newSeries(t *testing.T, episodes ...int) *series {
	t.Helper()
	d := dbtest.Open(t)
	x := &series{t: t, d: d, s: service.New(d), who: seed.Adult(t, d, "a@example.test"), lib: seed.Library(t, d, library.TV).ID,
		season: map[int]uid.ID{}, ep: map[int]uid.ID{}}
	x.show = x.item(nil, item.Show, 0)
	for _, n := range episodes {
		x.add(n)
	}
	x.cursor = x.s.Events.Cursor()
	return x
}

func dexter(t *testing.T) *series { return newSeries(t, 1, 202, 201, 103, 102, 101) }

func (x *series) item(parent *uid.ID, kind string, n int) uid.ID {
	x.t.Helper()
	it := &item.Item{LibraryID: x.lib, ParentID: parent, Kind: kind, ParsedTitle: "Dexter"}
	switch kind {
	case item.Season:
		it.SeasonNumber = &n
	case item.Episode:
		it.EpisodeNumber = &n
	}
	seed.Must(x.t, item.New(x.d).Create(it))
	return it.ID
}

func (x *series) add(n int) {
	x.t.Helper()
	se, ok := x.season[n/100]
	if !ok {
		se = x.item(&x.show, item.Season, n/100)
		x.season[n/100] = se
	}
	x.ep[n] = x.item(&se, item.Episode, n%100)
}

// gone gives each episode one file, missing from disk.
func (x *series) gone(ns ...int) {
	x.t.Helper()
	files, at := mediafile.New(x.d), time.Now()
	for _, n := range ns {
		id := x.ep[n]
		f := &mediafile.File{ItemID: &id, Path: "/tv/" + id.String() + ".mkv", FileModifiedAt: at}
		seed.Must(x.t, files.CreateFile(f))
		seed.Must(x.t, files.SetMissing(f, &at))
	}
}

func (x *series) watched(ns ...int) {
	x.t.Helper()
	for _, n := range ns {
		seed.Must(x.t, x.s.WatchStates.Mark(x.who.ID, []uid.ID{x.ep[n]}, true, nil))
	}
}

// run stores a run at episode n, the index seq of its order.
func (x *series) run(n, seq int) {
	x.t.Helper()
	p := &progress.Progress{AccountID: x.who.ID, ContainerID: x.show, Seq: seq, StartedAt: at(0)}
	if n != 0 {
		p.ItemID = new(x.ep[n])
	}
	_, err := progress.Shows(x.d).SaveAt(p, at(0))
	seed.Must(x.t, err)
}

func at(s int) time.Time { return time.Date(2026, 12, 1, 0, 0, s, 0, time.UTC) }

// plays checks a button's state and the episode it plays, 0 for none.
func (x *series) plays(what string, b *watchstate.PlayButton, state string, n int) {
	x.t.Helper()
	if n == 0 {
		if b != nil {
			x.t.Errorf("%s: %+v, want no button", what, b)
		}
		return
	}
	if b == nil || b.State != state || b.EpisodeID != x.ep[n] {
		x.t.Errorf("%s: %+v, want %s at %d (%s)", what, b, state, n, x.ep[n])
	}
}

func (x *series) buttons() service.ShowButtons {
	x.t.Helper()
	all, err := x.s.Progress.Buttons(x.who.ID, []uid.ID{x.show}, item.Audience{})
	seed.Must(x.t, err)
	return all[x.show]
}

// The button of the show and of each season, over every row of the rule's
// table and what a run and missing files do to it.
func TestShowAndSeasonButtons(t *testing.T) {
	const active, none, partly, all = watchstate.ActiveRun, watchstate.NoneWatched, watchstate.PartlyWatched, watchstate.AllWatched
	type want struct {
		state string
		ep    int
	}
	for name, c := range map[string]struct {
		do                    func(x *series)
		show, s1, s2, special want
	}{
		"nothing watched": {func(*series) {}, want{none, 101}, want{none, 101}, want{none, 201}, want{none, 1}},
		"one watched": {func(x *series) { x.watched(101) },
			want{partly, 102}, want{partly, 102}, want{none, 201}, want{none, 1}},
		"a later season started": {func(x *series) { x.watched(201) },
			want{partly, 101}, want{none, 101}, want{partly, 202}, want{none, 1}},
		"a special watched is not the show's": {func(x *series) { x.watched(1) },
			want{none, 101}, want{none, 101}, want{none, 201}, want{all, 1}},
		"all but the special watched": {func(x *series) { x.watched(101, 102, 103, 201, 202) },
			want{all, 101}, want{all, 101}, want{all, 201}, want{none, 1}},
		"a run in a watched show": {func(x *series) { x.watched(101, 102, 103, 201, 202); x.run(201, 3) },
			want{active, 201}, want{all, 101}, want{active, 201}, want{none, 1}},
		"a run past unwatched episodes": {func(x *series) { x.run(102, 1) },
			want{active, 102}, want{active, 102}, want{none, 201}, want{none, 1}},
		"a complete run": {func(x *series) { x.watched(101, 102, 103, 201, 202); x.run(0, progress.Ended) },
			want{all, 101}, want{all, 101}, want{all, 201}, want{none, 1}},
		"a run at a missing episode is at the next": {func(x *series) { x.run(103, 2); x.gone(103, 201) },
			want{active, 202}, want{none, 101}, want{active, 202}, want{none, 1}},
		"a run with nothing left on disk is not active": {func(x *series) { x.run(201, 3); x.gone(201, 202) },
			want{none, 101}, want{none, 101}, want{}, want{none, 1}},
		"a run whose episode left the library goes on from its index": {func(x *series) { x.run(102, 1); seed.Must(x.t, item.New(x.d).Delete(x.ep[102])) },
			want{active, 103}, want{active, 103}, want{none, 201}, want{none, 1}},
		"a missing first episode": {func(x *series) { x.gone(101) },
			want{none, 102}, want{none, 102}, want{none, 201}, want{none, 1}},
		"only missing episodes unwatched": {func(x *series) { x.watched(101, 102, 201, 202); x.gone(103) },
			want{all, 101}, want{all, 101}, want{all, 201}, want{none, 1}},
		"nothing on disk": {func(x *series) { x.gone(1, 101, 102, 103, 201, 202) }, want{}, want{}, want{}, want{}},
	} {
		t.Run(name, func(t *testing.T) {
			x := dexter(t)
			c.do(x)
			b := x.buttons()
			x.plays("show", b.Show, c.show.state, c.show.ep)
			x.plays("season 1", b.Seasons[x.season[1]], c.s1.state, c.s1.ep)
			x.plays("season 2", b.Seasons[x.season[2]], c.s2.state, c.s2.ep)
			x.plays("specials", b.Seasons[x.season[0]], c.special.state, c.special.ep)
		})
	}

	x := newSeries(t, 2, 1)
	x.plays("a show of specials alone", x.buttons().Show, none, 1)
	other := newSeries(t)
	if b := other.buttons(); b.Show != nil || len(b.Seasons) != 0 {
		t.Errorf("a show with no episode: %+v", b)
	}
}

// Each profile's marks and run are its own, and a button is over what the
// audience sees.
func TestButtonsArePerProfile(t *testing.T) {
	x := dexter(t)
	x.watched(101)
	x.run(202, 4)
	b := seed.Adult(t, x.d, "b@example.test")
	all, err := x.s.Progress.Buttons(b.ID, []uid.ID{x.show}, item.Audience{})
	seed.Must(t, err)
	x.plays("another profile", all[x.show].Show, watchstate.NoneWatched, 101)
	all, err = x.s.Progress.Buttons(x.who.ID, []uid.ID{x.show}, item.Audience{Kid: true, AccountID: &b.ID, AllowList: true})
	seed.Must(t, err)
	if all[x.show].Show != nil {
		t.Errorf("a show the audience does not see: %+v", all[x.show].Show)
	}
}

// at checks where the stored run stands, n 0 for complete.
func (x *series) stands(what string, v *service.ProgressView, status string, n, index int) {
	x.t.Helper()
	if v.Status != status || v.Index != index || (v.Row == nil) != (n == 0) || v.Row != nil && v.Row.ItemID != x.ep[n] {
		x.t.Fatalf("%s: %s at %d, row %+v; want %s at %d, episode %d", what, v.Status, v.Index, v.Row, status, index, n)
	}
}

// told is how many progress events of the show its profile heard since the
// last call.
func (x *series) told() int {
	x.t.Helper()
	es, next, _, ok := x.s.Events.Since(x.cursor)
	if !ok {
		x.t.Fatal("cursor lost")
	}
	x.cursor = next
	n := 0
	for _, e := range es {
		if e.Kind != live.Progress {
			continue
		}
		if e.ShowID == nil || *e.ShowID != x.show || len(e.AccountIDs) != 1 || e.AccountIDs[0] != x.who.ID {
			x.t.Fatalf("progress event %+v, want one of the show", e)
		}
		n++
	}
	return n
}

// A run moves to an episode, to a season's or the show's button, or from
// its start, and refuses what its order does not hold.
func TestMoveShow(t *testing.T) {
	x := dexter(t)
	move := func(s int, m service.ShowMove) *service.ProgressView {
		t.Helper()
		v, err := x.s.Progress.MoveShow(x.who.ID, x.show, m, at(s), item.Audience{})
		seed.Must(t, err)
		return v
	}
	x.watched(101, 102, 201)
	x.stands("neither: the show's button", move(10, service.ShowMove{}), service.ProgressNext, 103, 2)
	if x.told() != 1 {
		t.Error("a move is told once")
	}
	v := move(20, service.ShowMove{SeasonID: new(x.season[2])})
	x.stands("a season: its button", v, service.ProgressNext, 202, 4)
	if !v.StartedAt.Equal(at(10)) || v.Count != 5 {
		t.Errorf("the run goes on over five episodes: %+v", v.Progress)
	}
	x.stands("neither, with a run: where it is", move(30, service.ShowMove{}), service.ProgressNext, 202, 4)
	x.stands("an episode, watched or not", move(40, service.ShowMove{EpisodeID: new(x.ep[101])}), service.ProgressNext, 101, 0)
	x.stands("an older move answers the stored run", move(5, service.ShowMove{EpisodeID: new(x.ep[202])}), service.ProgressNext, 101, 0)
	v = move(50, service.ShowMove{SeasonID: new(x.season[2]), Restart: true})
	x.stands("restart a season: its first episode, though watched", v, service.ProgressNext, 201, 3)
	if !v.StartedAt.Equal(at(50)) {
		t.Errorf("restart begins a run: %+v", v.Progress)
	}
	x.stands("restart the show", move(60, service.ShowMove{Restart: true}), service.ProgressNext, 101, 0)

	for what, m := range map[string]service.ShowMove{
		"a special of a show with others": {EpisodeID: new(x.ep[1])}, "a season of those": {SeasonID: new(x.season[0])},
		"a restart there": {SeasonID: new(x.season[0]), Restart: true}, "an episode of no show": {EpisodeID: new(uid.N(9))},
		"a season of no show": {SeasonID: new(uid.N(9))},
	} {
		if _, err := x.s.Progress.MoveShow(x.who.ID, x.show, m, at(70), item.Audience{}); !errors.Is(err, service.ErrNotInOrder) {
			t.Errorf("%s: %v", what, err)
		}
	}
	empty := newSeries(t)
	if _, err := empty.s.Progress.MoveShow(empty.who.ID, empty.show, service.ShowMove{}, at(0), item.Audience{}); !errors.Is(err, service.ErrNotInOrder) {
		t.Errorf("a show with nothing to play: %v", err)
	}
}

// Finishing the run's episode moves it on, watched or not, into the next
// season and past a missing episode; finishing another moves nothing. The
// last one completes the run, which an episode added later does not reopen,
// and the next move begins a new one.
func TestFinishingMovesAShowsRunOn(t *testing.T) {
	x := dexter(t)
	x.watched(101, 102, 103, 201, 202)
	finish := func(s, n int) {
		t.Helper()
		seed.Must(t, x.s.Progress.FinishEpisode(x.who.ID, x.ep[n], at(s)))
	}
	read := func() *service.ProgressView {
		t.Helper()
		v, err := x.s.Progress.Read(progress.Show, x.who.ID, x.show, item.Audience{})
		seed.Must(t, err)
		return v
	}
	finish(1, 101)
	if _, err := x.s.Progress.Read(progress.Show, x.who.ID, x.show, item.Audience{}); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("finishing starts no run: %v", err)
	}
	x.run(102, 1)
	x.told()
	finish(10, 202)
	x.stands("another episode finished", read(), service.ProgressNext, 102, 1)
	if x.told() != 0 {
		t.Error("nothing moved, nothing told")
	}
	finish(20, 102)
	x.stands("the run's episode finished", read(), service.ProgressNext, 103, 2)
	if x.told() != 1 {
		t.Error("a finish that moves the run is told")
	}
	finish(30, 102)
	x.stands("the one before finished again", read(), service.ProgressNext, 103, 2)
	x.gone(201)
	finish(40, 103)
	x.stands("into the next season, past a missing episode", read(), service.ProgressNext, 202, 4)
	finish(50, 202)
	x.stands("the last finished", read(), service.ProgressComplete, 0, 5)
	x.add(203)
	x.add(104)
	x.stands("episodes added since", read(), service.ProgressComplete, 0, 7)
	v, err := x.s.Progress.MoveShow(x.who.ID, x.show, service.ShowMove{EpisodeID: new(x.ep[203])}, at(60), item.Audience{})
	seed.Must(t, err)
	x.stands("moved after completing", v, service.ProgressNext, 203, 6)
	if !v.StartedAt.Equal(at(60)) {
		t.Errorf("a new run: %+v", v.Progress)
	}

	movie := seed.Movie(t, x.d, x.lib, "Heat")
	if err := x.s.Progress.FinishEpisode(x.who.ID, movie.ID, at(70)); err != nil {
		t.Errorf("a movie moves no show's run: %v", err)
	}
}

// The list holds the runs of the shows the audience sees, latest activity
// first.
func TestListShowRuns(t *testing.T) {
	x := dexter(t)
	x.run(102, 1)
	first := x.show
	x.show = x.item(nil, item.Show, 0)
	x.season, x.ep = map[int]uid.ID{}, map[int]uid.ID{}
	x.add(101)
	_, err := x.s.Progress.MoveShow(x.who.ID, x.show, service.ShowMove{}, at(10), item.Audience{})
	seed.Must(t, err)
	got, err := x.s.Progress.List(progress.Show, x.who.ID, item.Audience{})
	seed.Must(t, err)
	if len(got) != 2 || got[0].ContainerID != x.show || got[1].ContainerID != first || got[1].Index != 1 || got[1].Count != 5 {
		t.Fatalf("listed %+v", got)
	}
	got, err = x.s.Progress.List(progress.Show, x.who.ID, item.Audience{Kid: true, AccountID: &x.who.ID, AllowList: true})
	if err != nil || len(got) != 0 {
		t.Fatalf("runs of shows the audience does not see: %+v, %v", got, err)
	}
}
