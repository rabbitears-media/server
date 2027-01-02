package httpapi

import (
	"context"
	"errors"

	"github.com/rabbitears-media/server/server/api"
	"github.com/rabbitears-media/server/server/internal/item"
	"github.com/rabbitears-media/server/server/internal/progress"
	"github.com/rabbitears-media/server/server/internal/service"
	"github.com/rabbitears-media/server/server/internal/uid"
)

// runShow resolves a show the profile may open and the audience its run of
// it is read for.
func (s *Server) runShow(ctx context.Context, profileID, id uid.ID) (item.Audience, error) {
	who, err := s.profile(ctx, profileID)
	if err != nil {
		return item.Audience{}, err
	}
	a := service.AudienceFor(who)
	it, err := s.visibleTo(a, id)
	if err == nil && it.Kind != item.Show {
		err = errNotFound
	}
	return a, err
}

func toShowRun(v *service.ProgressView) api.ShowRun {
	out := api.ShowRun{ShowId: v.ContainerID, Status: api.ContainerProgressStatus(v.Status), Index: v.Index, Count: v.Count,
		StartedAt: v.StartedAt, ChangedAt: v.ChangedAt}
	if v.Row != nil {
		out.EpisodeId = &v.Row.ItemID
	}
	return out
}

// ListShowRuns pages the profile's runs of shows.
func (s *Server) ListShowRuns(ctx context.Context, r api.ListShowRunsRequestObject) (api.ListShowRunsResponseObject, error) {
	who, err := s.profile(ctx, r.ProfileId)
	if err != nil {
		return nil, err
	}
	all, err := s.svc.Progress.List(progress.Show, who.ID, service.BrowseAudienceFor(who))
	if err != nil {
		return nil, err
	}
	limit, offset := paging(r.Params.Limit, r.Params.Offset)
	page, next := slicePage(all, limit, offset)
	return api.ListShowRuns200JSONResponse{Items: mapAll(page, toShowRun), NextOffset: next}, nil
}

// GetShowRun reads the profile's run of a show.
func (s *Server) GetShowRun(ctx context.Context, r api.GetShowRunRequestObject) (api.GetShowRunResponseObject, error) {
	a, err := s.runShow(ctx, r.ProfileId, r.ShowId)
	if err != nil {
		return nil, err
	}
	v, err := s.svc.Progress.Read(progress.Show, r.ProfileId, r.ShowId, a)
	if err != nil {
		return nil, err
	}
	return api.GetShowRun200JSONResponse(toShowRun(v)), nil
}

// PutShowRun starts or moves the profile's run of a show.
func (s *Server) PutShowRun(ctx context.Context, r api.PutShowRunRequestObject) (api.PutShowRunResponseObject, error) {
	a, err := s.runShow(ctx, r.ProfileId, r.ShowId)
	if err != nil {
		return nil, err
	}
	in := r.Body
	if in.EpisodeId != nil && in.SeasonId != nil {
		return nil, invalid("seasonId", "not with episodeId")
	}
	m := service.ShowMove{EpisodeID: in.EpisodeId, SeasonID: in.SeasonId, Restart: or(in.Restart, false)}
	v, err := s.svc.Progress.MoveShow(r.ProfileId, r.ShowId, m, progressAt(ctx, in.At), a)
	if errors.Is(err, service.ErrNotInOrder) {
		switch {
		case in.EpisodeId != nil:
			return nil, invalid("episodeId", "not in the run's play order")
		case in.SeasonId != nil:
			return nil, invalid("seasonId", "no episode of the run's play order on disk")
		}
		return nil, fail(409, api.ErrorCodeConflict, "the show has no episode to play")
	}
	if err != nil {
		return nil, err
	}
	return api.PutShowRun200JSONResponse(toShowRun(v)), nil
}

// DeleteShowRun ends the profile's run of a show.
func (s *Server) DeleteShowRun(ctx context.Context, r api.DeleteShowRunRequestObject) (api.DeleteShowRunResponseObject, error) {
	a, err := s.runShow(ctx, r.ProfileId, r.ShowId)
	if err != nil {
		return nil, err
	}
	if err := s.clearProgress(ctx, progress.Show, r.ProfileId, r.ShowId, a, r.Params.At, r.Params.ClearPosition); err != nil {
		return nil, err
	}
	return api.DeleteShowRun204Response{}, nil
}
