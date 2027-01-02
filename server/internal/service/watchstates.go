package service

import (
	"errors"
	"time"

	"github.com/rabbitears-media/server/server/internal/db"
	"github.com/rabbitears-media/server/server/internal/item"
	"github.com/rabbitears-media/server/server/internal/live"
	"github.com/rabbitears-media/server/server/internal/uid"
	"github.com/rabbitears-media/server/server/internal/watchstate"
)

// Save loads or starts a state, applies change, stamps it played as of at,
// nil for now, and saves it, logging a play it counts as play, and does to
// the profile's runs what runs says, all in one transaction. A change as of
// an earlier instant than the stored state's is dropped, and the stored
// state answered.
func (s *WatchStateService) Save(accountID, itemID uid.ID, at *time.Time, play watchstate.Play, runs RunChange,
	change func(*watchstate.State)) (*watchstate.State, error) {
	var w *watchstate.State
	var tell bool
	err := s.progress.inTx(func(tx *ProgressService) error {
		if runs.Local {
			was, err := tx.watch.Get(accountID, itemID)
			if err != nil && !errors.Is(err, db.ErrNotFound) {
				return err
			}
			runs.Starts = runs.Starts && !goesOn(was, asOf(at))
		}
		var err error
		w, tell, err = saveIn(tx.watch, accountID, itemID, at, play, change)
		if err != nil || superseded(w, at) {
			return err
		}
		return tx.change(accountID, itemID, runs, play, asOf(at))
	})
	if tell && err == nil {
		s.Changed(accountID, itemID)
	}
	return w, err
}

// superseded reports whether w, as saved or stored, changed later than the
// change made as of at, nil for now.
func superseded(w *watchstate.State, at *time.Time) bool { return at != nil && w.ChangedAt.After(*at) }

func asOf(at *time.Time) time.Time {
	if at == nil {
		return db.Now()
	}
	return *at
}

// SaveUntold is Save as of now, outside a transaction and telling no one.
func (s *WatchStateService) SaveUntold(accountID, itemID uid.ID, play watchstate.Play, change func(*watchstate.State)) error {
	_, _, err := saveIn(s.repo, accountID, itemID, nil, play, change)
	return err
}

// Mark marks every item of itemIDs watched or unwatched as of at, nil for
// now, and moves the runs at those marked watched on, all in one
// transaction, and tells the changes only once it commits.
func (s *WatchStateService) Mark(accountID uid.ID, itemIDs []uid.ID, watched bool, at *time.Time) error {
	var tell []uid.ID
	err := s.progress.inTx(func(tx *ProgressService) error {
		var done []uid.ID
		for _, id := range itemIDs {
			w, changed, err := saveIn(tx.watch, accountID, id, at, watchstate.Play{}, func(w *watchstate.State) { w.Mark(watched, 0) })
			if err != nil {
				return err
			}
			if changed {
				tell = append(tell, id)
			}
			if watched && !superseded(w, at) {
				done = append(done, id)
			}
		}
		return tx.pass(accountID, done, watchstate.Play{}, asOf(at))
	})
	if err != nil {
		return err
	}
	for _, id := range tell {
		s.Changed(accountID, id)
	}
	return nil
}

// RecordPlay counts one play of editionID (nil for none) the server did not
// stream, which ended at instant at, and moves the profile's runs as that
// play.
func (s *WatchStateService) RecordPlay(accountID, itemID uid.ID, editionID *uid.ID, at time.Time) (*watchstate.State, error) {
	var w *watchstate.State
	err := s.progress.inTx(func(tx *ProgressService) error {
		was, err := tx.watch.Get(accountID, itemID)
		if err != nil && !errors.Is(err, db.ErrNotFound) {
			return err
		}
		if w, err = tx.watch.RecordPlay(accountID, itemID, editionID, at); err != nil || superseded(w, &at) {
			return err
		}
		// No run holds a song.
		if it, err := tx.items.Get(itemID); err != nil || it.Kind == item.Song {
			return err
		}
		return tx.change(accountID, itemID, RunChange{Starts: (was == nil || !was.Watched) && !goesOn(was, at), Passes: true}, watchstate.Play{}, at)
	})
	if err != nil {
		return nil, err
	}
	s.Changed(accountID, itemID)
	return w, nil
}

// Changed tells the account's clients that its state of the item changed.
func (s *WatchStateService) Changed(accountID, itemID uid.ID) {
	s.Events.Publish(live.Event{Kind: live.WatchState, AccountIDs: []uid.ID{accountID}, ItemID: &itemID})
}

// saveIn is Save through repo, reporting whether the change is to be told
// instead of telling it, so a caller in a transaction tells only what
// commits.
func saveIn(repo *watchstate.Repo, accountID, itemID uid.ID, at *time.Time, play watchstate.Play,
	change func(*watchstate.State)) (*watchstate.State, bool, error) {
	w, err := repo.Get(accountID, itemID)
	if errors.Is(err, db.ErrNotFound) {
		w, err = &watchstate.State{AccountID: accountID, ItemID: itemID}, nil
	}
	if err != nil {
		return nil, false, err
	}
	was := *w
	change(w)
	// As of now, an unchanged state is left alone: rewriting it only to
	// restamp it moves every replica. A client's instant is still saved,
	// since it decides which later change wins.
	if at == nil && !was.ChangedAt.IsZero() && w.PositionMs == was.PositionMs && w.Watched == was.Watched &&
		w.PlayCount == was.PlayCount && sameEdition(w.EditionID, was.EditionID) {
		return &was, false, nil
	}
	now := time.Now().UTC()
	w.LastPlayedAt = &now
	if at == nil {
		err = repo.Save(w)
	} else {
		w.LastPlayedAt = at
		var saved bool
		if saved, err = repo.SaveAt(w, *at); err == nil && !saved {
			w, err = repo.Get(accountID, itemID)
			return w, false, err
		}
	}
	if err == nil && w.PlayCount > was.PlayCount {
		err = repo.LogPlay(accountID, itemID, *w.LastPlayedAt, play)
	}
	if err != nil {
		return nil, false, err
	}
	// Told when it is new, its mark changes, or its position jumps or
	// leaves or reaches the start, which is what puts it in or out of
	// progress; a position that only plays on is told when its session ends.
	jump := w.PositionMs - was.PositionMs
	return w, was.ChangedAt.IsZero() || w.Watched != was.Watched || max(jump, -jump) >= watchStateJump ||
		(w.PositionMs == 0) != (was.PositionMs == 0), nil
}

func sameEdition(a, b *uid.ID) bool { return a == b || a != nil && b != nil && *a == *b }

// watchStateJump is how far a position must move at once to be told: more
// than the reports of a session playing on are apart.
const watchStateJump = 30_000
