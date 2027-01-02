package service

import (
	"errors"
	"time"

	"github.com/rabbitears-media/server/server/internal/account"
	"github.com/rabbitears-media/server/server/internal/db"
	"github.com/rabbitears-media/server/server/internal/edition"
	"github.com/rabbitears-media/server/server/internal/item"
	"github.com/rabbitears-media/server/server/internal/playlist"
	"github.com/rabbitears-media/server/server/internal/progress"
	"github.com/rabbitears-media/server/server/internal/station"
	"github.com/rabbitears-media/server/server/internal/uid"
	"github.com/rabbitears-media/server/server/internal/watchstate"
)

// DismissService ends a profile's runs together with the resume position of
// their current item, in one transaction.
type DismissService struct {
	d        db.DBTX
	progress *ProgressService
	watch    *WatchStateService
}

// NewDismissService returns a DismissService over d that tells through
// progress and watch.
func NewDismissService(d db.DBTX, progress *ProgressService, watch *WatchStateService) *DismissService {
	return &DismissService{d, progress, watch}
}

type endedRun struct {
	kind string
	id   uid.ID
}

// inTx runs fn with a ProgressService whose reads and writes are one
// transaction's.
func (s *DismissService) inTx(fn func(*ProgressService) error) error {
	return db.InTx(s.d, func(tx db.DBTX) error {
		return fn(NewProgressService(tx, NewPlaylistService(playlist.New(tx), edition.New(tx), station.New(tx), account.New(tx))))
	})
}

// EndRuns clears the profile's resume position of the item and ends every
// run, of a show, playlist or collection, whose current item it is, as of
// instant at. A run or state that changed later stays; an
// item with no state is not an error. Watched marks, play counts and last
// plays never change. It tells the profile's clients of each change once
// all of them commit.
func (s *DismissService) EndRuns(who *account.Account, itemID uid.ID, at time.Time) error {
	accountID := who.ID
	var ended []endedRun
	var cleared bool
	err := s.inTx(func(ps *ProgressService) error {
		for _, kind := range []string{progress.Show, progress.Playlist, progress.Collection} {
			a := BrowseAudienceFor(who)
			if kind == progress.Show {
				a = AudienceFor(who)
			}
			views, err := ps.List(kind, accountID, a)
			if err != nil {
				return err
			}
			for _, v := range views {
				if v.Row == nil || v.Row.ItemID != itemID {
					continue
				}
				gone, err := endRun(ps, kind, accountID, v.ContainerID, at)
				if err != nil {
					return err
				}
				if gone {
					ended = append(ended, endedRun{kind, v.ContainerID})
				}
			}
		}
		var err error
		cleared, err = clearPosition(ps.watch, accountID, itemID, at)
		return err
	})
	if err != nil {
		return err
	}
	s.tell(accountID, ended, itemID, cleared)
	return nil
}

// EndRun ends the profile's run of the container as of instant at, unless
// it changed later, and clears the resume position of the item it was at,
// read before it ended, as EndRuns does. A run never saved is
// db.ErrNotFound.
func (s *DismissService) EndRun(kind string, accountID, id uid.ID, a item.Audience, at time.Time) error {
	var ended []endedRun
	var cleared bool
	var itemID uid.ID
	err := s.inTx(func(ps *ProgressService) error {
		v, err := ps.Read(kind, accountID, id, a)
		if err != nil {
			return err
		}
		gone, err := endRun(ps, kind, accountID, id, at)
		if err != nil || !gone {
			return err
		}
		ended = []endedRun{{kind, id}}
		if v.Row == nil {
			return nil
		}
		itemID = v.Row.ItemID
		cleared, err = clearPosition(ps.watch, accountID, itemID, at)
		return err
	})
	if err != nil {
		return err
	}
	s.tell(accountID, ended, itemID, cleared)
	return nil
}

func (s *DismissService) tell(accountID uid.ID, ended []endedRun, itemID uid.ID, cleared bool) {
	for _, r := range ended {
		s.progress.Changed(r.kind, accountID, r.id)
	}
	if cleared {
		s.watch.Changed(accountID, itemID)
	}
}

// endRun deletes the run as of instant at and reports whether it is gone,
// which it is not when it changed later.
func endRun(ps *ProgressService, kind string, accountID, id uid.ID, at time.Time) (bool, error) {
	if err := ps.Delete(kind, accountID, id, at); err != nil {
		return false, err
	}
	_, err := ps.repos[kind].Get(accountID, id)
	if errors.Is(err, db.ErrNotFound) {
		return true, nil
	}
	return false, err
}

// clearPosition forgets where to resume the item as of instant at and
// reports whether it did; an item with no state has none to forget.
func clearPosition(w *watchstate.Repo, accountID, itemID uid.ID, at time.Time) (bool, error) {
	before, err := w.Get(accountID, itemID)
	if errors.Is(err, db.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := w.DismissAt(accountID, itemID, at); err != nil {
		return false, err
	}
	after, err := w.Get(accountID, itemID)
	return before.PositionMs > 0 && after.PositionMs == 0, err
}
