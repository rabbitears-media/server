package httpapi_test

import (
	"testing"

	"github.com/rabbitears-media/server/server/api"
	"github.com/rabbitears-media/server/server/internal/uid"
)

func stepOf(t *testing.T, what string, got *api.WatchStep, want int) {
	t.Helper()
	if got == nil || *got != want {
		t.Errorf("%s: watch step %v, want %d", what, shownStep(got), want)
	}
}

func shownStep(p *api.WatchStep) any {
	if p == nil {
		return "absent"
	}
	return *p
}

// A title's step is its position's share of its edition's runtime, read
// back from what was stored, on every answer that carries its state.
func TestWatchStateCarriesItsStep(t *testing.T) {
	e := newEnv(t)
	lib := e.library("movies")
	timed, untimed := e.movie(lib, "Timed"), e.movie(lib, "Untimed")
	e.file(timed, 100_000)
	me := e.plain.account.ID
	path := func(id uid.ID) string { return "/profiles/" + itoa(me) + "/watch-state/" + itoa(id) }

	var w api.WatchState
	e.expect(200, "PUT", path(timed), e.plain.token, map[string]any{"watched": false, "positionMs": 86_000}, &w)
	stepOf(t, "put 86%", w.WatchStep, 90)
	e.expect(200, "GET", path(timed), e.plain.token, nil, &w)
	stepOf(t, "get 86%", w.WatchStep, 90)
	e.expect(200, "PUT", path(untimed), e.plain.token, map[string]any{"watched": false, "positionMs": 50_000}, &w)
	stepOf(t, "a runtime unknown", w.WatchStep, 5)

	var page api.WatchStatePage
	e.expect(200, "GET", "/profiles/"+itoa(me)+"/watch-state", e.plain.token, nil, &page)
	if len(page.Items) != 2 {
		t.Fatalf("%+v", page)
	}
	for _, it := range page.Items {
		stepOf(t, "listed "+itoa(it.ItemId), it.WatchStep, map[uid.ID]int{timed: 90, untimed: 5}[it.ItemId])
	}

	e.expect(200, "PUT", path(timed), e.plain.token, map[string]any{"watched": true, "positionMs": 40_000}, &w)
	stepOf(t, "watched, watching again", w.WatchStep, 100)
	e.expect(200, "PUT", path(timed), e.plain.token, map[string]any{"watched": false}, &w)
	stepOf(t, "unwatched", w.WatchStep, 0)
}

// getShowProgress has the show's step and each season's, over what the
// profile may see, specials last.
func TestShowAndSeasonSteps(t *testing.T) {
	e := newEnv(t)
	tv := e.library("tv")
	var show api.Item
	e.expect(201, "POST", "/items", e.admin.token, map[string]any{"libraryId": tv, "kind": "show", "parsedTitle": "Alpha"}, &show)
	e.rate(show.Id, "TV-Y7")
	specials := e.episodes(tv, show.Id, 0, 1)
	s1 := e.episodes(tv, show.Id, 1, 3)
	s2 := e.episodes(tv, show.Id, 2, 2)
	e.child(tv, show.Id, "season", 3)
	me := e.plain.account.ID
	get := func(token string, profile uid.ID) api.ShowProgress {
		t.Helper()
		var p api.ShowProgress
		e.expect(200, "GET", "/profiles/"+itoa(profile)+"/show-progress/"+itoa(show.Id), token, nil, &p)
		return p
	}

	p := get(e.plain.token, me)
	stepOf(t, "nothing played", p.WatchStep, 0)
	if p.SeasonProgress == nil || len(*p.SeasonProgress) != 4 {
		t.Fatalf("every season: %+v", p)
	}

	e.mark(s1[0], true, 0)
	e.mark(s2[0], false, 6000)
	p = get(e.plain.token, me)
	stepOf(t, "1 of 6 watched", p.WatchStep, 20)
	want := []struct {
		id    uid.ID
		eps   int
		going bool
		step  int
	}{{parentOf(t, e, s1[0]), 3, false, 35}, {parentOf(t, e, s2[0]), 2, true, 5}, {uid.ID{}, 0, false, 100}, {parentOf(t, e, specials[0]), 1, false, 0}}
	for i, w := range want {
		got := (*p.SeasonProgress)[i]
		if w.id != (uid.ID{}) && got.SeasonId != w.id || got.Episodes != w.eps || got.InProgress != w.going || got.WatchStep != w.step {
			t.Errorf("season %d: %+v, want %+v", i, got, w)
		}
	}
	var list api.ShowProgressPage
	e.expect(200, "GET", "/profiles/"+itoa(me)+"/show-progress", e.plain.token, nil, &list)
	if len(list.Items) != 1 || list.Items[0].SeasonProgress != nil {
		t.Fatalf("the list has no seasons: %+v", list)
	}
	stepOf(t, "listed", list.Items[0].WatchStep, 20)

	for _, ep := range append(append(append([]uid.ID{}, specials...), s1...), s2...) {
		e.mark(ep, true, 0)
	}
	stepOf(t, "all watched", get(e.plain.token, me).WatchStep, 100)

	e.expect(404, "GET", "/profiles/"+itoa(me)+"/show-progress/"+itoa(s1[0]), e.plain.token, nil, nil)
	k := e.kid(e.plain, "Kid")
	if st, raw := e.unlock(e.plain, k.Id, ""); st != 204 {
		t.Fatalf("%d %s", st, raw)
	}
	stepOf(t, "per profile", get(e.plain.token, k.Id).WatchStep, 0)
	e.rate(show.Id, "TV-MA")
	e.expect(404, "GET", "/profiles/"+itoa(k.Id)+"/show-progress/"+itoa(show.Id), e.plain.token, nil, nil)
}

func parentOf(t *testing.T, e *env, ep uid.ID) uid.ID {
	t.Helper()
	var it api.Item
	e.expect(200, "GET", "/items/"+itoa(ep), e.admin.token, nil, &it)
	return *it.ParentId
}

// Collections, channels, videos, playlists and their entries carry the
// active profile's step.
func TestContainersCarryTheirSteps(t *testing.T) {
	e := newEnv(t)
	films := e.films("One", "Two", "Three")
	c := e.tmdbCollection(10, "Saga", films...)
	me := e.plain.account.ID
	ws := func(id uid.ID, watched bool, ms int64) {
		e.expect(200, "PUT", "/profiles/"+itoa(me)+"/watch-state/"+itoa(id), e.plain.token,
			map[string]any{"watched": watched, "positionMs": ms}, nil)
	}
	ws(films[0], true, 0)
	ws(films[1], false, 30_000)

	var col api.Collection
	e.expect(200, "GET", "/collections/"+itoa(c), e.plain.token, nil, &col)
	stepOf(t, "collection 1 of 3", col.WatchStep, 35)

	pl := e.moviePlaylist("Mix", films[1], films[2])
	base := "/profiles/" + itoa(me) + "/playlists/" + itoa(pl)
	var p api.Playlist
	e.expect(200, "GET", base, e.plain.token, nil, &p)
	stepOf(t, "playlist 0 of 2, one started", p.WatchStep, 5)
	var colEntry api.PlaylistEntry
	e.expect(201, "POST", base+"/entries", e.plain.token, map[string]any{"collectionId": c}, &colEntry)
	stepOf(t, "a collection entry", colEntry.WatchStep, 35)
	var entries api.PlaylistEntryPage
	e.expect(200, "GET", base+"/entries", e.plain.token, nil, &entries)
	if len(entries.Items) != 3 {
		t.Fatalf("%+v", entries)
	}
	stepOf(t, "a movie entry at 30%", entries.Items[0].WatchStep, 30)
	stepOf(t, "a movie entry never played", entries.Items[1].WatchStep, 0)
	stepOf(t, "a collection entry, listed", entries.Items[2].WatchStep, 35)
	var one api.PlaylistEntry
	e.expect(200, "GET", base+"/entries/"+itoa(entries.Items[0].Id), e.plain.token, nil, &one)
	stepOf(t, "a movie entry, read alone", one.WatchStep, 30)
	e.expect(200, "GET", base, e.plain.token, nil, &p)
	stepOf(t, "playlist 1 of 5 rows", p.WatchStep, 20)

	tb := e.youtubeLibrary()
	ws(tb.older, false, 306_000)
	var ch api.YouTubeChannel
	e.expect(200, "GET", "/youtube/channels/"+itoa(tb.channel), e.plain.token, nil, &ch)
	stepOf(t, "a channel with a video started", ch.WatchStep, 5)
	var v api.YouTubeVideo
	e.expect(200, "GET", "/youtube/videos/"+itoa(tb.older), e.plain.token, nil, &v)
	stepOf(t, "a video half watched", v.WatchStep, 50)
	ws(tb.newer, true, 0)
	e.expect(200, "GET", "/youtube/channels/"+itoa(tb.channel), e.plain.token, nil, &ch)
	stepOf(t, "a channel 1 of 2", ch.WatchStep, 50)

	music := e.library("music")
	var mp api.Playlist
	e.expect(201, "POST", "/profiles/"+itoa(me)+"/playlists", e.plain.token, map[string]any{"name": "Tunes", "kind": "music"}, &mp)
	var song api.PlaylistEntry
	e.expect(201, "POST", "/profiles/"+itoa(me)+"/playlists/"+itoa(mp.Id)+"/entries", e.plain.token,
		map[string]any{"itemId": e.song(music, "Opening")}, &song)
	if mp.WatchStep != nil || song.WatchStep != nil {
		t.Errorf("music has no step: %v %v", shownStep(mp.WatchStep), shownStep(song.WatchStep))
	}
}
