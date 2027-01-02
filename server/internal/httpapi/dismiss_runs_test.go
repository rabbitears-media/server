package httpapi_test

import (
	"fmt"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/rabbitears-media/server/server/api"
	"github.com/rabbitears-media/server/server/internal/uid"
)

// kinds are the events a dismiss tells.
const kinds = "&kinds=progress&kinds=watch_state"

// dismissing is a profile's view of the runs Dismiss ends.
type dismissing struct {
	e       *env
	profile uid.ID
	token   string
}

func (e *env) dismissing(profile uid.ID, token string) dismissing {
	return dismissing{e, profile, token}
}

func (d dismissing) me() string { return "/profiles/" + itoa(d.profile) }

func (d dismissing) state(item uid.ID) string { return d.me() + "/watch-state/" + itoa(item) }

// runPath is the path of the profile's run of a container of the kind.
func (d dismissing) runPath(kind string, id uid.ID) string {
	switch kind {
	case "show":
		return runPath(d.profile, id)
	case "playlist":
		return d.me() + "/playlists/" + itoa(id) + "/progress"
	}
	return d.me() + "/collections/" + itoa(id) + "/progress"
}

// run puts the profile's run of a container at the item, as of at when set.
func (d dismissing) run(kind string, id, item uid.ID, index int, at *time.Time) {
	d.e.t.Helper()
	body := map[string]any{"index": index, "itemId": item}
	if kind == "show" {
		body = map[string]any{"episodeId": item}
	}
	if at != nil {
		body["at"] = at
	}
	d.e.expect(200, "PUT", d.runPath(kind, id), d.token, body, nil)
}

func (d dismissing) hasRun(kind string, id uid.ID) bool {
	d.e.t.Helper()
	code, _ := d.e.do("GET", d.runPath(kind, id), d.token, nil, nil)
	if code != 200 && code != 404 {
		d.e.t.Fatalf("GET %s %s: %d", kind, id, code)
	}
	return code == 200
}

// runs checks which of the named runs exist: each "kind:id" is present, or
// absent when the test expects it gone.
func (d dismissing) runs(what string, present bool, of map[string]uid.ID) {
	d.e.t.Helper()
	for name, id := range of {
		kind, _, _ := cutName(name)
		if got := d.hasRun(kind, id); got != present {
			d.e.t.Errorf("%s: run %s exists %v, want %v", what, name, got, present)
		}
	}
}

func cutName(name string) (kind, rest string, ok bool) {
	for i := range name {
		if name[i] == ':' {
			return name[:i], name[i+1:], true
		}
	}
	return name, "", false
}

// position sets where the profile resumes the item, as of at when set. It
// is set before a run starts at the item, so a mark by hand never moves it.
func (d dismissing) position(item uid.ID, watched bool, ms int64, at *time.Time) {
	d.e.t.Helper()
	body := map[string]any{"watched": watched, "positionMs": ms}
	if at != nil {
		body["at"] = at
	}
	d.e.expect(200, "PUT", d.state(item), d.token, body, nil)
}

func (d dismissing) get(item uid.ID) api.WatchState {
	d.e.t.Helper()
	var w api.WatchState
	d.e.expect(200, "GET", d.state(item), d.token, nil, &w)
	return w
}

// dismiss asks for a dismiss with the query and answers the code.
func (d dismissing) dismiss(item uid.ID, query string) int {
	d.e.t.Helper()
	code, _ := d.e.do("DELETE", d.state(item)+"/position"+query, d.token, nil, nil)
	return code
}

func (d dismissing) end(kind string, id uid.ID, query string) int {
	d.e.t.Helper()
	code, _ := d.e.do("DELETE", d.runPath(kind, id)+query, d.token, nil, nil)
	return code
}

func when(t time.Time) string { return "at=" + url.QueryEscape(t.Format(time.RFC3339Nano)) }

// told is what a poll heard, each as its kind and the id it names.
func told(evs []api.Event) []string {
	out := []string{}
	for _, ev := range evs {
		id := uid.ID{}
		for _, p := range []*uid.ID{ev.ShowId, ev.PlaylistId, ev.CollectionId, ev.ItemId} {
			if p != nil {
				id = *p
			}
		}
		out = append(out, fmt.Sprintf("%s %s", ev.Kind, id))
	}
	slices.Sort(out)
	return out
}

func (e *env) playlistOf(kind, name string, items ...uid.ID) uid.ID {
	e.t.Helper()
	base := "/profiles/" + itoa(e.plain.account.ID) + "/playlists"
	var pl api.Playlist
	e.expect(201, "POST", base, e.plain.token, map[string]any{"name": name, "kind": kind}, &pl)
	for _, it := range items {
		e.expect(201, "POST", base+"/"+itoa(pl.Id)+"/entries", e.plain.token, map[string]any{"itemId": it}, nil)
	}
	return pl.Id
}

// With endRuns, a dismiss ends every run of the profile at the item, of a
// show, a playlist and a collection, and only those: not a run at another
// item, not another profile's, and not the watched mark, play count or last
// play. Without it, a dismiss is what it was. Each change is told to the
// profile alone.
func TestDismissEndsTheRunsAtTheItem(t *testing.T) {
	e := newEnv(t)
	e.quiet()
	show, eps := e.serial(e.library("tv"), "Dexter", "TV-MA")
	films := e.films("Alpha", "Bravo", "Charlie")
	a, b := films[0], films[1]
	c := e.tmdbCollection(10, "Saga", films...)
	binge, rewatch := e.playlistOf("tv", "Binge", eps[0], eps[1]), e.playlistOf("tv", "Rewatch", eps[1], eps[0])
	marathon, elsewhere := e.moviePlaylist("Marathon", a, b), e.moviePlaylist("Elsewhere", b, a)
	mine, theirs := e.dismissing(e.plain.account.ID, e.plain.token), e.dismissing(e.admin.account.ID, e.admin.token)

	for _, who := range []dismissing{mine, theirs} {
		who.position(eps[0], true, 30_000, nil)
		who.position(a, true, 20_000, nil)
	}
	mine.position(b, false, 10_000, nil)
	before, beforeA := mine.get(eps[0]), mine.get(a)
	time.Sleep(2 * time.Millisecond)
	mine.run("show", show, eps[0], 0, nil)
	mine.run("playlist", binge, eps[0], 0, nil)
	mine.run("playlist", rewatch, eps[0], 1, nil)
	mine.run("playlist", marathon, a, 0, nil)
	mine.run("playlist", elsewhere, b, 0, nil)
	mine.run("collection", c, a, 0, nil)
	theirs.run("show", show, eps[0], 0, nil)
	theirs.run("collection", c, a, 0, nil)
	theirEps, theirA := theirs.get(eps[0]), theirs.get(a)
	all := map[string]uid.ID{"show:": show, "playlist:binge": binge, "playlist:rewatch": rewatch, "playlist:marathon": marathon,
		"playlist:elsewhere": elsewhere, "collection:": c}

	// Off by default: the run at the item stays, and so does every other.
	cursor := e.cursor(mine.token)
	if code := mine.dismiss(b, ""); code != 204 {
		t.Fatalf("a plain dismiss: %d", code)
	}
	if code := mine.dismiss(b, "?endRuns=false"); code != 204 {
		t.Fatalf("endRuns false: %d", code)
	}
	mine.runs("without endRuns", true, all)
	if w := mine.get(b); w.PositionMs != 0 {
		t.Fatalf("a plain dismiss clears the position: %+v", w)
	}
	e.heard(mine.token, &cursor, kinds)

	// An episode current in a show and two playlists.
	theirCursor := e.cursor(theirs.token)
	if code := mine.dismiss(eps[0], "?endRuns=true"); code != 204 {
		t.Fatalf("dismiss: %d", code)
	}
	mine.runs("at the episode", false, map[string]uid.ID{"show:": show, "playlist:binge": binge, "playlist:rewatch": rewatch})
	mine.runs("elsewhere", true, map[string]uid.ID{"playlist:marathon": marathon, "playlist:elsewhere": elsewhere, "collection:": c})
	w := mine.get(eps[0])
	if w.PositionMs != 0 || w.Watched != before.Watched || w.PlayCount != before.PlayCount || !w.LastPlayedAt.Equal(*before.LastPlayedAt) {
		t.Fatalf("the position only: %+v, was %+v", w, before)
	}
	want := []string{fmt.Sprintf("progress %s", show), fmt.Sprintf("progress %s", binge), fmt.Sprintf("progress %s", rewatch),
		fmt.Sprintf("watch_state %s", eps[0])}
	slices.Sort(want)
	if got := told(e.heard(mine.token, &cursor, kinds)); !slices.Equal(got, want) {
		t.Fatalf("told %v, want %v", got, want)
	}
	if got := e.heard(theirs.token, &theirCursor, kinds); len(got) != 0 {
		t.Fatalf("told to another profile: %+v", got)
	}

	// A movie current in a playlist and a collection.
	if code := mine.dismiss(a, "?endRuns=true"); code != 204 {
		t.Fatalf("dismiss: %d", code)
	}
	mine.runs("at the movie", false, map[string]uid.ID{"playlist:marathon": marathon, "collection:": c})
	mine.runs("at another item", true, map[string]uid.ID{"playlist:elsewhere": elsewhere})
	if w := mine.get(a); w.PositionMs != 0 || !w.Watched || w.PlayCount != beforeA.PlayCount || !w.LastPlayedAt.Equal(*beforeA.LastPlayedAt) {
		t.Fatalf("the position only: %+v, was %+v", w, beforeA)
	}
	want = []string{fmt.Sprintf("progress %s", c), fmt.Sprintf("progress %s", marathon), fmt.Sprintf("watch_state %s", a)}
	slices.Sort(want)
	if got := told(e.heard(mine.token, &cursor, kinds)); !slices.Equal(got, want) {
		t.Fatalf("told %v, want %v", got, want)
	}

	// Another profile's runs and positions stay.
	theirs.runs("another profile's", true, map[string]uid.ID{"show:": show, "collection:": c})
	if w := theirs.get(eps[0]); w.PositionMs != theirEps.PositionMs {
		t.Fatalf("another profile's position: %+v", w)
	}
	if w := theirs.get(a); w.PositionMs != theirA.PositionMs {
		t.Fatalf("another profile's position: %+v", w)
	}
}

// It needs no resume position and no watch state: a Next up item has neither,
// and ends its run; an item in progress that no run is at only loses its
// position; an item with neither a state nor a run is still a 204, where a
// plain dismiss of it is not found.
func TestDismissEndRunsWithoutPositionOrState(t *testing.T) {
	e := newEnv(t)
	show, eps := e.serial(e.library("tv"), "Dexter", "TV-MA")
	films := e.films("Alpha", "Bravo", "Charlie")
	pl := e.moviePlaylist("Marathon", films...)
	mine := e.dismissing(e.plain.account.ID, e.plain.token)

	mine.run("show", show, eps[1], 0, nil)
	mine.run("playlist", pl, films[0], 0, nil)
	if code := mine.dismiss(eps[1], ""); code != 404 {
		t.Fatalf("a plain dismiss of an item with no state: %d", code)
	}
	mine.runs("after it", true, map[string]uid.ID{"show:": show, "playlist:": pl})

	if code := mine.dismiss(eps[1], "?endRuns=true"); code != 204 {
		t.Fatalf("a Next up item with no watch state: %d", code)
	}
	mine.runs("the show's", false, map[string]uid.ID{"show:": show})
	mine.runs("the playlist's", true, map[string]uid.ID{"playlist:": pl})
	e.expect(404, "GET", mine.state(eps[1]), mine.token, nil, nil)

	// A state at the start, and one in progress that no run is at.
	mine.position(films[0], true, 0, nil)
	mine.position(films[2], false, 50_000, nil)
	// Marking it watched moved the run on.
	mine.run("playlist", pl, films[0], 0, nil)
	if code := mine.dismiss(films[0], "?endRuns=true"); code != 204 {
		t.Fatalf("a watched item with no position: %d", code)
	}
	mine.runs("the playlist's", false, map[string]uid.ID{"playlist:": pl})
	if w := mine.get(films[0]); !w.Watched || w.PositionMs != 0 {
		t.Fatalf("a mark stays: %+v", w)
	}
	mine.run("playlist", pl, films[1], 1, nil)
	if code := mine.dismiss(films[2], "?endRuns=true"); code != 204 {
		t.Fatalf("an item in progress no run is at: %d", code)
	}
	if w := mine.get(films[2]); w.PositionMs != 0 {
		t.Fatalf("its position clears: %+v", w)
	}
	mine.runs("at another item", true, map[string]uid.ID{"playlist:": pl})

	if code := mine.dismiss(eps[3], "?endRuns=true"); code != 204 {
		t.Fatalf("no state and no run: %d", code)
	}
	e.expect(404, "GET", mine.state(eps[3]), mine.token, nil, nil)
	e.expect(404, "DELETE", mine.state(uid.New())+"/position?endRuns=true", mine.token, nil, nil)
}

// A dismiss is of an instant: a run or a state that changed later stays,
// each judged on its own, and the answer is still 204.
func TestDismissEndRunsOrdersByInstant(t *testing.T) {
	e := newEnv(t)
	show, eps := e.serial(e.library("tv"), "Dexter", "TV-MA")
	films := e.films("Alpha", "Bravo")
	pl := e.moviePlaylist("Marathon", films...)
	mine := e.dismissing(e.plain.account.ID, e.plain.token)
	t0 := time.Now().UTC().Add(-time.Hour)
	t1, t2 := t0.Add(10*time.Minute), t0.Add(20*time.Minute)

	// The state is older than the dismiss and the run newer.
	mine.position(eps[0], false, 30_000, &t0)
	mine.run("show", show, eps[0], 0, &t2)
	if code := mine.dismiss(eps[0], "?endRuns=true&"+when(t1)); code != 204 {
		t.Fatalf("dismiss: %d", code)
	}
	mine.runs("a newer run", true, map[string]uid.ID{"show:": show})
	if w := mine.get(eps[0]); w.PositionMs != 0 {
		t.Fatalf("an older state is cleared: %+v", w)
	}

	// The run is older and the state newer.
	mine.position(films[0], false, 30_000, &t2)
	mine.run("playlist", pl, films[0], 0, &t0)
	if code := mine.dismiss(films[0], "?endRuns=true&"+when(t1)); code != 204 {
		t.Fatalf("dismiss: %d", code)
	}
	mine.runs("an older run", false, map[string]uid.ID{"playlist:": pl})
	if w := mine.get(films[0]); w.PositionMs != 30_000 {
		t.Fatalf("a newer state stays: %+v", w)
	}

	// Both newer: nothing changes.
	mine.run("playlist", pl, films[0], 0, &t2)
	if code := mine.dismiss(films[0], "?endRuns=true&"+when(t0)); code != 204 {
		t.Fatalf("dismiss: %d", code)
	}
	mine.runs("newer", true, map[string]uid.ID{"playlist:": pl})
	if w := mine.get(films[0]); w.PositionMs != 30_000 {
		t.Fatalf("a newer state stays: %+v", w)
	}

	// The instant of the run itself still ends it.
	if code := mine.dismiss(films[0], "?endRuns=true&"+when(t2)); code != 204 {
		t.Fatalf("dismiss: %d", code)
	}
	mine.runs("at its instant", false, map[string]uid.ID{"playlist:": pl})
}

// A kid's dismiss ends the kid's runs over what the kid may see: a title
// the kid may not see is not found, and a run whose current item the kid
// does not see is not at it for the kid.
func TestDismissEndRunsForAKid(t *testing.T) {
	e := newEnv(t)
	tv := e.library("tv")
	cartoon, eps := e.serial(tv, "Cartoon", "TV-Y")
	_, dramaEps := e.serial(tv, "Drama", "TV-MA")
	movies := e.library("movies")
	f := []uid.ID{e.film(movies, "One", "2001-05-01", "G"), e.film(movies, "Two", "2003-05-01", "R"), e.film(movies, "Three", "2005-05-01", "G")}
	for _, m := range f {
		e.file(m, filmMs)
	}
	c := e.tmdbCollection(10, "Saga", f...)
	k := e.kid(e.plain, "Kid")
	kid := e.dismissing(k.Id, e.kidDevice(e.plain, k.Id))
	mine := e.dismissing(e.plain.account.ID, e.plain.token)

	// The kid's run skips the film it may not see, so it is at the third.
	e.expect(200, "PUT", kid.runPath("collection", c), kid.token, map[string]any{"index": 0, "itemId": f[0], "skip": true}, nil)
	mine.run("collection", c, f[1], 1, nil)
	kid.run("show", cartoon, eps[1], 0, nil)
	mine.run("show", cartoon, eps[1], 0, nil)

	if code := kid.dismiss(f[1], "?endRuns=true"); code != 404 {
		t.Fatalf("a film over the kid's ceiling: %d", code)
	}
	if code := kid.dismiss(dramaEps[0], "?endRuns=true"); code != 404 {
		t.Fatalf("an episode over the kid's ceiling: %d", code)
	}
	kid.runs("after the refusals", true, map[string]uid.ID{"collection:": c, "show:": cartoon})

	if code := kid.dismiss(f[2], "?endRuns=true"); code != 204 {
		t.Fatalf("the kid's current film: %d", code)
	}
	kid.runs("the kid's collection", false, map[string]uid.ID{"collection:": c})
	kid.runs("the kid's show", true, map[string]uid.ID{"show:": cartoon})
	mine.runs("the adult's", true, map[string]uid.ID{"collection:": c, "show:": cartoon})

	if code := kid.dismiss(eps[1], "?endRuns=true"); code != 204 {
		t.Fatalf("the kid's episode: %d", code)
	}
	kid.runs("the kid's show", false, map[string]uid.ID{"show:": cartoon})
	mine.runs("the adult's", true, map[string]uid.ID{"show:": cartoon})

	// The adult's run is at a film the kid never sees; only the adult ends it.
	if code := mine.dismiss(f[1], "?endRuns=true"); code != 204 {
		t.Fatalf("the adult: %d", code)
	}
	mine.runs("the adult's", false, map[string]uid.ID{"collection:": c})
}

// The videos of a YouTube playlist are runs' current items as any
// item is.
func TestDismissEndRunsInYouTubePlaylists(t *testing.T) {
	e := newEnv(t)
	tb := e.youtubeLibrary()
	mine := e.dismissing(e.plain.account.ID, e.plain.token)
	pl, path := e.youtubePlaylist(e.plain, "Workshop")
	other, otherPath := e.youtubePlaylist(e.plain, "Later")
	for _, p := range []string{path, otherPath} {
		e.expect(201, "POST", p+"/entries", mine.token, map[string]any{"itemId": tb.newer}, nil)
		e.expect(201, "POST", p+"/entries", mine.token, map[string]any{"itemId": tb.older}, nil)
	}
	mine.position(tb.newer, false, 60_000, nil)
	time.Sleep(2 * time.Millisecond)
	mine.run("playlist", pl.Id, tb.newer, 0, nil)
	mine.run("playlist", other.Id, tb.older, 1, nil)

	if code := mine.dismiss(tb.newer, "?endRuns=true"); code != 204 {
		t.Fatalf("dismiss: %d", code)
	}
	mine.runs("at the video", false, map[string]uid.ID{"playlist:": pl.Id})
	mine.runs("at the other", true, map[string]uid.ID{"playlist:": other.Id})
	if w := mine.get(tb.newer); w.PositionMs != 0 {
		t.Fatalf("the video's position: %+v", w)
	}
	if code := mine.dismiss(tb.older, "?endRuns=true"); code != 204 {
		t.Fatalf("dismiss: %d", code)
	}
	mine.runs("at the other", false, map[string]uid.ID{"playlist:": other.Id})

	// Ending a playlist's run by its own call clears the video it was at.
	mine.position(tb.older, false, 30_000, nil)
	time.Sleep(2 * time.Millisecond)
	mine.run("playlist", pl.Id, tb.older, 1, nil)
	if code := mine.end("playlist", pl.Id, "?clearPosition=true"); code != 204 {
		t.Fatalf("end: %d", code)
	}
	if w := mine.get(tb.older); w.PositionMs != 0 {
		t.Fatalf("the video's position: %+v", w)
	}
}

// A dismiss commits whole or not at all: a failure in clearing the
// position leaves every run it would have ended.
func TestDismissEndRunsIsAtomic(t *testing.T) {
	e := newEnv(t)
	e.quiet()
	show, eps := e.serial(e.library("tv"), "Dexter", "TV-MA")
	pl := e.playlistOf("tv", "Binge", eps[0])
	mine := e.dismissing(e.plain.account.ID, e.plain.token)
	mine.position(eps[0], false, 30_000, nil)
	time.Sleep(2 * time.Millisecond)
	mine.run("show", show, eps[0], 0, nil)
	mine.run("playlist", pl, eps[0], 0, nil)

	if _, err := e.db.Exec(`CREATE TRIGGER refuse_dismiss BEFORE UPDATE ON watch_state BEGIN SELECT RAISE(ABORT, 'refused'); END`); err != nil {
		t.Fatal(err)
	}
	cursor := e.cursor(mine.token)
	if code := mine.dismiss(eps[0], "?endRuns=true"); code != 500 {
		t.Fatalf("a failed dismiss: %d", code)
	}
	mine.runs("after the failure", true, map[string]uid.ID{"show:": show, "playlist:": pl})
	if got := e.heard(mine.token, &cursor, kinds); len(got) != 0 {
		t.Fatalf("told of what did not commit: %+v", got)
	}
	if _, err := e.db.Exec(`DROP TRIGGER refuse_dismiss`); err != nil {
		t.Fatal(err)
	}
	if code := mine.dismiss(eps[0], "?endRuns=true"); code != 204 {
		t.Fatalf("dismiss: %d", code)
	}
	mine.runs("after it", false, map[string]uid.ID{"show:": show, "playlist:": pl})
}

// With clearPosition, ending a run of a show, playlist or collection also
// clears the resume position of the item it was at, and nothing else: a
// run that is not ended, or one never stored, clears no one's position.
func TestEndingARunClearsItsPosition(t *testing.T) {
	e := newEnv(t)
	show, eps := e.serial(e.library("tv"), "Dexter", "TV-MA")
	films := e.films("Alpha", "Bravo")
	pl := e.moviePlaylist("Marathon", films...)
	c := e.tmdbCollection(10, "Saga", films...)
	mine := e.dismissing(e.plain.account.ID, e.plain.token)
	theirs := e.dismissing(e.admin.account.ID, e.admin.token)

	mine.position(eps[1], true, 30_000, nil)
	mine.position(films[0], false, 20_000, nil)
	mine.position(films[1], false, 10_000, nil)
	theirs.position(eps[1], false, 40_000, nil)
	before := mine.get(eps[1])
	time.Sleep(2 * time.Millisecond)
	for _, who := range []dismissing{mine, theirs} {
		who.run("show", show, eps[1], 0, nil)
	}
	mine.run("playlist", pl, films[0], 0, nil)
	mine.run("collection", c, films[1], 1, nil)

	t.Run("not asked", func(t *testing.T) {
		if code := mine.end("collection", c, ""); code != 204 {
			t.Fatalf("end: %d", code)
		}
		if code := mine.end("collection", c, ""); code != 404 {
			t.Fatalf("end again: %d", code)
		}
		if w := mine.get(films[1]); w.PositionMs != 10_000 {
			t.Fatalf("a plain end keeps the position: %+v", w)
		}
	})
	t.Run("asked", func(t *testing.T) {
		cursor := e.cursor(mine.token)
		for _, c := range []struct {
			kind string
			id   uid.ID
			item uid.ID
		}{{"playlist", pl, films[0]}, {"show", show, eps[1]}} {
			if code := mine.end(c.kind, c.id, "?clearPosition=true"); code != 204 {
				t.Fatalf("end %s: %d", c.kind, code)
			}
			if mine.hasRun(c.kind, c.id) {
				t.Fatalf("%s run stays", c.kind)
			}
			if w := mine.get(c.item); w.PositionMs != 0 {
				t.Fatalf("%s: the position stays: %+v", c.kind, w)
			}
		}
		if w := mine.get(eps[1]); w.Watched != before.Watched || w.PlayCount != before.PlayCount || !w.LastPlayedAt.Equal(*before.LastPlayedAt) {
			t.Fatalf("the mark stays: %+v, was %+v", w, before)
		}
		want := []string{"progress " + itoa(pl), "progress " + itoa(show), "watch_state " + itoa(films[0]), "watch_state " + itoa(eps[1])}
		slices.Sort(want)
		if got := told(e.heard(mine.token, &cursor, kinds)); !slices.Equal(got, want) {
			t.Fatalf("told %v, want %v", got, want)
		}
		if code := mine.end("show", show, "?clearPosition=true"); code != 404 {
			t.Fatalf("end again: %d", code)
		}
		if !theirs.hasRun("show", show) {
			t.Fatal("another profile's run stays")
		}
		if w := theirs.get(eps[1]); w.PositionMs != 40_000 {
			t.Fatalf("another profile's position: %+v", w)
		}
	})
	t.Run("older", func(t *testing.T) {
		t0 := time.Now().UTC().Add(-time.Hour)
		mine.position(films[0], false, 20_000, nil)
		mine.run("playlist", pl, films[0], 0, nil)
		if code := mine.end("playlist", pl, "?clearPosition=true&"+when(t0)); code != 204 {
			t.Fatalf("end: %d", code)
		}
		if !mine.hasRun("playlist", pl) {
			t.Fatal("a newer run stays")
		}
		if w := mine.get(films[0]); w.PositionMs != 20_000 {
			t.Fatalf("its position stays with it: %+v", w)
		}
	})
	t.Run("no playlist", func(t *testing.T) {
		if code := mine.end("playlist", uid.New(), "?clearPosition=true"); code != 404 {
			t.Fatalf("a playlist not found: %d", code)
		}
	})
}

// Queued offline, the calls replay with their query, as of the instants
// they carry, and replaying one again is harmless.
func TestDismissEndRunsReplays(t *testing.T) {
	e := newEnv(t)
	show, eps := e.serial(e.library("tv"), "Dexter", "TV-MA")
	films := e.films("Alpha", "Bravo")
	c := e.tmdbCollection(10, "Saga", films...)
	me := e.plain.account.ID
	mine := e.dismissing(me, e.plain.token)
	mine.position(eps[0], false, 30_000, nil)
	mine.position(films[0], false, 20_000, nil)
	time.Sleep(2 * time.Millisecond)
	mine.run("show", show, eps[0], 0, nil)
	mine.run("collection", c, films[0], 0, nil)
	now := time.Now().UTC()

	e.accepted(e.plain, action("dismissWatchState", "DELETE", mine.state(eps[0])+"/position?endRuns=true&"+when(now), me, nil))
	mine.runs("replayed dismiss", false, map[string]uid.ID{"show:": show})
	if w := mine.get(eps[0]); w.PositionMs != 0 {
		t.Fatalf("replayed dismiss: %+v", w)
	}
	// Again, as a new action, and with the run started later.
	e.accepted(e.plain, action("dismissWatchState", "DELETE", mine.state(eps[0])+"/position?endRuns=true&"+when(now), me, nil))
	mine.run("show", show, eps[0], 0, nil)
	e.accepted(e.plain, action("dismissWatchState", "DELETE", mine.state(eps[0])+"/position?endRuns=true&"+when(now), me, nil))
	mine.runs("replayed again", true, map[string]uid.ID{"show:": show})

	e.accepted(e.plain, action("deleteCollectionProgress", "DELETE", mine.runPath("collection", c)+"?clearPosition=true&"+when(now), me, nil))
	mine.runs("replayed end", false, map[string]uid.ID{"collection:": c})
	if w := mine.get(films[0]); w.PositionMs != 0 {
		t.Fatalf("replayed end: %+v", w)
	}
	res := e.replay(e.plain, action("deleteCollectionProgress", "DELETE", mine.runPath("collection", c)+"?clearPosition=true&"+when(now), me, nil))
	if len(res) != 1 || res[0].Result != api.Rejected || *res[0].Code != "not_found" {
		t.Fatalf("a run already ended: %+v", res)
	}
}
