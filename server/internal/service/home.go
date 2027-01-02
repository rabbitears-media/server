package service

import (
	"cmp"
	"errors"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/rabbitears-media/server/server/internal/db"
	"github.com/rabbitears-media/server/server/internal/homerow"
	"github.com/rabbitears-media/server/server/internal/item"
	"github.com/rabbitears-media/server/server/internal/mediafile"
	"github.com/rabbitears-media/server/server/internal/progress"
	"github.com/rabbitears-media/server/server/internal/station"
	"github.com/rabbitears-media/server/server/internal/uid"
	"github.com/rabbitears-media/server/server/internal/watchstate"
	"github.com/rabbitears-media/server/server/internal/youtube"
)

// Home's rows, in the order Home shows them by default.
const (
	HomeContinueWatching = "continue_watching"
	HomeNextUp           = "next_up"
	HomeOnNow            = "on_now"
	HomeOccasion         = "occasion"
	HomeRecentlyAdded    = "recently_added"
	HomeNewVideos        = "new_videos"
)

// How many entries a Home row holds at most.
const (
	homeResuming = 20
	homeNextUp   = 12
	homeShelf    = 20
)

// HomeService assembles the rows of a profile's Home.
type HomeService struct {
	items     *item.Repo
	watch     *watchstate.Repo
	youtube   *youtube.Repo
	files     *mediafile.Repo
	rows      *homerow.Repo
	occasions *OccasionService
	stations  *StationService
	progress  *ProgressService
}

// NewHomeService returns a HomeService over its repositories and services.
func NewHomeService(items *item.Repo, watch *watchstate.Repo, yt *youtube.Repo, files *mediafile.Repo, rows *homerow.Repo,
	occasions *OccasionService, stations *StationService, progress *ProgressService) *HomeService {
	return &HomeService{items, watch, yt, files, rows, occasions, stations, progress}
}

// HomeRow is one row of Home: Kind is one of the Home constants, and
// Occasion is an occasion row's.
type HomeRow struct {
	Kind     string
	Occasion *ActiveOccasion
	Entries  []HomeEntry
}

// HomeEntry is one tile, exactly one of Item, Video and Station.
type HomeEntry struct {
	// Item is a movie, show or episode; Show an episode's show, State the
	// profile's state of Item (nil for none) and Progress a show's.
	// Container is the playlist or collection progress whose current item
	// Item is, which it plays in.
	Item      *item.Item
	Show      *item.Item
	State     *watchstate.State
	Progress  *watchstate.ShowProgress
	Container *ProgressView
	Video     *youtube.VideoView
	Station   *station.Station
	Airing    Airing
	// run is the run whose place in Next up the tile has.
	run *ProgressView
}

// Home is the viewer's Home on the calendar day, given at midnight UTC,
// as the viewer's audience sees it: Continue watching, then the rows the
// profile shows in its order. A row with no entries is left out, and so is
// a kind only does not name; a nil only names every kind.
func (s *HomeService) Home(v station.Viewer, day time.Time, only []string) ([]HomeRow, error) {
	wanted := func(kind string) bool { return only == nil || slices.Contains(only, kind) }
	rows := []HomeRow{}
	add := func(kind string, o *ActiveOccasion, es []HomeEntry, err error) error {
		if err == nil && len(es) > 0 {
			rows = append(rows, HomeRow{kind, o, es})
		}
		return err
	}
	// Next up leaves out what Continue watching holds, so either needs both.
	var containers []*ProgressView
	var resuming []HomeEntry
	var err error
	if wanted(HomeContinueWatching) || wanted(HomeNextUp) {
		if containers, err = s.containers(v); err != nil {
			return nil, err
		}
		if resuming, err = s.resuming(v, containers); err != nil {
			return nil, err
		}
	}
	if wanted(HomeContinueWatching) {
		if err = add(HomeContinueWatching, nil, resuming, nil); err != nil {
			return nil, err
		}
	}
	order, err := s.rows.List(v.ProfileID)
	if err != nil {
		return nil, err
	}
	for _, r := range order {
		if !r.Enabled || !wanted(r.Kind) {
			continue
		}
		var es []HomeEntry
		switch r.Kind {
		case HomeNextUp:
			var shows []*ProgressView
			if shows, err = s.showRuns(v); err == nil {
				es, err = s.nextUp(v, shows, containers, resuming)
			}
			err = add(r.Kind, nil, es, err)
		case HomeOnNow:
			es, err = s.onNow(v)
			err = add(r.Kind, nil, es, err)
		case HomeOccasion:
			var active []ActiveOccasion
			active, err = s.occasions.Active(day, v.ProfileID, v.Audience, nil)
			for i := 0; err == nil && i < len(active); i++ {
				var ms []*item.Item
				ms, err = s.items.List(item.Filter{OccasionID: &active[i].ID, Catalog: true, Daily: time.Now().UTC(), Audience: v.Audience, Limit: homeShelf})
				if err == nil {
					es, err = s.entries(v, ms)
				}
				err = add(r.Kind, &active[i], es, err)
			}
		case HomeRecentlyAdded:
			es, err = s.recent(v)
			err = add(r.Kind, nil, es, err)
		case HomeNewVideos:
			es, err = s.newVideos(v)
			err = add(r.Kind, nil, es, err)
		}
		if err != nil {
			return nil, err
		}
	}
	return rows, nil
}

// newVideos is the profile's unwatched YouTube videos, newest first.
func (s *HomeService) newVideos(v station.Viewer) ([]HomeEntry, error) {
	vs, err := s.youtube.Videos(youtube.VideoFilter{Unwatched: true, AccountID: &v.ProfileID, Audience: v.Audience, Limit: homeShelf})
	var es []HomeEntry
	for _, vv := range vs {
		es = append(es, HomeEntry{Video: vv})
	}
	return es, err
}

// containers is the viewer's progress through playlists and collections
// it may play, latest activity first.
func (s *HomeService) containers(v station.Viewer) ([]*ProgressView, error) {
	pls, err := s.progress.List(progress.Playlist, v.ProfileID, v.Audience)
	if err != nil {
		return nil, err
	}
	cs, err := s.progress.List(progress.Collection, v.ProfileID, v.Audience)
	out := append(pls, cs...)
	slices.SortStableFunc(out, byActivity)
	return out, err
}

// resuming is Continue watching: movies, episodes and videos in progress,
// latest played first, titles before videos on a tie. A title that is the
// current item of a container resuming in it carries that container, the
// latest active of several.
func (s *HomeService) resuming(v station.Viewer, containers []*ProgressView) ([]HomeEntry, error) {
	states, err := s.watch.InProgress(v.ProfileID, v.Audience, homeResuming)
	if err != nil {
		return nil, err
	}
	videos, err := s.youtube.Videos(youtube.VideoFilter{InProgress: true, Sort: "played", AccountID: &v.ProfileID, Audience: v.Audience, Limit: homeResuming})
	if err != nil {
		return nil, err
	}
	out := []HomeEntry{}
	for _, w := range states {
		en, ok, err := s.resumingEntry(v, w)
		if err != nil {
			return nil, err
		}
		if ok {
			for _, c := range containers {
				if c.Status == ProgressResuming && c.Row.ItemID == en.Item.ID {
					en.Container = c
					break
				}
			}
			out = append(out, en)
		}
	}
	for _, vv := range videos {
		en := HomeEntry{Video: vv}
		for _, c := range containers {
			if c.Status == ProgressResuming && c.Row.ItemID == vv.ID {
				en.Container = c
				break
			}
		}
		out = append(out, en)
	}
	played := func(e HomeEntry) int64 {
		var at *time.Time
		if e.Video != nil {
			at = e.Video.LastPlayedAt
		} else {
			at = e.State.LastPlayedAt
		}
		if at == nil {
			return 0
		}
		return at.UnixMilli()
	}
	slices.SortStableFunc(out, func(a, b HomeEntry) int { return cmp.Compare(played(b), played(a)) })
	return out[:min(len(out), homeResuming)], nil
}

// resumingEntry is w's entry, with w as its state: reading the state again
// could find it deleted meanwhile. Not ok when the item is gone.
func (s *HomeService) resumingEntry(v station.Viewer, w *watchstate.State) (HomeEntry, bool, error) {
	it, err := s.items.Get(w.ItemID)
	if errors.Is(err, db.ErrNotFound) {
		return HomeEntry{}, false, nil
	}
	if err != nil {
		return HomeEntry{}, false, err
	}
	en, err := s.entry(v, it, nil)
	if err != nil {
		return HomeEntry{}, false, err
	}
	en.State = w
	return en, true, nil
}

// showRuns is the viewer's runs of shows at a next episode, by the show's
// sort title.
func (s *HomeService) showRuns(v station.Viewer) ([]*ProgressView, error) {
	runs, err := s.progress.List(progress.Show, v.ProfileID, v.Audience)
	if err != nil {
		return nil, err
	}
	runs = slices.DeleteFunc(runs, func(r *ProgressView) bool { return r.Status != ProgressNext })
	titles := map[uid.ID]string{}
	for _, r := range runs {
		it, err := s.items.Get(r.ContainerID)
		if err != nil && !errors.Is(err, db.ErrNotFound) {
			return nil, err
		}
		if it != nil {
			titles[it.ID] = strings.ToLower(it.SortTitle)
		}
	}
	slices.SortStableFunc(runs, func(a, b *ProgressView) int {
		return cmp.Or(cmp.Compare(titles[a.ContainerID], titles[b.ContainerID]), slices.Compare(a.ContainerID[:], b.ContainerID[:]))
	})
	return runs, nil
}

// nextUp is a tile for each run, of shows and of containers, at a next item
// not in progress, latest activity first, at most homeNextUp; on a tie the
// shows come first, each kind in the order given. An item in Continue
// watching or earlier in the row is left out. One that a container is at
// too, the latest active of several, is the container's entry, even in the
// place of a show's run.
func (s *HomeService) nextUp(v station.Viewer, shows, containers []*ProgressView, resuming []HomeEntry) ([]HomeEntry, error) {
	byItem := map[uid.ID]*ProgressView{}
	for _, c := range containers {
		if c.Status == ProgressNext && byItem[c.Row.ItemID] == nil {
			byItem[c.Row.ItemID] = c
		}
	}
	seen := map[uid.ID]bool{}
	for _, en := range resuming {
		if en.Item != nil {
			seen[en.Item.ID] = true
		}
		if en.Video != nil {
			seen[en.Video.ID] = true
		}
	}
	runs := slices.Concat(shows, containers)
	slices.SortStableFunc(runs, func(a, b *ProgressView) int { return b.ActivityAt.Compare(a.ActivityAt) })
	out := []HomeEntry{}
	for _, r := range runs {
		if len(out) == homeNextUp {
			break
		}
		if r.Status != ProgressNext || seen[r.Row.ItemID] {
			continue
		}
		it, err := s.items.Get(r.Row.ItemID)
		if errors.Is(err, db.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		en, err := s.nextEntry(v, it)
		if err != nil {
			return nil, err
		}
		if en.Item == nil && en.Video == nil {
			continue
		}
		en.Container, en.run = byItem[it.ID], r
		seen[it.ID] = true
		out = append(out, en)
	}
	return out, nil
}

// nextEntry is the tile for it as a next item: a video's with the video, a
// title's with its state. Empty when it is already in progress, or a video
// the viewer may not see.
func (s *HomeService) nextEntry(v station.Viewer, it *item.Item) (HomeEntry, error) {
	if it.Kind == item.Video {
		vs, err := s.youtube.Videos(youtube.VideoFilter{ID: &it.ID, AccountID: &v.ProfileID, Audience: v.Audience})
		if err != nil || len(vs) == 0 || vs[0].PositionMs > 0 {
			return HomeEntry{}, err
		}
		return HomeEntry{Video: vs[0]}, nil
	}
	en, err := s.entry(v, it, nil)
	if err != nil || en.State != nil && en.State.PositionMs > 0 {
		return HomeEntry{}, err
	}
	return en, nil
}

// onNow is the stations the viewer sees with something on air, by name.
func (s *HomeService) onNow(v station.Viewer) ([]HomeEntry, error) {
	// List slices a kid's stations by limit, so no bound is the largest one.
	all, _, err := s.stations.List(v, "", math.MaxInt32, 0)
	if err != nil {
		return nil, err
	}
	out := []HomeEntry{}
	for _, st := range all {
		if len(out) == homeShelf {
			break
		}
		a, err := s.stations.OnAir(st, v.Audience)
		if err != nil {
			return nil, err
		}
		if a.Status == OnAir {
			out = append(out, HomeEntry{Station: st, Airing: a})
		}
	}
	return out, nil
}

// recent is Recently added: movies and shows, newest added first.
func (s *HomeService) recent(v station.Viewer) ([]HomeEntry, error) {
	var all []*item.Item
	for _, kind := range []string{item.Movie, item.Show} {
		some, err := s.items.List(item.Filter{Kind: kind, Catalog: true, Newest: true, Audience: v.Audience, Limit: homeShelf})
		if err != nil {
			return nil, err
		}
		all = append(all, some...)
	}
	// As item.Filter.Newest orders one kind.
	slices.SortFunc(all, func(a, b *item.Item) int {
		return cmp.Or(b.AddedAt.Compare(a.AddedAt), slices.Compare(b.ID[:], a.ID[:]))
	})
	return s.entries(v, all[:min(len(all), homeShelf)])
}

// showProgress is the viewer's progress through the shows of ids, none
// for no ids.
func (s *HomeService) showProgress(v station.Viewer, ids []uid.ID) ([]*watchstate.ShowProgress, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	return s.watch.ShowProgress(v.ProfileID, ids, v.Audience, -1, 0)
}

// entries is the tiles of items, a show's with the viewer's progress.
func (s *HomeService) entries(v station.Viewer, items []*item.Item) ([]HomeEntry, error) {
	var shows []uid.ID
	for _, it := range items {
		if it.Kind == item.Show {
			shows = append(shows, it.ID)
		}
	}
	progress, err := s.showProgress(v, shows)
	if err != nil {
		return nil, err
	}
	byShow := map[uid.ID]*watchstate.ShowProgress{}
	for _, p := range progress {
		byShow[p.ShowID] = p
	}
	out := []HomeEntry{}
	for _, it := range items {
		en, err := s.entry(v, it, byShow)
		if err != nil {
			return nil, err
		}
		out = append(out, en)
	}
	return out, nil
}

// entry is it's tile, with an episode's show and the viewer's state.
func (s *HomeService) entry(v station.Viewer, it *item.Item, byShow map[uid.ID]*watchstate.ShowProgress) (HomeEntry, error) {
	en := HomeEntry{Item: it, Progress: byShow[it.ID]}
	var err error
	if it.Kind == item.Episode {
		var season *item.Item
		if season, err = s.items.Get(*it.ParentID); err == nil {
			en.Show, err = s.items.Get(*season.ParentID)
		}
	}
	if err == nil {
		en.State, err = s.state(v.ProfileID, it.ID)
	}
	return en, err
}

// state is the account's state of the item, nil for none.
func (s *HomeService) state(accountID, itemID uid.ID) (*watchstate.State, error) {
	w, err := s.watch.Get(accountID, itemID)
	if errors.Is(err, db.ErrNotFound) {
		return nil, nil
	}
	return w, err
}
