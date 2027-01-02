package service

import (
	"errors"
	"time"

	"github.com/rabbitears-media/server/server/internal/db"
	"github.com/rabbitears-media/server/server/internal/item"
	"github.com/rabbitears-media/server/server/internal/progress"
	"github.com/rabbitears-media/server/server/internal/uid"
	"github.com/rabbitears-media/server/server/internal/watchstate"
)

// ShowButtons are the Play buttons of a show and, by id, of its seasons;
// nil or absent where no episode has a file on disk.
type ShowButtons struct {
	Show    *watchstate.PlayButton
	Seasons map[uid.ID]*watchstate.PlayButton
}

// Buttons are the profile's ShowButtons of each show with an episode the
// audience sees. A season's reads its own episodes: the specials of a show
// with others have a button of their own, which its run never reaches.
func (s *ProgressService) Buttons(accountID uid.ID, showIDs []uid.ID, a item.Audience) (map[uid.ID]ShowButtons, error) {
	if len(showIDs) == 0 {
		return nil, nil
	}
	eps, err := s.watch.Episodes(accountID, showIDs, a)
	if err != nil {
		return nil, err
	}
	all, err := s.repos[progress.Show].List(accountID)
	if err != nil {
		return nil, err
	}
	runs := map[uid.ID]*progress.Progress{}
	for _, p := range all {
		runs[p.ContainerID] = p
	}
	out := map[uid.ID]ShowButtons{}
	for id, eps := range byShow(eps) {
		var current *uid.ID
		if p := runs[id]; p != nil {
			rows := runRows(eps)
			gone := map[uid.ID]bool{}
			for _, e := range eps {
				gone[e.ID] = !e.OnDisk
			}
			i, err := progress.Current(p, rows, nil, false, func([]uid.ID) (map[uid.ID]bool, error) { return gone, nil })
			if err != nil {
				return nil, err
			}
			if i < len(rows) {
				current = &rows[i].ItemID
			}
		}
		var show []*watchstate.Episode
		seasons := map[uid.ID][]*watchstate.Episode{}
		for _, e := range eps {
			if !e.OnDisk {
				continue
			}
			if e.InRun {
				show = append(show, e)
			}
			seasons[e.SeasonID] = append(seasons[e.SeasonID], e)
		}
		b := ShowButtons{Show: watchstate.ButtonOf(show, current), Seasons: map[uid.ID]*watchstate.PlayButton{}}
		for season, eps := range seasons {
			b.Seasons[season] = watchstate.ButtonOf(eps, current)
		}
		out[id] = b
	}
	return out, nil
}

// byShow groups episodes by their show, keeping their order.
func byShow(eps []*watchstate.Episode) map[uid.ID][]*watchstate.Episode {
	out := map[uid.ID][]*watchstate.Episode{}
	for _, e := range eps {
		out[e.ShowID] = append(out[e.ShowID], e)
	}
	return out
}

// runRows is the play order of a show's run over its episodes eps.
func runRows(eps []*watchstate.Episode) []progress.Row {
	var out []progress.Row
	for _, e := range eps {
		if e.InRun {
			out = append(out, progress.Row{ItemID: e.ID})
		}
	}
	return out
}

// ShowMove is where a show's run moves: to EpisodeID, else to the episode
// the Play button of SeasonID, or else of the show, plays. Restart begins a
// new run, and without EpisodeID at the first episode there on disk.
type ShowMove struct {
	EpisodeID *uid.ID
	SeasonID  *uid.ID
	Restart   bool
}

// MoveShow is MoveTold of the profile's run of a show to where m says.
// ErrNotInOrder means that is no episode of the run's play order: a special
// of a show with others, or nothing on disk.
func (s *ProgressService) MoveShow(accountID, showID uid.ID, m ShowMove, at time.Time, a item.Audience) (*ProgressView, error) {
	to := m.EpisodeID
	switch {
	case to != nil:
	case m.Restart:
		eps, err := s.watch.Episodes(accountID, []uid.ID{showID}, a)
		if err != nil {
			return nil, err
		}
		for _, e := range eps {
			if to == nil && e.InRun && e.OnDisk && (m.SeasonID == nil || e.SeasonID == *m.SeasonID) {
				to = &e.ID
			}
		}
	default:
		all, err := s.Buttons(accountID, []uid.ID{showID}, a)
		if err != nil {
			return nil, err
		}
		b := all[showID].Show
		if m.SeasonID != nil {
			b = all[showID].Seasons[*m.SeasonID]
		}
		if b != nil {
			to = &b.EpisodeID
		}
	}
	if to == nil {
		return nil, ErrNotInOrder
	}
	return s.MoveTold(progress.Show, accountID, showID, ProgressMove{ItemID: *to, Restart: m.Restart}, at, a)
}

// FinishEpisode moves the profile's run of the episode's show on to the
// next episode as of instant at, when the run is at that one; any other
// item moves nothing.
func (s *ProgressService) FinishEpisode(accountID, itemID uid.ID, at time.Time) error {
	show, err := s.items.ShowOf(itemID)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	who, err := s.accounts.Get(accountID)
	if err != nil {
		return err
	}
	a := AudienceFor(who)
	v, err := s.Read(progress.Show, accountID, show, a)
	if errors.Is(err, db.ErrNotFound) || err == nil && (v.Row == nil || v.Row.ItemID != itemID) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = s.MoveTold(progress.Show, accountID, show, ProgressMove{Index: v.Index, ItemID: itemID, Skip: true}, at, a)
	return err
}
