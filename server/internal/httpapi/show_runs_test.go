package httpapi_test

import (
	"slices"
	"testing"
	"time"

	"github.com/rabbitears-media/server/server/api"
	"github.com/rabbitears-media/server/server/internal/uid"
)

// serial adds to a TV library a show of two seasons of two episodes and a special, each
// with a file of filmMs, and answers the show and its episodes in play
// order, the special last.
func (e *env) serial(tv uid.ID, title, rating string) (show uid.ID, eps []uid.ID) {
	e.t.Helper()
	var it api.Item
	e.expect(201, "POST", "/items", e.admin.token, map[string]any{"libraryId": tv, "kind": "show", "parsedTitle": title}, &it)
	e.rate(it.Id, rating)
	special := e.episodes(tv, it.Id, 0, 1)
	eps = append(e.episodes(tv, it.Id, 1, 2), e.episodes(tv, it.Id, 2, 2)...)
	eps = append(eps, special...)
	for _, ep := range eps {
		e.file(ep, filmMs)
	}
	return it.Id, eps
}

func runPath(profile, show uid.ID) string {
	return "/profiles/" + itoa(profile) + "/shows/" + itoa(show) + "/run"
}

// showRun is the plain adult's run of the show and its status code.
func (e *env) showRun(show uid.ID) (api.ShowRun, int) {
	e.t.Helper()
	var r api.ShowRun
	code, _ := e.do("GET", runPath(e.plain.account.ID, show), e.plain.token, nil, &r)
	return r, code
}

// runsAt checks where a run is: its status, its index and its episode.
func runsAt(t *testing.T, what string, r api.ShowRun, status api.ContainerProgressStatus, index int, ep *uid.ID) {
	t.Helper()
	if r.Status != status || r.Index != index || r.Count != 4 || (ep == nil) != (r.EpisodeId == nil) || ep != nil && *r.EpisodeId != *ep {
		t.Fatalf("%s: %+v, want %s at %d", what, r, status, index)
	}
}

// A run starts where the show's or a season's Play button is, or at an
// episode, and restarts; an older move or end leaves it; each is told to
// the profile alone, naming the show.
func TestShowRunMoves(t *testing.T) {
	e := newEnv(t)
	e.quiet()
	tv := e.library("tv")
	show, eps := e.serial(tv, "Dexter", "TV-MA")
	path := runPath(e.plain.account.ID, show)
	if _, code := e.showRun(show); code != 404 {
		t.Fatalf("no run before one starts: %d", code)
	}
	e.expect(404, "DELETE", path, e.plain.token, nil, nil)

	cursor, theirs := e.cursor(e.plain.token), e.cursor(e.admin.token)
	var r api.ShowRun
	e.expect(200, "PUT", path, e.plain.token, map[string]any{}, &r)
	runsAt(t, "an empty body: the show's button", r, api.Next, 0, &eps[0])
	got := e.heard(e.plain.token, &cursor, "&kinds=progress")
	if len(got) != 1 || got[0].Kind != api.EventKindProgress || got[0].ShowId == nil || *got[0].ShowId != show || got[0].PlaylistId != nil {
		t.Fatalf("told: %+v", got)
	}
	if got := e.heard(e.admin.token, &theirs, "&kinds=progress"); len(got) != 0 {
		t.Fatalf("told to another: %+v", got)
	}
	begun := r.StartedAt

	e.expect(200, "PUT", path, e.plain.token, map[string]any{"seasonId": parentOf(t, e, eps[2])}, &r)
	runsAt(t, "a season", r, api.Next, 2, &eps[2])
	if !r.StartedAt.Equal(begun) {
		t.Fatal("a move goes on with the run")
	}
	e.expect(200, "PUT", path, e.plain.token, map[string]any{"episodeId": eps[1], "at": "2020-01-01T00:00:00Z"}, &r)
	runsAt(t, "an older move answers the stored run", r, api.Next, 2, &eps[2])
	e.expect(200, "PUT", path, e.plain.token, map[string]any{"episodeId": eps[1]}, &r)
	runsAt(t, "an episode", r, api.Next, 1, &eps[1])
	e.mark(eps[1], false, 30_000)
	r, _ = e.showRun(show)
	runsAt(t, "part way", r, api.Resuming, 1, &eps[1])
	time.Sleep(2 * time.Millisecond)
	e.expect(200, "PUT", path, e.plain.token, map[string]any{"restart": true}, &r)
	runsAt(t, "start over", r, api.Next, 0, &eps[0])
	if !r.StartedAt.After(begun) {
		t.Fatal("start over begins a run")
	}

	_, strange := e.serial(tv, "Other", "TV-MA")
	for what, body := range map[string]map[string]any{
		"both":                       {"episodeId": eps[0], "seasonId": parentOf(t, e, eps[0])},
		"another show's episode":     {"episodeId": strange[0]},
		"a special":                  {"episodeId": eps[4]},
		"another show's season":      {"seasonId": parentOf(t, e, strange[0])},
		"the specials of this show ": {"seasonId": parentOf(t, e, eps[4])},
	} {
		if code, _ := e.do("PUT", path, e.plain.token, body, nil); code != 400 {
			t.Errorf("%s: %d, want 400", what, code)
		}
	}
	e.expect(404, "PUT", runPath(e.plain.account.ID, eps[0]), e.plain.token, map[string]any{}, nil)
	var empty api.Item
	e.expect(201, "POST", "/items", e.admin.token, map[string]any{"libraryId": tv, "kind": "show", "parsedTitle": "Empty"}, &empty)
	e.expect(409, "PUT", runPath(e.plain.account.ID, empty.Id), e.plain.token, map[string]any{}, nil)

	e.expect(204, "DELETE", path+"?at=2020-01-01T00:00:00Z", e.plain.token, nil, nil)
	if _, code := e.showRun(show); code != 200 {
		t.Fatalf("an older end leaves it: %d", code)
	}
	e.heard(e.plain.token, &cursor, "&kinds=progress")
	e.expect(204, "DELETE", path, e.plain.token, nil, nil)
	if got := e.heard(e.plain.token, &cursor, "&kinds=progress"); len(got) != 1 || *got[0].ShowId != show {
		t.Fatalf("an end is told: %+v", got)
	}
	if _, code := e.showRun(show); code != 404 {
		t.Fatalf("ended: %d", code)
	}
	if ws := e.watchState(eps[1]); ws.PositionMs != 30_000 {
		t.Fatalf("ending a run keeps watch state: %+v", ws)
	}
}

// A run is its profile's, over what that profile may see: a kid runs no
// show it may not see, and an adult hiding kids' content runs the kids'
// show it opens but is not listed it.
func TestShowRunAudience(t *testing.T) {
	e := newEnv(t)
	tv := e.library("tv")
	cartoon, eps := e.serial(tv, "Cartoon", "TV-Y")
	drama, _ := e.serial(tv, "Drama", "TV-MA")
	me, tok := e.plain.account.ID, e.plain.token
	for _, show := range []uid.ID{cartoon, drama} {
		e.expect(200, "PUT", runPath(me, show), tok, map[string]any{}, nil)
		time.Sleep(2 * time.Millisecond)
	}
	listed := func(token string, profile uid.ID) []uid.ID {
		t.Helper()
		var page api.ShowRunPage
		e.expect(200, "GET", "/profiles/"+itoa(profile)+"/show-runs", token, nil, &page)
		out := []uid.ID{}
		for _, r := range page.Items {
			out = append(out, r.ShowId)
		}
		return out
	}
	if got := listed(tok, me); !slices.Equal(got, []uid.ID{drama, cartoon}) {
		t.Fatalf("latest activity first: %v", got)
	}

	k := e.kid(e.plain, "Kid")
	kid := e.kidDevice(e.plain, k.Id)
	e.expect(404, "GET", runPath(k.Id, cartoon), kid, nil, nil)
	e.expect(404, "PUT", runPath(k.Id, drama), kid, map[string]any{}, nil)
	var r api.ShowRun
	e.expect(200, "PUT", runPath(k.Id, cartoon), kid, map[string]any{"episodeId": eps[3]}, &r)
	runsAt(t, "the kid's own", r, api.Next, 3, &eps[3])
	if got := listed(kid, k.Id); !slices.Equal(got, []uid.ID{cartoon}) {
		t.Fatalf("the kid's list: %v", got)
	}
	if r, _ := e.showRun(cartoon); r.Index != 0 {
		t.Fatalf("the adult's stays: %+v", r)
	}
	e.rate(cartoon, "TV-MA")
	e.expect(404, "GET", runPath(k.Id, cartoon), kid, nil, nil)
	if got := listed(kid, k.Id); len(got) != 0 {
		t.Fatalf("a show the kid may no longer see: %v", got)
	}
	e.rate(cartoon, "TV-Y")

	e.expect(200, "PUT", "/profiles/"+itoa(me)+"/preferences", tok, map[string]any{"hideKidsContent": true}, nil)
	if got := listed(tok, me); !slices.Equal(got, []uid.ID{drama}) {
		t.Fatalf("hiding kids' content: %v", got)
	}
	e.expect(200, "PUT", runPath(me, cartoon), tok, map[string]any{"episodeId": eps[1]}, &r)
	runsAt(t, "a kids' show opened", r, api.Next, 1, &eps[1])
}

// A queued move and end run on replay as of when they happened.
func TestShowRunReplays(t *testing.T) {
	e := newEnv(t)
	show, eps := e.serial(e.library("tv"), "Dexter", "TV-MA")
	me := e.plain.account.ID
	path := runPath(me, show)
	e.accepted(e.plain, action("putShowRun", "PUT", path, me, map[string]any{"episodeId": eps[2], "at": "2026-01-01T00:00:00Z"}))
	r, _ := e.showRun(show)
	runsAt(t, "replayed", r, api.Next, 2, &eps[2])
	if !r.ChangedAt.Equal(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("as of the device's instant: %+v", r)
	}
	e.accepted(e.plain, action("deleteShowRun", "DELETE", path+"?at=2026-01-02T00:00:00Z", me, nil))
	if _, code := e.showRun(show); code != 404 {
		t.Fatalf("ended: %d", code)
	}
}

func TestHealthNamesShowRuns(t *testing.T) {
	e := newEnv(t)
	var h api.Health
	e.expect(200, "GET", "/health", "", nil, &h)
	if h.Features == nil || !slices.Contains(*h.Features, "show-runs") {
		t.Fatalf("features %v", h.Features)
	}
}

// A session started in a show moves its run to the episode, and playing the
// run's episode to the end moves it on, however the session was started. A
// later episode added to a complete run does not reopen it.
func TestShowRunFollowsPlayback(t *testing.T) {
	e := newEnv(t)
	e.quiet()
	tv := e.library("tv")
	show, eps := e.serial(tv, "Dexter", "TV-MA")
	in := map[string]any{"showId": show}
	at := func(what string, status api.ContainerProgressStatus, index int, ep *uid.ID) {
		t.Helper()
		r, _ := e.showRun(show)
		runsAt(t, what, r, status, index, ep)
	}
	e.finish(eps[0], nil)
	if _, code := e.showRun(show); code != 404 {
		t.Fatalf("a play outside the show starts no run: %d", code)
	}

	cursor := e.cursor(e.plain.token)
	sid := e.playIn(eps[1], in)
	at("started", api.Next, 1, &eps[1])
	told := func(what string) {
		t.Helper()
		got := slices.DeleteFunc(e.heard(e.plain.token, &cursor, "&kinds=progress"), func(ev api.Event) bool { return ev.Kind != api.EventKindProgress })
		if len(got) != 1 || got[0].ShowId == nil || *got[0].ShowId != show {
			t.Fatalf("%s is told: %+v", what, got)
		}
	}
	told("a start")
	e.report(sid, 30_000)
	at("part way", api.Resuming, 1, &eps[1])
	e.report(sid, filmMs*9/10)
	at("into the next season", api.Next, 2, &eps[2])
	told("moving on")
	e.report(sid, filmMs*9/10+1)
	at("a finish counts once", api.Next, 2, &eps[2])

	e.finish(eps[0], nil)
	at("another episode's finish leaves it", api.Next, 2, &eps[2])
	e.finish(eps[2], nil)
	at("its episode's finish from elsewhere", api.Next, 3, &eps[3])

	e.playIn(eps[4], in)
	at("a special moves nothing", api.Next, 3, &eps[3])
	e.playIn(eps[0], in)
	at("back to an earlier episode", api.Next, 0, &eps[0])

	e.finish(eps[3], in)
	at("the last one", api.Complete, 4, nil)
	e.episodes(tv, show, 3, 1)
	if r, _ := e.showRun(show); r.Status != api.Complete || r.Index != 5 || r.Count != 5 {
		t.Fatalf("a complete run stays so: %+v", r)
	}

	other, strange := e.serial(tv, "Other", "TV-MA")
	start := func(item uid.ID, extra map[string]any) int {
		body := map[string]any{"profileId": e.plain.account.ID, "itemId": item, "snapshot": snapshot()}
		for k, v := range extra {
			body[k] = v
		}
		code, _ := e.do("POST", "/playback/sessions", e.plain.token, body, nil)
		return code
	}
	for what, c := range map[string]struct {
		item  uid.ID
		extra map[string]any
		want  int
	}{
		"another show's episode": {strange[0], in, 400},
		"with a playlist":        {eps[0], map[string]any{"showId": show, "playlistId": uid.New()}, 400},
		"with a collection":      {eps[0], map[string]any{"showId": show, "collectionId": uid.New()}, 400},
		"no show":                {eps[0], map[string]any{"showId": uid.New()}, 404},
	} {
		if code := start(c.item, c.extra); code != c.want {
			t.Errorf("%s: %d, want %d", what, code, c.want)
		}
	}
	if _, code := e.showRun(other); code != 404 {
		t.Fatalf("a refused start moves nothing: %d", code)
	}
}
