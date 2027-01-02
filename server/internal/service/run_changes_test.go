package service_test

import (
	"errors"
	"testing"
	"time"

	"github.com/rabbitears-media/server/server/internal/account"
	"github.com/rabbitears-media/server/server/internal/collection"
	"github.com/rabbitears-media/server/server/internal/db"
	"github.com/rabbitears-media/server/server/internal/db/seed"
	"github.com/rabbitears-media/server/server/internal/item"
	"github.com/rabbitears-media/server/server/internal/live"
	"github.com/rabbitears-media/server/server/internal/playlist"
	"github.com/rabbitears-media/server/server/internal/progress"
	"github.com/rabbitears-media/server/server/internal/service"
	"github.com/rabbitears-media/server/server/internal/uid"
	"github.com/rabbitears-media/server/server/internal/watchstate"
)

// report saves a position in episode n: starts is an unwatched one that
// reached MinResumeMs, finishes one that reached the end.
func (x *series) report(n int, starts, finishes bool) {
	x.t.Helper()
	_, err := x.s.WatchStates.Save(x.who.ID, x.ep[n], nil, watchstate.Play{Finished: true}, service.RunChange{Starts: starts, Passes: finishes},
		func(w *watchstate.State) {
			if finishes {
				w.Mark(true, 0)
			} else {
				w.PositionMs += 10_000
			}
		})
	seed.Must(x.t, err)
}

// mark marks the episodes in one batch as of second s, 0 for now.
func (x *series) mark(s int, watched bool, ns ...int) {
	x.t.Helper()
	var ids []uid.ID
	for _, n := range ns {
		ids = append(ids, x.ep[n])
	}
	var as *time.Time
	if s != 0 {
		as = new(at(s))
	}
	seed.Must(x.t, x.s.WatchStates.Mark(x.who.ID, ids, watched, as))
}

func (x *series) read() *service.ProgressView {
	x.t.Helper()
	v, err := x.s.Progress.Read(progress.Show, x.who.ID, x.show, item.Audience{})
	seed.Must(x.t, err)
	return v
}

// none checks that the show has no run.
func (x *series) none(what string) {
	x.t.Helper()
	if v, err := x.s.Progress.Read(progress.Show, x.who.ID, x.show, item.Audience{}); !errors.Is(err, db.ErrNotFound) {
		x.t.Fatalf("%s: %+v %v, want no run", what, v, err)
	}
}

// An unwatched episode played starts its show's run or moves it there, told
// once, and the finish of the same report moves it on. A special outside
// the run starts none.
func TestPlayingStartsAShowsRun(t *testing.T) {
	x := dexter(t)
	x.report(1, true, false)
	x.none("a special")
	x.report(102, false, false)
	x.none("a play that starts nothing")
	x.report(102, true, false)
	x.stands("an unwatched episode", x.read(), service.ProgressResuming, 102, 1)
	if n := x.told(); n != 1 {
		t.Errorf("a start is told %d times", n)
	}
	x.report(102, true, false)
	if x.stands("played on", x.read(), service.ProgressResuming, 102, 1); x.told() != 0 {
		t.Error("the run is there already")
	}
	x.report(202, true, false)
	x.stands("another", x.read(), service.ProgressResuming, 202, 4)
	x.told()
	x.report(103, true, true)
	x.stands("started and finished by one report", x.read(), service.ProgressNext, 201, 3)
	if n := x.told(); n != 1 {
		t.Errorf("a start and finish at once is told %d times", n)
	}

	x.gone(201)
	x.report(202, true, false)
	if p, err := progress.Shows(x.d).Get(x.who.ID, x.show); err != nil || *p.ItemID != x.ep[202] {
		t.Errorf("the next after a missing one: %+v %v, want the run moved to it", p, err)
	}
	x.mark(0, true, 202)
	x.stands("complete", x.read(), service.ProgressComplete, 0, 5)
	x.report(101, true, false)
	x.stands("a new run after a complete one", x.read(), service.ProgressResuming, 101, 0)
}

// A hand mark of the run's episode moves the run past it and everything
// marked with it, though it was watched already; a mark of anything else,
// or as unwatched, moves nothing, and none starts a run.
func TestMarkingMovesAShowsRunOn(t *testing.T) {
	for name, c := range map[string]struct {
		do     func(x *series)
		status string
		n, i   int
		told   int
	}{
		"the current one":               {func(x *series) { x.mark(0, true, 102) }, service.ProgressNext, 103, 2, 1},
		"the current one, watched":      {func(x *series) { x.watched(101, 102, 103, 201, 202); x.reset(); x.mark(0, true, 102) }, service.ProgressNext, 103, 2, 1},
		"one before":                    {func(x *series) { x.mark(0, true, 101) }, service.ProgressNext, 102, 1, 0},
		"all after":                     {func(x *series) { x.mark(0, true, 103, 201, 202) }, service.ProgressNext, 102, 1, 0},
		"its season":                    {func(x *series) { x.mark(0, true, 101, 102, 103) }, service.ProgressNext, 201, 3, 1},
		"another season":                {func(x *series) { x.mark(0, true, 201, 202) }, service.ProgressNext, 102, 1, 0},
		"it and one further on":         {func(x *series) { x.mark(0, true, 201, 102) }, service.ProgressNext, 103, 2, 1},
		"the show":                      {func(x *series) { x.mark(0, true, 1, 101, 102, 103, 201, 202) }, service.ProgressComplete, 0, 5, 1},
		"the show, with no file left":   {func(x *series) { x.gone(101, 102, 103, 201, 202); x.mark(0, true, 101, 102, 103, 201, 202) }, service.ProgressComplete, 0, 5, 1},
		"the next on disk":              {func(x *series) { x.gone(102); x.mark(0, true, 103) }, service.ProgressNext, 201, 3, 1},
		"unwatched":                     {func(x *series) { x.report(102, false, false); x.mark(0, false, 102) }, service.ProgressNext, 102, 1, 0},
		"the show unwatched":            {func(x *series) { x.mark(0, false, 101, 102, 103, 201, 202) }, service.ProgressNext, 102, 1, 0},
		"as of a time before the run's": {func(x *series) { x.mark(5, true, 102) }, service.ProgressNext, 102, 1, 0},
		"as of a time after the run's":  {func(x *series) { x.mark(15, true, 102) }, service.ProgressNext, 103, 2, 1},
		"as of a time before the episode's own change": {func(x *series) { x.mark(30, false, 102); x.mark(20, true, 102) },
			service.ProgressNext, 102, 1, 0},
	} {
		t.Run(name, func(t *testing.T) {
			x := dexter(t)
			x.reset()
			c.do(x)
			x.stands(name, x.read(), c.status, c.n, c.i)
			if n := x.told(); n != c.told {
				t.Errorf("told %d times, want %d", n, c.told)
			}
		})
	}

	x := dexter(t)
	x.mark(0, true, 101)
	x.mark(0, false, 101)
	x.none("marks with no run")
}

// reset puts the run at 102 as of second 10 and forgets what was told.
func (x *series) reset() {
	x.t.Helper()
	_, err := x.d.Exec(`DELETE FROM show_progress`)
	seed.Must(x.t, err)
	_, err = x.s.Progress.MoveShow(x.who.ID, x.show, service.ShowMove{EpisodeID: new(x.ep[102])}, at(10), item.Audience{})
	seed.Must(x.t, err)
	x.told()
}

// A play the server did not stream starts the run of an unwatched episode
// and finishes it, as of its own instant; that of a watched one only
// finishes the current one.
func TestRecordedPlaysMoveRuns(t *testing.T) {
	x := dexter(t)
	play := func(n, s int) {
		t.Helper()
		_, err := x.s.WatchStates.RecordPlay(x.who.ID, x.ep[n], nil, at(s))
		seed.Must(t, err)
	}
	play(102, 10)
	x.stands("an unwatched one", x.read(), service.ProgressNext, 103, 2)
	play(102, 20)
	x.stands("again", x.read(), service.ProgressNext, 103, 2)
	play(103, 15)
	x.stands("the current one", x.read(), service.ProgressNext, 201, 3)
	play(101, 12)
	x.stands("an unwatched one before the run's last move", x.read(), service.ProgressNext, 201, 3)
	x.mark(40, false, 201)
	play(201, 30)
	x.stands("the current one before it was marked", x.read(), service.ProgressNext, 201, 3)
}

// saga is a playlist and a collection of the same three movies, with a run
// of each at the first.
type saga struct {
	*watching
	films []uid.ID
	list  uid.ID
	coll  uid.ID
}

func newSaga(t *testing.T) *saga {
	t.Helper()
	w, a, b := newWatching(t)
	lib := seed.Library(t, w.d, "movies")
	g := &saga{w, []uid.ID{a, b, seed.Movie(t, w.d, lib.ID, "c").ID}, uid.ID{}, uid.ID{}}
	p := &playlist.Playlist{AccountID: w.who, Name: "P", Kind: playlist.Movies}
	w.must(w.s.Playlists.Repo().Create(p, nil))
	c := &collection.Collection{TMDBID: 10, Name: "Saga"}
	w.must(w.s.Collections.Repo().PutTMDB(c))
	g.list, g.coll = p.ID, c.ID
	for _, id := range g.films {
		w.must(w.s.Playlists.Repo().AddEntry(&playlist.Entry{PlaylistID: p.ID, ItemID: new(id)}, nil, nil))
		w.must(w.s.Collections.Repo().SetTMDBMovie(id, &c.ID))
	}
	for kind, id := range map[string]uid.ID{progress.Playlist: g.list, progress.Collection: g.coll} {
		_, _, err := w.s.Progress.Move(kind, w.who, id, service.ProgressMove{ItemID: a}, at(0), item.Audience{})
		w.must(err)
	}
	w.cursor = w.s.Events.Cursor()
	return g
}

// at checks the films the two runs are at, len(films) for complete.
func (g *saga) at(what string, list, coll int) {
	g.t.Helper()
	for kind, c := range map[string]struct {
		id uid.ID
		i  int
	}{progress.Playlist: {g.list, list}, progress.Collection: {g.coll, coll}} {
		v, err := g.s.Progress.Read(kind, g.who, c.id, item.Audience{})
		g.must(err)
		if v.Index != c.i {
			g.t.Fatalf("%s: the %s is at %d, want %d", what, kind, v.Index, c.i)
		}
	}
}

// moved is how many progress events each container's clients heard.
func (g *saga) moved() (list, coll int) {
	g.t.Helper()
	es, next, _, _ := g.s.Events.Since(g.cursor)
	g.cursor = next
	for _, e := range es {
		switch {
		case e.Kind != live.Progress:
		case e.PlaylistID != nil && *e.PlaylistID == g.list:
			list++
		case e.CollectionID != nil && *e.CollectionID == g.coll:
			coll++
		}
	}
	return list, coll
}

// A finish moves every run at the item on, wherever it was played, and a
// mark does too; the run it was played in keeps its anchor, which up next
// follows.
func TestFinishesAndMarksMovePlaylistsAndCollectionsOn(t *testing.T) {
	g := newSaga(t)
	finish := func(i int, play watchstate.Play) {
		t.Helper()
		play.Finished = true
		_, err := g.s.WatchStates.Save(g.who, g.films[i], nil, play, service.RunChange{Starts: true, Passes: true}, func(w *watchstate.State) { w.PlayCount++ })
		g.must(err)
	}
	finish(2, watchstate.Play{})
	g.at("another film", 0, 0)
	if l, c := g.moved(); l != 0 || c != 0 {
		t.Errorf("nothing moved, told %d, %d", l, c)
	}
	finish(0, watchstate.Play{PlaylistID: &g.list})
	g.at("played in the playlist", 1, 1)
	if l, c := g.moved(); l != 1 || c != 1 {
		t.Errorf("both moved, told %d, %d", l, c)
	}
	row, _, ok, anchored, err := g.s.Progress.Next(progress.Playlist, g.who, g.list, g.films[0], item.Audience{})
	if err != nil || !ok || !anchored || row.ItemID != g.films[1] {
		t.Errorf("up next of the film that ended: %+v %v %v %v", row, ok, anchored, err)
	}
	g.must(g.s.WatchStates.Mark(g.who, []uid.ID{g.films[1]}, true, new(at(5))))
	g.at("marked as of before the runs got there", 1, 1)
	g.must(g.s.WatchStates.Mark(g.who, []uid.ID{g.films[1]}, true, nil))
	g.at("marked now", 2, 2)
	finish(2, watchstate.Play{})
	g.at("the last, played elsewhere", 3, 3)

	g = newSaga(t)
	g.must(g.s.WatchStates.Mark(g.who, g.films, true, nil))
	g.at("the whole container marked", 3, 3)
	if l, c := g.moved(); l != 1 || c != 1 {
		t.Errorf("both ended, told %d, %d", l, c)
	}

	for _, again := range []bool{false, true} {
		g = newSaga(t)
		finish(1, watchstate.Play{PlaylistID: &g.list})
		want := 2
		if again {
			time.Sleep(2 * time.Millisecond)
			_, _, err := g.s.Progress.Move(progress.Playlist, g.who, g.list, service.ProgressMove{ItemID: g.films[0], Restart: true}, db.Now(), item.Audience{})
			g.must(err)
			want = 1
		}
		g.must(g.s.WatchStates.Mark(g.who, g.films[:1], true, nil))
		g.at("past one finished there in this run alone", want, 1)
	}
}

// A run that cannot move takes the watch state's change down with it, and
// nothing is told.
func TestAWatchStateAndItsRunsCommitTogether(t *testing.T) {
	x := dexter(t)
	x.reset()
	_, err := x.d.Exec(`CREATE TRIGGER no BEFORE UPDATE ON show_progress BEGIN SELECT RAISE(ABORT, 'no'); END`)
	seed.Must(t, err)
	if err := x.s.WatchStates.Mark(x.who.ID, []uid.ID{x.ep[102]}, true, nil); err == nil {
		t.Fatal("the mark is saved without its run")
	}
	if _, err := x.s.WatchStates.Repo().Get(x.who.ID, x.ep[102]); !errors.Is(err, db.ErrNotFound) {
		t.Errorf("the mark stays: %v", err)
	}
	if _, next, _, _ := x.s.Events.Since(x.cursor); next != x.cursor {
		t.Error("told of what did not commit")
	}
}

// Episodes a scan adds after the last one a profile has watched, in the
// order its run passes them, put the show in a run at its first unwatched
// one, unless the profile has a run going.
func TestAddedEpisodesStartAShowsRun(t *testing.T) {
	for name, c := range map[string]struct {
		has, watched []int
		do           func(x *series)
		adds         []int
		n, i         int // 0 for no run
		told         int
	}{
		"after the last, all marked in bulk": {has: []int{101, 102, 103}, watched: []int{101, 102, 103}, adds: []int{104}, n: 104, i: 3, told: 1},
		"a season at once":                   {has: []int{101}, watched: []int{101}, adds: []int{202, 201}, n: 201, i: 1, told: 1},
		"one skipped before":                 {has: []int{101, 102, 103}, watched: []int{101, 103}, adds: []int{201}, n: 102, i: 1, told: 1},
		"the one skipped is missing":         {has: []int{101, 102, 103}, watched: []int{101, 103}, do: func(x *series) { x.gone(102) }, adds: []int{201}, n: 201, i: 3, told: 1},
		"before the last watched":            {has: []int{101, 103}, watched: []int{101, 103}, adds: []int{102}},
		"nothing watched":                    {has: []int{101}, adds: []int{102}},
		"a special":                          {has: []int{101}, watched: []int{101}, adds: []int{1}},
		"only a special watched":             {has: []int{1, 101}, watched: []int{1}, adds: []int{102}},
		"a special of a show of them":        {has: []int{1}, watched: []int{1}, adds: []int{2}, n: 2, i: 1, told: 1},
		"a run going": {has: []int{101, 102, 103}, watched: []int{101, 102}, do: func(x *series) { x.run(102, 1) },
			adds: []int{104}, n: 102, i: 1},
		"a complete run": {has: []int{101, 102}, watched: []int{101, 102}, do: func(x *series) { x.run(0, progress.Ended) },
			adds: []int{103}, n: 103, i: 2, told: 1},
		"a dismissed run": {has: []int{101, 102}, watched: []int{101, 102},
			do: func(x *series) {
				x.run(102, 1)
				seed.Must(x.t, x.s.Progress.Delete(progress.Show, x.who.ID, x.show, db.Now()))
			},
			adds: []int{103}, n: 103, i: 2, told: 1},
	} {
		t.Run(name, func(t *testing.T) {
			x := newSeries(t, c.has...)
			x.watched(c.watched...)
			if c.do != nil {
				c.do(x)
			}
			x.told()
			var ids []uid.ID
			for _, n := range c.adds {
				x.add(n)
				ids = append(ids, x.ep[n])
			}
			seed.Must(t, x.s.Progress.EpisodesAdded(ids))
			if n := x.told(); n != c.told {
				t.Errorf("told %d times, want %d", n, c.told)
			}
			if c.n == 0 {
				x.none(name)
				return
			}
			x.stands(name, x.read(), service.ProgressNext, c.n, c.i)
		})
	}
}

// Each profile that watched some of the show and may see it gets a run of
// its own.
func TestAddedEpisodesAreForThoseWatching(t *testing.T) {
	x := newSeries(t, 101)
	x.watched(101)
	other := seed.Adult(t, x.d, "b@example.test")
	kid := &account.Account{Kind: account.Kid, Name: "k", HouseholdID: new(seed.Household(t, x.d, x.who.ID).ID), FilterMode: account.FilterAllowList}
	seed.Must(t, x.s.Accounts.Repo().Create(kid, nil))
	seed.Must(t, x.s.WatchStates.Mark(kid.ID, []uid.ID{x.ep[101]}, true, nil))
	x.add(102)
	seed.Must(t, x.s.Progress.EpisodesAdded([]uid.ID{x.ep[102]}))
	x.stands("the one watching", x.read(), service.ProgressNext, 102, 1)
	for what, id := range map[string]uid.ID{"one who never did": other.ID, "a kid who may no longer see it": kid.ID} {
		if _, err := progress.Shows(x.d).Get(id, x.show); !errors.Is(err, db.ErrNotFound) {
			t.Errorf("%s: %v, want no run", what, err)
		}
	}
}
