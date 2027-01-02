package service

import (
	"github.com/rabbitears-media/server/server/internal/progress"
	"github.com/rabbitears-media/server/server/internal/station"
	"github.com/rabbitears-media/server/server/internal/uid"
	"github.com/rabbitears-media/server/server/internal/watchstate"
)

// playedShows is each played show as though it had a run, by sort title:
// at the episode showNext names, active as of its last play. A show with
// nothing watched is not played, as episodes set back to unwatched keep
// when they last played, unless that episode is in progress.
func (s *HomeService) playedShows(v station.Viewer) ([]*ProgressView, error) {
	played, err := s.watch.PlayedShows(v.ProfileID)
	if err != nil {
		return nil, err
	}
	all, err := s.showProgress(v, played)
	if err != nil {
		return nil, err
	}
	var ids []uid.ID
	for _, p := range all {
		if p.NextEpisodeID != nil {
			ids = append(ids, *p.NextEpisodeID)
		}
	}
	gone, err := s.files.Unavailable(ids)
	if err != nil {
		return nil, err
	}
	var out []*ProgressView
	for _, p := range all {
		if p.LastPlayedAt == nil || p.NextEpisodeID == nil {
			continue
		}
		id, err := s.showNext(v, p, gone)
		if err != nil {
			return nil, err
		}
		if id == nil {
			continue
		}
		w, err := s.state(v.ProfileID, *id)
		if err != nil {
			return nil, err
		}
		status := ProgressNext
		if w != nil && w.PositionMs > 0 {
			status = ProgressResuming
		} else if p.Unwatched == p.Episodes {
			continue
		}
		out = append(out, &ProgressView{Progress: &progress.Progress{AccountID: v.ProfileID, ContainerID: p.ShowID}, Kind: progress.Show,
			Status: status, Row: &progress.Row{ItemID: *id}, ActivityAt: *p.LastPlayedAt})
	}
	return out, nil
}

// showNext is the episode a played show's tile shows: the one p names
// next, watched or not, or when its files are gone the next one after it
// with a file on disk, never a special after the show's other episodes;
// nil for none.
func (s *HomeService) showNext(v station.Viewer, p *watchstate.ShowProgress, gone map[uid.ID]bool) (*uid.ID, error) {
	id := p.NextEpisodeID
	if !gone[*id] {
		return id, nil
	}
	from, err := s.special(*id)
	if err != nil {
		return nil, err
	}
	// NextEpisode skips what has no file on disk.
	next, err := s.items.NextEpisode(*id, v.Audience)
	if err != nil || next == nil {
		return nil, err
	}
	if to, err := s.special(*next); err != nil || to && !from {
		return nil, err
	}
	return next, nil
}

// special is whether episode id is in season 0 or none, which play order
// puts last.
func (s *HomeService) special(id uid.ID) (bool, error) {
	ep, err := s.items.Get(id)
	if err != nil || ep.ParentID == nil {
		return false, err
	}
	se, err := s.items.Get(*ep.ParentID)
	if err != nil {
		return false, err
	}
	return se.SeasonNumber == nil || *se.SeasonNumber == 0, nil
}
