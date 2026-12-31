package service_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rabbitears-media/server/server/internal/db/seed"
	"github.com/rabbitears-media/server/server/internal/service"
	"github.com/rabbitears-media/server/server/internal/tmdb"
)

// fakeFeeds stands in for TMDB's discovery calls on top of fakeTitles.
type fakeFeeds struct {
	*fakeTitles
	mu        sync.Mutex
	feeds     map[string][]tmdb.Title
	failing   map[string]bool
	searches  []tmdb.Title
	parts     map[int64][]tmdb.Title
	down      bool
	calls     int
	refreshes int
}

func (f *fakeFeeds) Feed(_ context.Context, feed string, _ time.Time, refresh bool) ([]tmdb.Title, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if refresh {
		f.refreshes++
	}
	if f.down || f.failing[feed] {
		return nil, tmdb.ErrUnavailable
	}
	return f.feeds[feed], nil
}

func (f *fakeFeeds) SearchTitles(context.Context, string, int) ([]tmdb.Title, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.down {
		return nil, 0, tmdb.ErrUnavailable
	}
	return f.searches, 3, nil
}

func (f *fakeFeeds) CollectionParts(_ context.Context, id int64) ([]tmdb.Title, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.down {
		return nil, tmdb.ErrUnavailable
	}
	parts, ok := f.parts[id]
	if !ok {
		return nil, tmdb.ErrNotFound
	}
	return parts, nil
}

// storedImages writes the file it is asked for, as the image cache does.
type storedImages struct{}

func (storedImages) CacheImage(_ context.Context, dir, size, path string) (string, error) {
	dest := filepath.Join(dir, size, path)
	if err := os.MkdirAll(filepath.Dir(dest), 0o750); err != nil {
		return "", err
	}
	return dest, os.WriteFile(dest, []byte(size+path), 0o600)
}

type discEnv struct {
	*reqEnv
	d        *service.DiscoverService
	src      *fakeFeeds
	images   string
	respDir  string
	musicDir string
}

func newDiscEnv(t *testing.T) *discEnv {
	t.Helper()
	e := &discEnv{reqEnv: newReqEnv(t), images: t.TempDir(), respDir: t.TempDir(), musicDir: t.TempDir()}
	e.titles.movies[101] = &tmdb.TitleDetails{Title: tmdb.Title{Kind: "movie", ID: 101, Name: "Heist"}}
	e.titles.movies[102] = &tmdb.TitleDetails{Title: tmdb.Title{Kind: "movie", ID: 102, Name: "Idle"}}
	e.titles.shows[lost] = &tmdb.TitleDetails{Title: tmdb.Title{Kind: "show", ID: lost, Name: "Lost"}, TVDBID: 81189,
		Seasons: []tmdb.SeasonRef{{Number: 1, Name: "One", Episodes: 8}, {Number: 2, Name: "Two", Episodes: 9}, {Number: 3, Name: "Three", Episodes: 10}}}
	e.src = &fakeFeeds{fakeTitles: e.titles, feeds: map[string][]tmdb.Title{}, failing: map[string]bool{},
		parts: map[int64][]tmdb.Title{}}
	e.d = service.NewDiscoverService(e.s, e.set)
	e.d.Source, e.d.Images, e.d.ImageDir, e.d.ResponseDir = e.src, storedImages{}, e.images, e.respDir
	e.d.MusicBrainzDir = e.musicDir
	return e
}

func movie(id int64, name string) tmdb.Title { return tmdb.Title{Kind: "movie", ID: id, Name: name} }

func TestRowsAttachStatus(t *testing.T) {
	e := newDiscEnv(t)
	e.libraryMovie(dune)
	e.create(e.ann, "movie", 101)
	e.src.feeds["trending"] = []tmdb.Title{movie(dune, "Dune"), movie(101, "Heist"), movie(102, "Idle")}
	rows, err := e.d.Rows(t.Context(), e.ann.Profile.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != len(tmdb.Feeds) || rows[0].ID != "trending" || len(rows[0].Titles) != 3 {
		t.Fatalf("%+v", rows)
	}
	lib, mine, neither := rows[0].Titles[0], rows[0].Titles[1], rows[0].Titles[2]
	if lib.Status.ItemID == nil || lib.Status.Request != nil {
		t.Errorf("library title: %+v", lib.Status)
	}
	if mine.Status.Request == nil || !mine.Status.Mine || mine.Status.ItemID != nil {
		t.Errorf("requested by the caller: %+v", mine.Status)
	}
	if neither.Status.ItemID != nil || neither.Status.Request != nil || neither.Status.Mine {
		t.Errorf("neither: %+v", neither.Status)
	}
	rows, err = e.d.Rows(t.Context(), e.bo.Profile.ID)
	if err != nil || rows[0].Titles[1].Status.Mine || rows[0].Titles[1].Status.Request == nil {
		t.Errorf("another adult is no requester of it: %+v %v", rows[0].Titles[1].Status, err)
	}
}

func TestRowsSkipFailedFeed(t *testing.T) {
	e := newDiscEnv(t)
	e.src.failing["popular_shows"] = true
	rows, err := e.d.Rows(t.Context(), e.ann.Profile.ID)
	if err != nil || len(rows) != len(tmdb.Feeds)-1 {
		t.Fatalf("%d rows, %v", len(rows), err)
	}
	for _, r := range rows {
		if r.ID == "popular_shows" {
			t.Error("the failed feed is answered")
		}
	}
	e.src.down = true
	if _, err := e.d.Rows(t.Context(), e.ann.Profile.ID); !errors.Is(err, tmdb.ErrUnavailable) {
		t.Errorf("every feed failing is an error, not no rows: %v", err)
	}
}

func TestDetailsMarksSeasons(t *testing.T) {
	e := newDiscEnv(t)
	e.libraryShow(lost, 1)
	e.create(e.ann, "show", lost, 2)
	got, err := e.d.Details(t.Context(), e.ann.Profile.ID, "show", lost)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Seasons) != 3 || got.Name != "Lost" {
		t.Fatalf("%+v", got)
	}
	for i, want := range []struct{ available, requested bool }{{true, false}, {false, true}, {false, false}} {
		if s := got.Seasons[i]; s.Available != want.available || s.Requested != want.requested || s.Number != i+1 {
			t.Errorf("season %d: %+v", i+1, s)
		}
	}
	if got.Status.Request == nil || !got.Status.Mine || got.Status.ItemID == nil {
		t.Errorf("%+v", got.Status)
	}
	if _, err := e.d.Details(t.Context(), e.ann.Profile.ID, "movie", 999); !errors.Is(err, tmdb.ErrNotFound) {
		t.Errorf("%v", err)
	}
}

func TestDetailsListsCollectionWithStatus(t *testing.T) {
	e := newDiscEnv(t)
	saga := &tmdb.CollectionRef{ID: 900, Name: "Saga Collection"}
	e.titles.movies[101].Collection, e.titles.movies[102].Collection = saga, saga
	e.titles.movies[101].ReleaseDate, e.titles.movies[102].ReleaseDate = "2015-01-01", "2010-01-01"
	// TMDB lists the parts in no particular order and may leave one out.
	e.src.parts[900] = []tmdb.Title{{Kind: "movie", ID: 103, Name: "Unannounced"}, {Kind: "movie", ID: 102, Name: "Idle", ReleaseDate: "2010-01-01"},
		{Kind: "movie", ID: dune, Name: "Dune", ReleaseDate: "2012-01-01"}}
	e.libraryMovie(dune)
	e.create(e.ann, "movie", 102)
	got, err := e.d.Details(t.Context(), e.ann.Profile.ID, "movie", 101)
	if err != nil || got.Collection == nil {
		t.Fatalf("%+v %v", got, err)
	}
	if got.Collection.ID != 900 || got.Collection.Name != "Saga Collection" {
		t.Errorf("%+v", got.Collection)
	}
	var ids []int64
	for _, p := range got.Collection.Parts {
		ids = append(ids, p.ID)
	}
	if !slices.Equal(ids, []int64{102, dune, 101, 103}) {
		t.Fatalf("oldest first, the movie itself added, undated last: %v", ids)
	}
	idle, d, heist, unannounced := got.Collection.Parts[0], got.Collection.Parts[1], got.Collection.Parts[2], got.Collection.Parts[3]
	if idle.Status.Request == nil || !idle.Status.Mine || idle.Status.ItemID != nil {
		t.Errorf("requested part: %+v", idle.Status)
	}
	if d.Status.ItemID == nil || d.Status.Request != nil {
		t.Errorf("library part: %+v", d.Status)
	}
	if heist.Status.ItemID != nil || heist.Status.Request != nil || unannounced.Status.Request != nil {
		t.Errorf("open parts: %+v %+v", heist.Status, unannounced.Status)
	}

	e.src.down = true
	if got, err := e.d.Details(t.Context(), e.ann.Profile.ID, "movie", 102); err != nil || got.Collection != nil {
		t.Errorf("a collection TMDB cannot list is left out: %+v %v", got.Collection, err)
	}
	e.src.down = false
	if got, err := e.d.Details(t.Context(), e.ann.Profile.ID, "movie", dune); err != nil || got.Collection != nil {
		t.Errorf("a movie in no collection has none: %+v %v", got.Collection, err)
	}
	if got, err := e.d.Details(t.Context(), e.ann.Profile.ID, "show", lost); err != nil || got.Collection != nil {
		t.Errorf("a show has none: %+v %v", got.Collection, err)
	}
}

func TestSearchAttachesStatus(t *testing.T) {
	e := newDiscEnv(t)
	e.create(e.ann, "movie", 101)
	e.src.searches = []tmdb.Title{movie(101, "Heist")}
	titles, pages, err := e.d.Search(t.Context(), e.ann.Profile.ID, "heist", 1)
	if err != nil || pages != 3 || len(titles) != 1 || !titles[0].Status.Mine {
		t.Fatalf("%+v %d %v", titles, pages, err)
	}
	e.set.on = false
	if _, _, err := e.d.Search(t.Context(), e.ann.Profile.ID, "heist", 1); !errors.Is(err, service.ErrRequestsOff) {
		t.Errorf("%v", err)
	}
}

// aged makes a file under dir of the given age.
func aged(t *testing.T, dir, name string, age time.Duration) string {
	t.Helper()
	p := filepath.Join(dir, name)
	seed.Must(t, os.MkdirAll(filepath.Dir(p), 0o750))
	seed.Must(t, os.WriteFile(p, []byte("x"), 0o600))
	at := time.Now().Add(-age)
	seed.Must(t, os.Chtimes(p, at, at))
	return p
}

func gone(t *testing.T, p string) bool {
	t.Helper()
	_, err := os.Stat(p)
	return errors.Is(err, os.ErrNotExist)
}

func TestRefreshFetchesImagesAndPrunes(t *testing.T) {
	e := newDiscEnv(t)
	e.src.feeds["trending"] = []tmdb.Title{{Kind: "movie", ID: dune, Name: "Dune", PosterPath: "/dune.jpg", BackdropPath: "/dune-wide.jpg"}}
	e.src.feeds["popular_movies"] = e.src.feeds["trending"] // one title in two feeds is fetched once
	oldImage := aged(t, e.images, "w500/old.jpg", 40*24*time.Hour)
	oldResponse := aged(t, e.respDir, "old.json", 8*24*time.Hour)
	freshResponse := aged(t, e.respDir, "fresh.json", time.Hour)
	oldMusic := aged(t, e.musicDir, "old.json", 8*24*time.Hour)
	freshMusic := aged(t, e.musicDir, "fresh.json", time.Hour)

	sum, err := e.d.Refresh(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"w500/dune.jpg", "w1280/dune-wide.jpg"} {
		if _, err := os.Stat(filepath.Join(e.images, p)); err != nil {
			t.Errorf("%s not stored: %v", p, err)
		}
	}
	if !gone(t, oldImage) || !gone(t, oldResponse) || !gone(t, oldMusic) || gone(t, freshResponse) || gone(t, freshMusic) {
		t.Error("the old files go, the fresh ones stay")
	}
	for _, want := range []string{"5 feeds refreshed", "2 images stored", "3 cached files removed"} {
		if !strings.Contains(sum, want) {
			t.Errorf("%q not in %q", want, sum)
		}
	}
	if e.src.refreshes != len(tmdb.Feeds) {
		t.Errorf("%d forced refreshes, want one per feed", e.src.refreshes)
	}
}

func TestRefreshOffOnlyPrunes(t *testing.T) {
	e := newDiscEnv(t)
	e.set.on = false
	oldImage := aged(t, e.images, "w500/old.jpg", 40*24*time.Hour)
	oldResponse := aged(t, e.respDir, "old.json", 8*24*time.Hour)
	sum, err := e.d.Refresh(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if e.src.calls != 0 {
		t.Errorf("%d upstream calls with requests off", e.src.calls)
	}
	if !gone(t, oldImage) || !gone(t, oldResponse) {
		t.Error("the old files remain")
	}
	if !strings.HasPrefix(sum, "Requests are off") || !strings.Contains(sum, "2 cached files removed") {
		t.Errorf("%q", sum)
	}
}

func TestRefreshReportsFailedFeedAfterPruning(t *testing.T) {
	e := newDiscEnv(t)
	e.src.failing["trending"] = true
	old := aged(t, e.respDir, "old.json", 8*24*time.Hour)
	sum, err := e.d.Refresh(t.Context())
	if !errors.Is(err, tmdb.ErrUnavailable) || !gone(t, old) || !strings.Contains(sum, "4 feeds refreshed") {
		t.Fatalf("%q %v", sum, err)
	}
}
