package httpapi

import (
	"context"
	"errors"
	"time"

	"github.com/rabbitears-media/server/server/api"
	"github.com/rabbitears-media/server/server/internal/db"
	"github.com/rabbitears-media/server/server/internal/service"
	"github.com/rabbitears-media/server/server/internal/uid"
	"github.com/rabbitears-media/server/server/internal/watchstate"
)

// ListWatchStates pages a profile's watch state, most recent first.
func (s *Server) ListWatchStates(ctx context.Context, r api.ListWatchStatesRequestObject) (api.ListWatchStatesResponseObject, error) {
	who, err := s.profile(ctx, r.ProfileId)
	if err != nil {
		return nil, err
	}
	limit, offset := paging(r.Params.Limit, r.Params.Offset)
	f := watchstate.Filter{ParentID: r.Params.ParentId, ItemIDs: or(r.Params.ItemIds, nil), Kind: enumStr(r.Params.Kind)}
	rows, err := s.svc.WatchStates.Repo().List(r.ProfileId, f, service.BrowseAudienceFor(who), limit+1, offset)
	if err != nil {
		return nil, err
	}
	rows, next := window(rows, limit, offset)
	return api.ListWatchStates200JSONResponse{Items: mapAll(rows, toWatchState), NextOffset: next}, nil
}

// GetWatchState returns one item's state for a profile.
func (s *Server) GetWatchState(ctx context.Context, r api.GetWatchStateRequestObject) (api.GetWatchStateResponseObject, error) {
	if err := s.watchable(ctx, r.ProfileId, r.ItemId); err != nil {
		return nil, err
	}
	w, err := s.svc.WatchStates.Repo().Get(r.ProfileId, r.ItemId)
	if err != nil {
		return nil, err
	}
	return api.GetWatchState200JSONResponse(toWatchState(w)), nil
}

// PutWatchState marks an item watched or unwatched, or sets where to resume.
// A client playing a file it holds reports its position here, naming the
// edition it plays, which no mark by hand does.
func (s *Server) PutWatchState(ctx context.Context, r api.PutWatchStateRequestObject) (api.PutWatchStateResponseObject, error) {
	if err := s.watchable(ctx, r.ProfileId, r.ItemId); err != nil {
		return nil, err
	}
	def, err := s.watchedEdition(r.ItemId, r.Body.EditionId)
	if err != nil {
		return nil, err
	}
	pos := or(r.Body.PositionMs, 0)
	playing := r.Body.EditionId != nil && r.Body.PositionMs != nil
	runs := service.RunChange{Starts: playing && !r.Body.Watched && pos >= watchstate.MinResumeMs,
		Passes: !playing && r.Body.Watched && pos < watchstate.MinResumeMs}
	if _, err := s.svc.WatchStates.Save(r.ProfileId, r.ItemId, watchedAt(ctx, r.Body.At), watchstate.Play{}, runs, func(w *watchstate.State) {
		w.Mark(r.Body.Watched, pos)
		w.EditionID = def
	}); err != nil {
		return nil, err
	}
	// Read back for the runtime its step is a share of.
	w, err := s.svc.WatchStates.Repo().Get(r.ProfileId, r.ItemId)
	if err != nil {
		return nil, err
	}
	return api.PutWatchState200JSONResponse(toWatchState(w)), nil
}

// RecordPlay counts one finished play the server did not stream.
func (s *Server) RecordPlay(ctx context.Context, r api.RecordPlayRequestObject) (api.RecordPlayResponseObject, error) {
	if err := s.watchable(ctx, r.ProfileId, r.ItemId); err != nil {
		return nil, err
	}
	ed, err := s.watchedEdition(r.ItemId, r.Body.EditionId)
	if err != nil {
		return nil, err
	}
	w, err := s.svc.WatchStates.RecordPlay(r.ProfileId, r.ItemId, ed, *watchedAt(ctx, &r.Body.At))
	if err != nil {
		return nil, err
	}
	return api.RecordPlay200JSONResponse(toWatchState(w)), nil
}

// watchedEdition is the edition id, of the item, a watch state names: the
// default for nil, and nil when the item has none.
func (s *Server) watchedEdition(itemID uid.ID, id *uid.ID) (*uid.ID, error) {
	if id != nil {
		ed, err := s.edition(itemID, *id)
		return &ed, err
	}
	switch ed, err := s.svc.Editions.Repo().Default(itemID); {
	case err == nil:
		return &ed.ID, nil
	case !errors.Is(err, db.ErrNotFound):
		return nil, err
	}
	return nil, nil
}

// watchable resolves a profile of the device and an item that profile may
// see; an item outside a kid's filter is not found.
func (s *Server) watchable(ctx context.Context, profileID, itemID uid.ID) error {
	who, err := s.profile(ctx, profileID)
	if err != nil {
		return err
	}
	_, err = s.visibleTo(service.AudienceFor(who), itemID)
	return err
}

// watchedAt is the instant a client says a change happened, by the server's
// clock when a replayed batch said when it was sent, to the millisecond and
// never ahead of now; nil is now.
func watchedAt(ctx context.Context, at *time.Time) *time.Time {
	if at == nil {
		return nil
	}
	ahead, _ := ctx.Value(aheadKey{}).(time.Duration)
	v, now := db.Instant(at.Add(ahead)), db.Now()
	if v.After(now) {
		v = now
	}
	return &v
}

// DeleteWatchState forgets one item's state for a profile.
func (s *Server) DeleteWatchState(ctx context.Context, r api.DeleteWatchStateRequestObject) (api.DeleteWatchStateResponseObject, error) {
	if err := s.watchable(ctx, r.ProfileId, r.ItemId); err != nil {
		return nil, err
	}
	repo := s.svc.WatchStates.Repo()
	var err error
	if at := watchedAt(ctx, r.Params.At); at != nil {
		err = repo.DeleteAt(r.ProfileId, r.ItemId, *at)
	} else {
		err = repo.Delete(r.ProfileId, r.ItemId)
	}
	if err != nil {
		return nil, err
	}
	s.svc.WatchStates.Changed(r.ProfileId, r.ItemId)
	return api.DeleteWatchState204Response{}, nil
}

// DismissWatchState takes an item out of progress, keeping whether it was
// watched, and with endRuns ends the runs at it.
func (s *Server) DismissWatchState(ctx context.Context, r api.DismissWatchStateRequestObject) (api.DismissWatchStateResponseObject, error) {
	if err := s.watchable(ctx, r.ProfileId, r.ItemId); err != nil {
		return nil, err
	}
	at := time.Now().UTC()
	if v := watchedAt(ctx, r.Params.At); v != nil {
		at = *v
	}
	if or(r.Params.EndRuns, false) {
		who, err := s.profile(ctx, r.ProfileId)
		if err != nil {
			return nil, err
		}
		if err := s.svc.Dismiss.EndRuns(r.ProfileId, r.ItemId, service.BrowseAudienceFor(who), at); err != nil {
			return nil, err
		}
		return api.DismissWatchState204Response{}, nil
	}
	if err := s.svc.WatchStates.Repo().DismissAt(r.ProfileId, r.ItemId, at); err != nil {
		return nil, err
	}
	s.svc.WatchStates.Changed(r.ProfileId, r.ItemId)
	return api.DismissWatchState204Response{}, nil
}

// ListShowProgress pages the profile's progress through each show it sees.
func (s *Server) ListShowProgress(ctx context.Context, r api.ListShowProgressRequestObject) (api.ListShowProgressResponseObject, error) {
	who, err := s.profile(ctx, r.ProfileId)
	if err != nil {
		return nil, err
	}
	limit, offset := paging(r.Params.Limit, r.Params.Offset)
	a := service.BrowseAudienceFor(who)
	rows, err := s.svc.WatchStates.Repo().ShowProgress(r.ProfileId, or(r.Params.ShowIds, nil), a, limit+1, offset)
	if err != nil {
		return nil, err
	}
	rows, next := window(rows, limit, offset)
	buttons, err := s.svc.Progress.Buttons(r.ProfileId, mapAll(rows, func(v *watchstate.ShowProgress) uid.ID { return v.ShowID }), a)
	if err != nil {
		return nil, err
	}
	out := mapAll(rows, func(v *watchstate.ShowProgress) api.ShowProgress { return toShowProgress(v, buttons[v.ShowID]) })
	return api.ListShowProgress200JSONResponse{Items: out, NextOffset: next}, nil
}

// GetShowProgress is one show's progress, as the profile may open the show,
// with its seasons'.
func (s *Server) GetShowProgress(ctx context.Context, r api.GetShowProgressRequestObject) (api.GetShowProgressResponseObject, error) {
	who, err := s.profile(ctx, r.ProfileId)
	if err != nil {
		return nil, err
	}
	a := service.AudienceFor(who)
	repo := s.svc.WatchStates.Repo()
	p, err := repo.OneShowProgress(r.ProfileId, r.ShowId, a)
	if err != nil {
		return nil, err
	}
	seasons, err := repo.SeasonProgress(r.ProfileId, r.ShowId, a)
	if err != nil {
		return nil, err
	}
	all, err := s.svc.Progress.Buttons(r.ProfileId, []uid.ID{r.ShowId}, a)
	if err != nil {
		return nil, err
	}
	buttons := all[r.ShowId]
	out := toShowProgress(p, buttons)
	out.SeasonProgress = &[]api.SeasonProgress{}
	for _, v := range seasons {
		*out.SeasonProgress = append(*out.SeasonProgress, api.SeasonProgress{SeasonId: v.SeasonID, Episodes: v.Episodes,
			Unwatched: v.Unwatched, InProgress: v.InProgress, WatchStep: v.Step(), PlayButton: toPlayButton(buttons.Seasons[v.SeasonID])})
	}
	return api.GetShowProgress200JSONResponse(out), nil
}

func toPlayButton(b *watchstate.PlayButton) *api.PlayButton {
	if b == nil {
		return nil
	}
	return &api.PlayButton{State: api.PlayButtonState(b.State), EpisodeId: b.EpisodeID}
}

func toShowProgress(v *watchstate.ShowProgress, b service.ShowButtons) api.ShowProgress {
	return api.ShowProgress{ShowId: v.ShowID, Seasons: v.Seasons, Episodes: v.Episodes, Unwatched: v.Unwatched,
		InProgress: v.InProgress, LastPlayedAt: v.LastPlayedAt, NextEpisodeId: v.NextEpisodeID, WatchStep: step(v.Step()),
		PlayButton: toPlayButton(b.Show)}
}
