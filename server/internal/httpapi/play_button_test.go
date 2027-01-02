package httpapi_test

import (
	"fmt"
	"testing"

	"github.com/rabbitears-media/server/server/api"
	"github.com/rabbitears-media/server/server/internal/uid"
)

// offlineButton is PlayButton's rule for a client's replica, of show ?2 to
// account ?1, and of its season ?3 when that is not NULL.
const offlineButton = `WITH ep AS (
	SELECT i.id, se.id AS season_id, COALESCE(w.watched, 0) AS watched, COALESCE(se.season_number, 0) = 0 AS special,
		(SELECT COUNT(*) = 0 OR COUNT(*) > COUNT(f.missing_at) FROM edition e JOIN edition_file ef ON ef.edition_id = e.id
			JOIN media_file f ON f.id = ef.media_file_id WHERE e.item_id = i.id) AS on_disk,
		ROW_NUMBER() OVER (ORDER BY COALESCE(se.season_number, 0) = 0, se.season_number, se.id, i.episode_number, i.id) AS n
	FROM profile_item_open o JOIN item i ON i.id = o.item_id JOIN item se ON se.id = i.parent_id
	LEFT JOIN watch_state w ON w.account_id = o.account_id AND w.item_id = i.id
	WHERE o.account_id = ?1 AND i.kind = 'episode' AND se.parent_id = ?2
), run AS (
	SELECT *, ROW_NUMBER() OVER (ORDER BY n) - 1 AS idx FROM ep WHERE NOT special OR NOT EXISTS (SELECT 1 FROM ep WHERE NOT special)
), current AS (
	SELECT run.id FROM show_progress p JOIN run ON run.idx >= COALESCE((SELECT idx FROM run WHERE id = p.item_id), p.seq)
	WHERE p.account_id = ?1 AND p.show_id = ?2 AND run.on_disk ORDER BY run.idx LIMIT 1
), pool AS (
	SELECT id, watched, n FROM run WHERE ?3 IS NULL AND on_disk
	UNION ALL SELECT id, watched, n FROM ep WHERE season_id = ?3 AND on_disk
)
SELECT CASE WHEN EXISTS (SELECT 1 FROM pool WHERE id IN (SELECT id FROM current)) THEN 'active_run' WHEN SUM(watched) = 0 THEN 'none_watched'
		WHEN SUM(watched) < COUNT(*) THEN 'partly_watched' ELSE 'all_watched' END AS state,
	COALESCE((SELECT id FROM pool WHERE id IN (SELECT id FROM current)),
		(SELECT id FROM pool WHERE NOT watched AND (SELECT SUM(watched) FROM pool) > 0 ORDER BY n LIMIT 1),
		(SELECT id FROM pool ORDER BY n LIMIT 1))
FROM pool HAVING COUNT(*) > 0`

// offline is the button as a client computes it from its replica.
func (e *env) offline(show uid.ID, season *uid.ID) *api.PlayButton {
	e.t.Helper()
	d, _ := e.replica(e.plain.token)
	rows, err := d.Query(offlineButton, e.plain.account.ID, show, season)
	must(e.t, err)
	defer func() { _ = rows.Close() }()
	var out *api.PlayButton
	for rows.Next() {
		out = &api.PlayButton{}
		must(e.t, rows.Scan(&out.State, &out.EpisodeId))
	}
	must(e.t, rows.Err())
	return out
}

// The Play button of a show and of each season: the run's episode, else the
// first, the first unwatched or the first again, of the episodes on disk;
// from the API and from a replica alike.
func TestPlayButton(t *testing.T) {
	e := newEnv(t)
	e.svc.Sync.Dir = t.TempDir()
	tv := e.library("tv")
	show, eps := e.serial(tv, "Dexter", "TV-MA")
	seasons := []uid.ID{parentOf(t, e, eps[0]), parentOf(t, e, eps[2]), parentOf(t, e, eps[4])}
	path := runPath(e.plain.account.ID, show)
	type button struct {
		state api.PlayButtonState
		ep    int
	}
	none := button{"", -1}
	same := func(what string, got *api.PlayButton, want button) {
		t.Helper()
		if (got == nil) != (want == none) || got != nil && (got.State != want.state || got.EpisodeId != eps[want.ep]) {
			t.Errorf("%s: %+v, want %+v", what, got, want)
		}
	}
	// check is over the show's button, then those of season 1, 2 and the specials.
	check := func(what string, want ...button) {
		t.Helper()
		var p api.ShowProgress
		e.expect(200, "GET", "/profiles/"+itoa(e.plain.account.ID)+"/show-progress/"+itoa(show), e.plain.token, nil, &p)
		same(what+": the show", p.PlayButton, want[0])
		same(what+": the show offline", e.offline(show, nil), want[0])
		for _, v := range e.showProgress(e.plain.account.ID, "").Items {
			if v.ShowId == show {
				same(what+": the show listed", v.PlayButton, want[0])
			}
		}
		for i, v := range *p.SeasonProgress {
			if v.SeasonId != seasons[i] {
				t.Fatalf("%s: season %d is %v", what, i, v.SeasonId)
			}
			same(fmt.Sprintf("%s: season %d of the list", what, i), v.PlayButton, want[i+1])
			same(fmt.Sprintf("%s: season %d of the list offline", what, i), e.offline(show, &seasons[i]), want[i+1])
		}
	}
	missing := func(gone bool, which ...int) {
		t.Helper()
		for _, i := range which {
			_, err := e.db.Exec(`UPDATE media_file SET missing_at = CASE WHEN ? THEN 1 END WHERE id IN (SELECT ef.media_file_id
				FROM edition_file ef JOIN edition ed ON ed.id = ef.edition_id WHERE ed.item_id = ?)`, gone, eps[i])
			must(t, err)
		}
	}
	special := button{api.NoneWatched, 4}

	check("nothing watched", button{api.NoneWatched, 0}, button{api.NoneWatched, 0}, button{api.NoneWatched, 2}, special)
	e.mark(eps[1], true, 0)
	check("a later one watched", button{api.PartlyWatched, 0}, button{api.PartlyWatched, 0}, button{api.NoneWatched, 2}, special)
	e.mark(eps[0], true, 0)
	check("a season watched", button{api.PartlyWatched, 2}, button{api.AllWatched, 0}, button{api.NoneWatched, 2}, special)

	e.expect(200, "PUT", path, e.plain.token, map[string]any{"episodeId": eps[1]}, nil)
	check("a run at a watched one", button{api.ActiveRun, 1}, button{api.ActiveRun, 1}, button{api.NoneWatched, 2}, special)
	missing(true, 1)
	check("whose file is gone", button{api.ActiveRun, 2}, button{api.AllWatched, 0}, button{api.ActiveRun, 2}, special)
	missing(true, 2, 3)
	check("with none after it on disk", button{api.AllWatched, 0}, button{api.AllWatched, 0}, none, special)
	missing(true, 0, 4)
	check("with nothing on disk", none, none, none, none)
	missing(false, 0, 1, 2, 3, 4)
	check("back on disk", button{api.ActiveRun, 1}, button{api.ActiveRun, 1}, button{api.NoneWatched, 2}, special)

	e.finish(eps[1], map[string]any{"showId": show})
	e.finish(eps[2], nil)
	check("played on", button{api.ActiveRun, 3}, button{api.AllWatched, 0}, button{api.ActiveRun, 3}, special)
	e.finish(eps[3], nil)
	check("played out", button{api.AllWatched, 0}, button{api.AllWatched, 0}, button{api.AllWatched, 2}, special)
	e.expect(200, "PUT", path, e.plain.token, map[string]any{"seasonId": seasons[1]}, nil)
	check("a season rewatched", button{api.ActiveRun, 2}, button{api.AllWatched, 0}, button{api.ActiveRun, 2}, special)
	e.expect(204, "DELETE", path, e.plain.token, nil, nil)
	check("ended", button{api.AllWatched, 0}, button{api.AllWatched, 0}, button{api.AllWatched, 2}, special)

	_, err := e.db.Exec(`DELETE FROM item WHERE id IN (?, ?)`, seasons[0], seasons[1])
	must(t, err)
	seasons = seasons[2:]
	check("with only specials left", special, special)
}
