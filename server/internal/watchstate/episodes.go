package watchstate

import (
	"encoding/json"

	"github.com/rabbitears-media/server/server/internal/db"
	"github.com/rabbitears-media/server/server/internal/item"
	"github.com/rabbitears-media/server/server/internal/mediafile"
	"github.com/rabbitears-media/server/server/internal/uid"
)

// Episode is one episode of a show as an account has it. InRun is whether
// the show's run passes it: a special (season 0 or none) only when the show
// has nothing else the audience sees. OnDisk is false once its every file
// is missing.
type Episode struct {
	ShowID, SeasonID, ID   uid.ID
	Watched, InRun, OnDisk bool
}

var episodes = `SELECT se.parent_id, se.id, item.id, COALESCE(w.watched, 0),
		COALESCE(se.season_number, 0) <> 0 OR MAX(COALESCE(se.season_number, 0) <> 0) OVER (PARTITION BY se.parent_id) = 0,
		NOT ` + mediafile.UnavailableOf("item.id") + `
	FROM item JOIN item se ON se.id = item.parent_id
	LEFT JOIN watch_state w ON w.account_id = ?1 AND w.item_id = item.id
	WHERE +item.kind = 'episode' AND se.parent_id IN (SELECT unhex(value, '-') FROM json_each(?2)) AND ` + item.VisibleWhere + `
	ORDER BY se.parent_id, ` + item.PlayOrder

// Episodes lists the episodes of the shows the audience sees, by show id,
// each show's in play order, as the account has them.
func (r *Repo) Episodes(accountID uid.ID, showIDs []uid.ID, a item.Audience) ([]*Episode, error) {
	ids, err := json.Marshal(showIDs)
	if err != nil {
		return nil, err
	}
	rows, err := r.d.Query(episodes, append([]any{accountID, string(ids), nil, nil, nil}, a.Args()...)...)
	return db.Collect(rows, err, func(s db.Scanner) (*Episode, error) {
		var v Episode
		return &v, db.Wrap(s.Scan(&v.ShowID, &v.SeasonID, &v.ID, &v.Watched, &v.InRun, &v.OnDisk))
	})
}

// States of a PlayButton.
const (
	ActiveRun     = "active_run"
	NoneWatched   = "none_watched"
	PartlyWatched = "partly_watched"
	AllWatched    = "all_watched"
)

// PlayButton is what the Play button of a show or season does: its State
// and the episode it plays.
type PlayButton struct {
	State     string
	EpisodeID uid.ID
}

// ButtonOf is the button over eps, the episodes on disk of a show's run or
// of a season in play order, current being the run's episode, nil for no
// active run: that episode where eps holds it; else, with some of eps
// watched, the first unwatched; else the first. nil for no episode.
func ButtonOf(eps []*Episode, current *uid.ID) *PlayButton {
	if len(eps) == 0 {
		return nil
	}
	var unwatched *Episode
	watched := false
	for _, e := range eps {
		switch {
		case current != nil && e.ID == *current:
			return &PlayButton{ActiveRun, e.ID}
		case e.Watched:
			watched = true
		case unwatched == nil:
			unwatched = e
		}
	}
	switch {
	case !watched:
		return &PlayButton{NoneWatched, eps[0].ID}
	case unwatched != nil:
		return &PlayButton{PartlyWatched, unwatched.ID}
	}
	return &PlayButton{AllWatched, eps[0].ID}
}
