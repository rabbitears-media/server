package httpapi_test

import (
	"testing"
	"time"

	"github.com/rabbitears-media/server/server/api"
)

// A play whose position reached the end in something other than a report,
// as a stall or an opening near it, still moves the run on, once.
func TestRunMovesOnFromAPositionAlreadyAtTheEnd(t *testing.T) {
	e := newEnv(t)
	show, eps := e.serial(e.library("tv"), "Dexter", "TV-MA")
	in := map[string]any{"showId": show}
	sid := e.playIn(eps[0], in)
	e.report(sid, filmMs*8/10)
	e.expect(200, "POST", sid+"/events", e.plain.token, map[string]any{"kind": "stall", "positionMs": filmMs * 91 / 100}, nil)
	e.report(sid, filmMs*92/100)
	r, _ := e.showRun(show)
	runsAt(t, "after a stall near the end", r, api.Next, 1, &eps[1])

	late := e.playIn(eps[1], map[string]any{"showId": show, "positionMs": filmMs * 95 / 100})
	e.report(late, filmMs*96/100)
	r, _ = e.showRun(show)
	runsAt(t, "opened near the end", r, api.Next, 2, &eps[2])

	e.expect(200, "PUT", runPath(e.plain.account.ID, show), e.plain.token, map[string]any{"episodeId": eps[1]}, nil)
	e.report(late, filmMs*97/100)
	r, _ = e.showRun(show)
	runsAt(t, "put back at it while its credits play", r, api.Next, 1, &eps[1])
}

// A dismissed show stays so while the play it was dismissed from goes on,
// whether streamed from the show's button or from the device's own copy.
func TestDismissOutlastsThePlay(t *testing.T) {
	e := newEnv(t)
	show, eps := e.serial(e.library("tv"), "Dexter", "TV-MA")
	d := e.dismissing(e.plain.account.ID, e.plain.token)
	none := func(what string) {
		t.Helper()
		if d.hasRun("show", show) {
			t.Fatalf("%s: the run is back", what)
		}
	}
	sid := e.playIn(eps[0], map[string]any{"showId": show})
	if code := d.dismiss(eps[0], "?endRuns=true"); code != 204 {
		t.Fatalf("dismiss: %d", code)
	}
	e.report(sid, 10_000)
	none("dismissed before the first report")

	eds, err := e.svc.Editions.Repo().Default(eps[1])
	must(t, err)
	begun := time.Now().UTC().Add(-time.Hour)
	put := func(at, ms int) {
		t.Helper()
		e.expect(200, "PUT", d.state(eps[1]), d.token,
			map[string]any{"watched": false, "positionMs": ms, "editionId": eds.ID, "at": begun.Add(time.Duration(at) * time.Second)}, nil)
	}
	put(10, 10_000)
	if !d.hasRun("show", show) {
		t.Fatal("a local play starts a run")
	}
	if code := d.dismiss(eps[1], "?endRuns=true&"+when(begun.Add(15*time.Second))); code != 204 {
		t.Fatalf("dismiss: %d", code)
	}
	put(20, 20_000)
	none("the next report")
	put(30, 30_000)
	none("the one after")
	e.expect(200, "POST", d.state(eps[1])+"/plays", d.token, map[string]any{"at": begun.Add(40 * time.Second)}, nil)
	none("its finish")

	put(600, 30_000)
	if !d.hasRun("show", show) {
		t.Fatal("played again later, it has a run")
	}
}

// Dismissing ends a run the profile can play but does not browse.
func TestDismissEndsAHiddenKidsShowsRun(t *testing.T) {
	e := newEnv(t)
	show, eps := e.serial(e.library("tv"), "Bluey", "TV-Y")
	e.hideKids(e.plain, true)
	d := e.dismissing(e.plain.account.ID, e.plain.token)
	d.run("show", show, eps[0], 0, nil)
	if code := d.dismiss(eps[0], "?endRuns=true"); code != 204 || d.hasRun("show", show) {
		t.Fatalf("dismiss: %d, run still there %v", code, d.hasRun("show", show))
	}
}
