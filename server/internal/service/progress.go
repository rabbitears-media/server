package service

import (
	"cmp"
	"errors"
	"slices"
	"time"

	"github.com/rabbitears-media/server/server/internal/account"
	"github.com/rabbitears-media/server/server/internal/collection"
	"github.com/rabbitears-media/server/server/internal/db"
	"github.com/rabbitears-media/server/server/internal/edition"
	"github.com/rabbitears-media/server/server/internal/item"
	"github.com/rabbitears-media/server/server/internal/live"
	"github.com/rabbitears-media/server/server/internal/mediafile"
	"github.com/rabbitears-media/server/server/internal/playlist"
	"github.com/rabbitears-media/server/server/internal/progress"
	"github.com/rabbitears-media/server/server/internal/station"
	"github.com/rabbitears-media/server/server/internal/uid"
	"github.com/rabbitears-media/server/server/internal/watchstate"
)

var (
	// ErrNotInOrder means the item is not in the container's play order
	// for the profile.
	ErrNotInOrder = errors.New("the item is not in the play order")
	// ErrNoProgress means the playlist keeps no progress: music, or a
	// station's own.
	ErrNoProgress = errors.New("a music or station playlist keeps no progress")
)

// Statuses of container progress.
const (
	ProgressResuming = "resuming"
	ProgressNext     = "next"
	ProgressComplete = "complete"
)

// KeepsProgress reports whether a playlist keeps progress: neither music
// nor a station's own.
func KeepsProgress(p *playlist.Playlist) bool { return p.Kind != playlist.Music && !p.StationOwned }

// ProgressService keeps profiles' progress through playlists, TMDB
// collections and shows, each read through the play order its audience
// sees.
type ProgressService struct {
	d           db.DBTX
	repos       map[string]*progress.Repo
	playlists   *PlaylistService
	collections *collection.Repo
	items       *item.Repo
	accounts    *account.Repo
	files       *mediafile.Repo
	watch       *watchstate.Repo
	// Events hears of each move of a profile's progress.
	Events *live.Hub
	// moved collects, in inTx, what to tell Events once it commits.
	moved *[]run
}

// run names a profile's progress in one container.
type run struct {
	kind          string
	accountID, id uid.ID
}

// NewProgressService returns a ProgressService over d.
func NewProgressService(d db.DBTX, playlists *PlaylistService) *ProgressService {
	return &ProgressService{d, map[string]*progress.Repo{progress.Playlist: progress.Playlists(d), progress.Collection: progress.Collections(d),
		progress.Show: progress.Shows(d)}, playlists, collection.New(d), item.New(d), account.New(d), mediafile.New(d), watchstate.New(d), nil, nil}
}

// inTx runs fn with a service whose reads and writes are one transaction,
// telling each run it moved once, after the commit.
func (s *ProgressService) inTx(fn func(*ProgressService) error) error {
	var moved []run
	if err := db.InTx(s.d, func(d db.DBTX) error {
		tx := NewProgressService(d, NewPlaylistService(playlist.New(d), edition.New(d), station.New(d), account.New(d)))
		tx.moved = &moved
		return fn(tx)
	}); err != nil {
		return err
	}
	for _, r := range moved {
		s.Changed(r.kind, r.accountID, r.id)
	}
	return nil
}

// ProgressView is progress as read now: Row is the current row, at Index
// of the Count rows, nil when the run is Complete; ActivityAt is the later
// of its change and the anchor item's last play. A listed one of a playlist
// or collection carries it.
type ProgressView struct {
	*progress.Progress
	Kind       string
	Status     string
	Index      int
	Count      int
	Row        *progress.Row
	ActivityAt time.Time
	Playlist   *playlist.Playlist
	Collection *collection.View
}

// ProgressMove is a move of a profile's progress to the row at Index, or
// else the first row, of ItemID: Skip moves to the row after it instead,
// and Restart begins a new run.
type ProgressMove struct {
	Index   int
	ItemID  uid.ID
	Restart bool
	Skip    bool
}

// order is the container's play order for the account's audience.
func (s *ProgressService) order(kind string, accountID, id uid.ID, a item.Audience) ([]progress.Row, error) {
	switch kind {
	case progress.Show:
		eps, err := s.watch.Episodes(accountID, []uid.ID{id}, a)
		return runRows(eps), err
	case progress.Collection:
		ids, err := s.collections.Movies(id, a, -1, 0)
		out := make([]progress.Row, len(ids))
		for i, m := range ids {
			out[i].ItemID = m
		}
		return out, err
	}
	rows, err := s.playlists.Repo().PlayOrder(id, a, -1, 0)
	out := make([]progress.Row, len(rows))
	for i, r := range rows {
		out[i] = progress.Row{EntryID: r.EntryID, ItemID: r.ItemID, EditionID: r.EditionID}
	}
	return out, err
}

func (s *ProgressService) current(kind string, p *progress.Progress, rows []progress.Row, past bool) (int, error) {
	var finished map[uid.ID]time.Time
	if kind != progress.Show {
		var err error
		if finished, err = s.repos[kind].Finished(p.AccountID, p.ContainerID); err != nil {
			return 0, err
		}
	}
	return progress.Current(p, rows, finished, past, s.files.Unavailable)
}

func (s *ProgressService) view(kind string, p *progress.Progress, rows []progress.Row) (*ProgressView, error) {
	i, err := s.current(kind, p, rows, false)
	if err != nil {
		return nil, err
	}
	v := &ProgressView{Progress: p, Kind: kind, Status: ProgressComplete, Index: i, Count: len(rows), ActivityAt: p.ChangedAt}
	if i < len(rows) {
		v.Row, v.Status = &rows[i], ProgressNext
		w, err := s.watch.Get(p.AccountID, rows[i].ItemID)
		if err != nil && !errors.Is(err, db.ErrNotFound) {
			return nil, err
		}
		if w != nil && w.PositionMs > 0 {
			v.Status = ProgressResuming
		}
	}
	if p.ItemID != nil {
		w, err := s.watch.Get(p.AccountID, *p.ItemID)
		if err != nil && !errors.Is(err, db.ErrNotFound) {
			return nil, err
		}
		if w != nil && w.LastPlayedAt != nil && w.LastPlayedAt.After(v.ActivityAt) {
			v.ActivityAt = *w.LastPlayedAt
		}
	}
	return v, nil
}

// Read is the profile's progress in the container as the audience sees
// it, else db.ErrNotFound.
func (s *ProgressService) Read(kind string, accountID, id uid.ID, a item.Audience) (*ProgressView, error) {
	p, err := s.repos[kind].Get(accountID, id)
	if err != nil {
		return nil, err
	}
	rows, err := s.order(kind, accountID, id, a)
	if err != nil {
		return nil, err
	}
	return s.view(kind, p, rows)
}

// List is the profile's progress of one kind in the containers it may
// still play, latest activity first.
func (s *ProgressService) List(kind string, accountID uid.ID, a item.Audience) ([]*ProgressView, error) {
	all, err := s.repos[kind].List(accountID)
	if err != nil {
		return nil, err
	}
	var shows map[uid.ID][]*watchstate.Episode
	var seen map[uid.ID]bool
	if kind == progress.Show {
		ids := make([]uid.ID, len(all))
		for i, p := range all {
			ids[i] = p.ContainerID
		}
		if seen, err = s.items.VisibleIDs(ids, a); err != nil {
			return nil, err
		}
		eps, err := s.watch.Episodes(accountID, ids, a)
		if err != nil {
			return nil, err
		}
		shows = byShow(eps)
	}
	out := []*ProgressView{}
	for _, p := range all {
		var pl *playlist.Playlist
		var c *collection.View
		switch kind {
		case progress.Show:
			if !seen[p.ContainerID] {
				continue
			}
		case progress.Collection:
			c, err = s.collections.Seen(p.ContainerID, a)
		default:
			if pl, err = s.playlists.Repo().Get(p.ContainerID); err == nil {
				if _, err = s.playlists.Access(pl, accountID); err == nil && !KeepsProgress(pl) {
					err = ErrNoProgress
				}
			}
		}
		if errors.Is(err, db.ErrNotFound) || errors.Is(err, ErrNotShared) || errors.Is(err, ErrNoProgress) {
			continue
		}
		if err != nil {
			return nil, err
		}
		rows := runRows(shows[p.ContainerID])
		if kind != progress.Show {
			if rows, err = s.order(kind, accountID, p.ContainerID, a); err != nil {
				return nil, err
			}
		}
		v, err := s.view(kind, p, rows)
		if err != nil {
			return nil, err
		}
		v.Playlist, v.Collection = pl, c
		out = append(out, v)
	}
	slices.SortStableFunc(out, byActivity)
	return out, nil
}

// Move moves the profile's progress in the container as of instant at,
// unless it changed later, and reports whether it did; either way it
// answers the progress stored. A move continues the run unless it
// restarts, there is none, or the stored one is complete.
func (s *ProgressService) Move(kind string, accountID, id uid.ID, m ProgressMove, at time.Time, a item.Audience) (*ProgressView, bool, error) {
	rows, err := s.order(kind, accountID, id, a)
	if err != nil {
		return nil, false, err
	}
	i := -1
	if m.Index < len(rows) && rows[m.Index].ItemID == m.ItemID {
		i = m.Index
	}
	for j := 0; i < 0 && j < len(rows); j++ {
		if rows[j].ItemID == m.ItemID {
			i = j
		}
	}
	if i < 0 {
		return nil, false, ErrNotInOrder
	}
	if m.Skip {
		i++
	}
	p := placed(kind, accountID, id, rows, i, at)
	repo := s.repos[kind]
	old, err := repo.Get(accountID, id)
	switch {
	case errors.Is(err, db.ErrNotFound):
	case err != nil:
		return nil, false, err
	case !m.Restart:
		cur, err := s.current(kind, old, rows, false)
		if err != nil {
			return nil, false, err
		}
		if cur < len(rows) {
			p.StartedAt = old.StartedAt
		}
	}
	saved, err := repo.SaveAt(p, at)
	if err == nil && !saved {
		p, err = repo.Get(accountID, id)
	}
	if err != nil {
		return nil, false, err
	}
	v, err := s.view(kind, p, rows)
	return v, saved, err
}

// placed is a run of the container at row i of rows, complete past the last.
func placed(kind string, accountID, id uid.ID, rows []progress.Row, i int, startedAt time.Time) *progress.Progress {
	p := &progress.Progress{AccountID: accountID, ContainerID: id, Seq: i, StartedAt: startedAt}
	if i < len(rows) {
		p.EntryID, p.ItemID = rows[i].EntryID, &rows[i].ItemID
	} else if kind == progress.Show {
		p.Seq = progress.Ended
	}
	return p
}

// MoveTold is Move, telling the profile's clients when it moved.
func (s *ProgressService) MoveTold(kind string, accountID, id uid.ID, m ProgressMove, at time.Time, a item.Audience) (*ProgressView, error) {
	v, saved, err := s.Move(kind, accountID, id, m, at, a)
	if err == nil && saved {
		s.Changed(kind, accountID, id)
	}
	return v, err
}

// Changed tells the account's clients that its progress through the
// container changed, in inTx once it commits.
func (s *ProgressService) Changed(kind string, accountID, id uid.ID) {
	if s.moved != nil {
		if r := (run{kind, accountID, id}); !slices.Contains(*s.moved, r) {
			*s.moved = append(*s.moved, r)
		}
		return
	}
	e := live.Event{Kind: live.Progress, AccountIDs: []uid.ID{accountID}}
	switch kind {
	case progress.Show:
		e.ShowID = &id
	case progress.Collection:
		e.CollectionID = &id
	default:
		e.PlaylistID = &id
	}
	s.Events.Publish(e)
}

// Delete forgets the profile's progress in the container as of instant at,
// unless it changed later; one never saved is db.ErrNotFound.
func (s *ProgressService) Delete(kind string, accountID, id uid.ID, at time.Time) error {
	return s.repos[kind].DeleteAt(accountID, id, at)
}

// Next is what follows itemID in the container when it is the anchor of
// the profile's progress there: the first row after it not finished in the
// run and with a file on disk, ok false for none. anchored is false when
// itemID is not the anchor.
func (s *ProgressService) Next(kind string, accountID, id, itemID uid.ID, a item.Audience) (row progress.Row, at int, ok, anchored bool, err error) {
	p, err := s.repos[kind].Get(accountID, id)
	if errors.Is(err, db.ErrNotFound) || err == nil && (p.ItemID == nil || *p.ItemID != itemID) {
		return row, 0, false, false, nil
	}
	if err != nil {
		return row, 0, false, false, err
	}
	rows, err := s.order(kind, accountID, id, a)
	if err != nil {
		return row, 0, false, true, err
	}
	i, err := s.current(kind, p, rows, true)
	if err != nil || i == len(rows) {
		return row, 0, false, true, err
	}
	return rows[i], i, true, true, nil
}

// byActivity orders progress views latest activity first, then by kind and
// container id, so equal times keep a stable order.
func byActivity(x, y *ProgressView) int {
	return cmp.Or(y.ActivityAt.Compare(x.ActivityAt), cmp.Compare(x.Kind, y.Kind), slices.Compare(x.ContainerID[:], y.ContainerID[:]))
}
