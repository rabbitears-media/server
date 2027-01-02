package service

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/rabbitears-media/server/server/internal/account"
	"github.com/rabbitears-media/server/server/internal/db"
	"github.com/rabbitears-media/server/server/internal/edition"
	"github.com/rabbitears-media/server/server/internal/homerow"
	"github.com/rabbitears-media/server/server/internal/item"
	"github.com/rabbitears-media/server/server/internal/mediafile"
	"github.com/rabbitears-media/server/server/internal/playlist"
	"github.com/rabbitears-media/server/server/internal/progress"
	"github.com/rabbitears-media/server/server/internal/station"
	"github.com/rabbitears-media/server/server/internal/uid"
	"github.com/rabbitears-media/server/server/internal/watchstate"
	"github.com/rabbitears-media/server/server/internal/youtube"
)

// This file serves only databases from releases before 0.65.0, whose shows
// had no runs. HomeEntry.run, watchstate's PlayedShows and the
// show_run_pending table serve nothing else and go with it.

// StartShowRuns gives each profile in show_run_pending the runs of shows its
// Home showed before there were any, and empties the table, in one
// transaction: a start cut short leaves both as they were, and no later
// start makes again a run since ended. It comes before the first Home is
// served, whose Next up reads only runs.
func StartShowRuns(d *sql.DB) error {
	return db.InTx(d, func(d db.DBTX) error {
		rows, err := d.Query(`DELETE FROM show_run_pending RETURNING account_id`)
		ids, err := db.Collect(rows, err, db.Column[uid.ID])
		if err != nil {
			return err
		}
		accounts := account.New(d)
		home := NewHomeService(item.New(d), watchstate.New(d), youtube.New(d), mediafile.New(d), homerow.New(d), nil, nil,
			NewProgressService(d, NewPlaylistService(playlist.New(d), edition.New(d), station.New(d), accounts)))
		for _, id := range ids {
			who, err := accounts.Get(id)
			if err != nil {
				return err
			}
			if err := home.startShowRuns(station.Viewer{ProfileID: id, Audience: BrowseAudienceFor(who)}); err != nil {
				return fmt.Errorf("starting the runs of profile %s: %w", id, err)
			}
		}
		return nil
	})
}

// startShowRuns gives a run to each show with a place in earlierNextUp, one
// a container's entry took included, at the episode there, and to each at
// an episode in progress, as of when the show was last played, which keeps
// its place. A show with a run keeps that.
func (s *HomeService) startShowRuns(v station.Viewer) error {
	row, shows, err := s.earlierNextUp(v)
	if err != nil {
		return err
	}
	var start []*ProgressView
	for _, r := range shows {
		if r.Status == ProgressResuming {
			start = append(start, r)
		}
	}
	for _, en := range row {
		if en.run.Kind == progress.Show {
			start = append(start, en.run)
		}
	}
	for _, r := range start {
		_, err := s.progress.repos[progress.Show].Get(v.ProfileID, r.ContainerID)
		if errors.Is(err, db.ErrNotFound) {
			_, _, err = s.progress.Move(progress.Show, v.ProfileID, r.ContainerID, ProgressMove{ItemID: r.Row.ItemID}, r.ActivityAt, v.Audience)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// earlierNextUp is Next up as it was before shows had runs, and the shows
// it chose from.
func (s *HomeService) earlierNextUp(v station.Viewer) ([]HomeEntry, []*ProgressView, error) {
	shows, err := s.playedShows(v)
	if err != nil {
		return nil, nil, err
	}
	containers, err := s.containers(v)
	if err != nil {
		return nil, nil, err
	}
	resuming, err := s.resuming(v, containers)
	if err != nil {
		return nil, nil, err
	}
	row, err := s.nextUp(v, shows, containers, resuming)
	return row, shows, err
}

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
