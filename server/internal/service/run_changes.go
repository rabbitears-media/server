package service

import (
	"errors"
	"slices"
	"time"

	"github.com/rabbitears-media/server/server/internal/db"
	"github.com/rabbitears-media/server/server/internal/progress"
	"github.com/rabbitears-media/server/server/internal/uid"
	"github.com/rabbitears-media/server/server/internal/watchstate"
)

// RunChange is what a change of an item's watch state does to the profile's
// runs. Starts is playing it, an episode unwatched when that began: its
// show's run goes to it. Passes is finishing it or marking it watched:
// every run at it moves on. Local is a play the server does not stream,
// known only by what it reports: Starts is then of its first report alone,
// so a run ended while it plays stays ended.
type RunChange struct{ Starts, Passes, Local bool }

// localGap is how long after the last report of a local play the next one
// is another play: clients report every 10 s.
const localGap = 30 * time.Second

// goesOn reports whether a local play's report as of instant at goes on
// from was, the state before it, nil for none: reported within localGap,
// at a position or dismissed since.
func goesOn(was *watchstate.State, at time.Time) bool {
	return was != nil && was.LastPlayedAt != nil && at.Sub(*was.LastPlayedAt) <= localGap &&
		(was.PositionMs > 0 || was.ChangedAt.After(*was.LastPlayedAt))
}

// change does to the profile's runs what c says of the item, started before
// it is finished.
func (s *ProgressService) change(accountID, itemID uid.ID, c RunChange, play watchstate.Play, at time.Time) error {
	if c.Starts {
		if err := s.start(accountID, itemID, at); err != nil {
			return err
		}
	}
	if c.Passes {
		return s.pass(accountID, []uid.ID{itemID}, play, at)
	}
	return nil
}

// start puts the run of the episode's show at it as of instant at; an item
// that no show's run passes starts nothing.
func (s *ProgressService) start(accountID, itemID uid.ID, at time.Time) error {
	show, err := s.items.ShowOf(itemID)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	p, err := s.repos[progress.Show].Get(accountID, show)
	if err != nil && !errors.Is(err, db.ErrNotFound) || err == nil && p.ItemID != nil && *p.ItemID == itemID {
		return err
	}
	who, err := s.accounts.Get(accountID)
	if err != nil {
		return err
	}
	if _, err = s.MoveTold(progress.Show, accountID, show, ProgressMove{ItemID: itemID}, at, AudienceFor(who)); errors.Is(err, ErrNotInOrder) {
		return nil
	}
	return err
}

// showsOf is the set of the shows of the episodes among ids.
func (s *ProgressService) showsOf(ids []uid.ID) (map[uid.ID]bool, error) {
	out := map[uid.ID]bool{}
	// Chunks keep each lookup under SQLite's bound-variable limit.
	for some := range slices.Chunk(ids, 500) {
		refs, err := s.items.ShowsOf(some)
		if err != nil {
			return nil, err
		}
		for _, r := range refs {
			out[r.ID] = true
		}
	}
	return out, nil
}

// pass moves each run of the profile at an item of ids, finished by play or
// marked watched as of instant at, to the first later row that is none of
// them, or completes it.
func (s *ProgressService) pass(accountID uid.ID, ids []uid.ID, play watchstate.Play, at time.Time) error {
	if len(ids) == 0 {
		return nil
	}
	who, err := s.accounts.Get(accountID)
	if err != nil {
		return err
	}
	shows, err := s.showsOf(ids)
	if err != nil {
		return err
	}
	done := map[uid.ID]bool{}
	for _, id := range ids {
		done[id] = true
	}
	for _, kind := range []string{progress.Show, progress.Playlist, progress.Collection} {
		runs, err := s.repos[kind].List(accountID)
		if err != nil {
			return err
		}
		a, in := BrowseAudienceFor(who), play.PlaylistID
		switch kind {
		case progress.Show:
			a, in = AudienceFor(who), nil
		case progress.Collection:
			in = play.CollectionID
		}
		for _, p := range runs {
			switch {
			case kind == progress.Show && !shows[p.ContainerID]:
			case in != nil && *in == p.ContainerID:
				// Its finished play moves it on from its anchor, which up next follows.
				if p.ItemID != nil && done[*p.ItemID] {
					s.Changed(kind, accountID, p.ContainerID)
				}
			default:
				rows, err := s.order(kind, accountID, p.ContainerID, a)
				if err != nil {
					return err
				}
				if err := s.passIn(kind, p, rows, done, at); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// passIn is pass for the run p through rows.
func (s *ProgressService) passIn(kind string, p *progress.Progress, rows []progress.Row, done map[uid.ID]bool, at time.Time) error {
	var finished map[uid.ID]time.Time
	var err error
	if kind != progress.Show {
		if finished, err = s.repos[kind].Finished(p.AccountID, p.ContainerID); err != nil {
			return err
		}
	}
	// What plays finished moved on is where it is only since then.
	if p.ItemID != nil && finished[*p.ItemID].After(at) {
		return nil
	}
	// A run is at its own row while that row's file is missing too, or
	// marking it would count for nothing once the file is back.
	i := len(rows)
	for _, gone := range []func([]uid.ID) (map[uid.ID]bool, error){func([]uid.ID) (map[uid.ID]bool, error) { return nil, nil }, s.files.Unavailable} {
		j, err := progress.Current(p, rows, finished, false, gone)
		if err != nil {
			return err
		}
		if j < len(rows) && done[rows[j].ItemID] {
			i = j
			break
		}
	}
	if i == len(rows) {
		return nil
	}
	for i < len(rows) {
		last, ok := finished[rows[i].ItemID]
		if !done[rows[i].ItemID] && (!ok || last.Before(p.StartedAt)) {
			break
		}
		i++
	}
	saved, err := s.repos[kind].SaveAt(placed(kind, p.AccountID, p.ContainerID, rows, i, p.StartedAt), at)
	if saved {
		s.Changed(kind, p.AccountID, p.ContainerID)
	}
	return err
}

// EpisodesAdded puts each show with an episode of ids, new to the library,
// in a run at its first unwatched episode, for each profile that may see it
// and has none going, where one of ids comes after the last episode the
// profile has watched.
func (s *ProgressService) EpisodesAdded(ids []uid.ID) error {
	shows, err := s.showsOf(ids)
	if err != nil {
		return err
	}
	added := map[uid.ID]bool{}
	for _, id := range ids {
		added[id] = true
	}
	var errs []error
	for show := range shows {
		watchers, err := s.watch.Watchers(show)
		errs = append(errs, err)
		for _, accountID := range watchers {
			errs = append(errs, s.inTx(func(tx *ProgressService) error { return tx.goOn(accountID, show, added) }))
		}
	}
	return errors.Join(errs...)
}

// goOn is EpisodesAdded for one profile and show.
func (s *ProgressService) goOn(accountID, show uid.ID, added map[uid.ID]bool) error {
	who, err := s.accounts.Get(accountID)
	if err != nil {
		return err
	}
	a := AudienceFor(who)
	v, err := s.Read(progress.Show, accountID, show, a)
	if err != nil && !errors.Is(err, db.ErrNotFound) || err == nil && v.Row != nil {
		return err
	}
	eps, err := s.watch.Episodes(accountID, []uid.ID{show}, a)
	if err != nil {
		return err
	}
	var first *uid.ID
	watched, more := false, false
	for _, e := range eps {
		switch {
		case !e.InRun:
		case e.Watched:
			watched, more = true, false
		default:
			more = more || watched && added[e.ID]
			if first == nil && e.OnDisk {
				first = &e.ID
			}
		}
	}
	if !more || first == nil {
		return nil
	}
	_, err = s.MoveTold(progress.Show, accountID, show, ProgressMove{ItemID: *first}, db.Now(), a)
	return err
}
