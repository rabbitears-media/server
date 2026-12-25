package scan

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rabbitears-media/server/server/internal/library"
	"github.com/rabbitears-media/server/server/internal/segment"
	"github.com/rabbitears-media/server/server/internal/segment/detect"
	"github.com/rabbitears-media/server/server/internal/uid"
)

// The Skip segments task's work over the scanned fixtures/segments library
// finds each Signal Hill episode's intro and credits as the fixtures lay
// them out, within a second, Chapter Bay's from its chapters, and nothing
// in Tidewater (a shared ident too short for an intro), Lantern Row (one
// episode) or the movie; analyzed again, it has nothing to do.
func TestSkipSegmentsOverAScannedLibrary(t *testing.T) {
	e := newEnv(t, library.TV, "")
	copyFixtures(t, filepath.Join("segments", "TV"), e.root)
	var movieRoot string
	movies := e.addLibrary(library.Movies, func(root string) {
		movieRoot = root
		copyFixtures(t, filepath.Join("segments", "Movies"), root)
	})
	e.mustScan()
	if _, err := e.s.Scan(context.Background(), movies, nil); err != nil {
		t.Fatal(err)
	}
	a := &segment.Analyzer{Repo: segment.New(e.d), On: func() (bool, error) { return true, nil },
		Chapters: func(id uid.ID) ([]detect.Chapter, error) {
			cs, err := e.files.Chapters(id)
			out := make([]detect.Chapter, len(cs))
			for i, c := range cs {
				out[i] = detect.Chapter{StartMs: c.StartMs, EndMs: c.EndMs, Title: c.Title}
			}
			return out, err
		}}
	start := time.Now()
	sum, more, err := a.Run(context.Background(), nil, nil)
	if err != nil || more || sum != "11 files, 6 intros, 6 credits" {
		t.Fatalf("%q %v %v", sum, more, err)
	}
	t.Logf("11 files analyzed in %v", time.Since(start).Round(time.Millisecond))

	type span struct{ start, end int64 }
	want := map[string][2]*span{
		"Signal Hill/Season 01/Signal Hill - S01E01.mkv":        {{0, 36_000}, {155_000, 180_000}},
		"Signal Hill/Season 01/Signal Hill - S01E02.mkv":        {{7_300, 43_300}, {158_300, 183_300}},
		"Signal Hill/Season 01/Signal Hill - S01E03.mkv":        {{24_650, 60_650}, {150_650, 175_650}},
		"Signal Hill/Season 01/Signal Hill - S01E05.mkv":        {{18_850, 42_850}, {157_850, 182_850}},
		"Signal Hill/Season 01/Signal Hill - S01E06.mkv":        {{11_100, 47_100}, {160_100, 185_100}},
		"Chapter Bay/Season 01/Chapter Bay - S01E01.mkv":        {{8_000, 38_000}, {110_000, 140_000}},
		"Tidewater/Season 01/Tidewater - S01E01.mkv":            {},
		"Tidewater/Season 01/Tidewater - S01E02.mkv":            {},
		"Tidewater/Season 01/Tidewater - S01E03.mkv":            {},
		"Lantern Row/Season 01/Lantern Row - S01E01.mkv":        {},
		"../movies/Quiet Harbor (2024)/Quiet Harbor (2024).mkv": {},
	}
	near := func(a, b int64) bool { return max(a-b, b-a) <= 1000 }
	for name, w := range want {
		path := filepath.Join(e.root, name)
		if dir, ok := strings.CutPrefix(name, "../movies/"); ok {
			path = filepath.Join(movieRoot, dir)
		}
		f, err := e.files.FileByPath(path)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		segs, err := a.Repo.ForFile(f.ID)
		if err != nil {
			t.Fatal(err)
		}
		got := [2]*segment.Segment{}
		for _, s := range segs {
			got[map[string]int{segment.Intro: 0, segment.Credits: 1}[s.Kind]] = s
		}
		for i, kind := range []string{"intro", "credits"} {
			switch g := got[i]; {
			case w[i] == nil && g != nil:
				t.Errorf("%s: %s %d-%d, want none", name, kind, g.StartMs, g.EndMs)
			case w[i] != nil && g == nil:
				t.Errorf("%s: no %s, want %d-%d", name, kind, w[i].start, w[i].end)
			case w[i] != nil && (!near(g.StartMs, w[i].start) || !near(g.EndMs, w[i].end)):
				t.Errorf("%s: %s %d-%d, want %d-%d", name, kind, g.StartMs, g.EndMs, w[i].start, w[i].end)
			}
		}
	}
	if sum, more, err := a.Run(context.Background(), nil, nil); err != nil || more || sum != "0 files, 0 intros, 0 credits" {
		t.Fatalf("again: %q %v %v", sum, more, err)
	}
}
