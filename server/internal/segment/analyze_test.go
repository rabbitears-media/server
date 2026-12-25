package segment_test

import (
	"context"
	"errors"
	"math/rand/v2"
	"os"
	"slices"
	"testing"

	"github.com/rabbitears-media/server/server/internal/db/seed"
	"github.com/rabbitears-media/server/server/internal/item"
	"github.com/rabbitears-media/server/server/internal/mediafile"
	"github.com/rabbitears-media/server/server/internal/segment"
	"github.com/rabbitears-media/server/server/internal/segment/detect"
	"github.com/rabbitears-media/server/server/internal/uid"
)

const durationMs = 1_200_000

// fakePrint is a 20-minute file's fingerprint, its frames random but for
// those of shared, the same in every file that has it, from 10 s to 40 s.
func fakePrint(n uint64, shared []uint32) *detect.Print {
	r := rand.New(rand.NewPCG(n, n)) //nolint:gosec // seeded, so a print repeats
	frames := func(n int) []uint32 {
		out := make([]uint32, n)
		for i := range out {
			out[i] = r.Uint32() | 1
		}
		return out
	}
	p := &detect.Print{DurationMs: durationMs, Head: frames(2400), TailStartMs: durationMs - 300_000, Tail: frames(2400)}
	if shared != nil {
		copy(p.Head[80:], shared)
	}
	return p
}

type analyzerLib struct {
	*lib
	repo   *segment.Repo
	prints map[string]*detect.Print // by path; any other path fails to read
	season *item.Item
	tv     uid.ID
}

func newAnalyzerLib(t *testing.T) *analyzerLib {
	l := newLib(t)
	l.dir = t.TempDir()
	tv := seed.Library(t, l.d, "tv")
	show := l.item(&item.Item{LibraryID: tv.ID, Kind: item.Show, ParsedTitle: "Show"})
	season := l.item(&item.Item{LibraryID: tv.ID, ParentID: &show.ID, Kind: item.Season, ParsedTitle: "Show", SeasonNumber: new(1)})
	return &analyzerLib{lib: l, repo: segment.New(l.d), prints: map[string]*detect.Print{}, season: season, tv: tv.ID}
}

// episode is episode n's file, on disk unless gone, its audio print p, or
// unreadable when p is nil.
func (l *analyzerLib) episode(n int, p *detect.Print, gone bool) *mediafile.File {
	l.t.Helper()
	f := l.file(l.item(&item.Item{LibraryID: l.tv, ParentID: &l.season.ID, Kind: item.Episode, ParsedTitle: "Show", EpisodeNumber: new(n)}), 1)
	if !gone {
		seed.Must(l.t, os.WriteFile(f.Path, nil, 0o600))
	}
	if p != nil {
		l.prints[f.Path] = p
	}
	return f
}

func (l *analyzerLib) analyzer(on func() (bool, error), chapters func(uid.ID) ([]detect.Chapter, error)) *segment.Analyzer {
	if chapters == nil {
		chapters = func(uid.ID) ([]detect.Chapter, error) { return nil, nil }
	}
	return &segment.Analyzer{Repo: l.repo, On: on, Chapters: chapters,
		Read: func(_ context.Context, path string, _ int, _ int64) (*detect.Print, error) {
			if p := l.prints[path]; p != nil {
				return p, nil
			}
			return nil, errors.New("unreadable")
		}}
}

func (l *analyzerLib) pending() []uid.ID {
	l.t.Helper()
	fs, err := l.repo.Pending(segment.Compare)
	seed.Must(l.t, err)
	return ids(fs)
}

func (l *analyzerLib) segments(f *mediafile.File) []*segment.Segment {
	l.t.Helper()
	segs, err := l.repo.ForFile(f.ID)
	seed.Must(l.t, err)
	return segs
}

func on() (bool, error) { return true, nil }

func sharedFrames() []uint32 {
	return fakePrint(1000, nil).Head[:240]
}

// Run records each episode's intro from the audio it shares with the
// readable others, the failure of one whose own audio cannot be read, and
// nothing of one not on disk.
func TestAnalyzerRun(t *testing.T) {
	l := newAnalyzerLib(t)
	shared := sharedFrames()
	e1 := l.episode(1, fakePrint(1, shared), false)
	e2 := l.episode(2, fakePrint(2, shared), false)
	e3 := l.episode(3, nil, false)
	e4 := l.episode(4, fakePrint(4, shared), false)
	e5 := l.episode(5, nil, true)

	sum, more, err := l.analyzer(on, nil).Run(t.Context(), nil, nil)
	seed.Must(t, err)
	if sum != "4 files, 3 intros, 0 credits, 1 failed" || more {
		t.Fatalf("summary %q more %v", sum, more)
	}
	for _, f := range []*mediafile.File{e1, e2, e4} {
		segs := l.segments(f)
		if len(segs) != 1 || segs[0].Kind != segment.Intro || segs[0].Source != segment.Audio ||
			abs(segs[0].StartMs-10_000) > 1000 || abs(segs[0].EndMs-40_000) > 1000 {
			t.Fatalf("intro of %s: %+v", f.Path, segs)
		}
	}
	if got := l.pending(); !slices.Equal(got, []uid.ID{e5.ID}) {
		t.Fatalf("only the file not on disk is left: %v", got)
	}
	if segs := l.segments(e3); len(segs) != 0 {
		t.Fatalf("an unreadable file has none: %+v", segs)
	}
}

// One readable other of several is too few to tell an intro from a clip
// they alone share.
func TestAnalyzerNeedsTwoOthers(t *testing.T) {
	l := newAnalyzerLib(t)
	shared := sharedFrames()
	e1 := l.episode(1, fakePrint(1, shared), false)
	l.episode(2, fakePrint(2, shared), false)
	l.episode(3, nil, false)

	sum, _, err := l.analyzer(on, nil).Run(t.Context(), nil, nil)
	seed.Must(t, err)
	if sum != "3 files, 0 intros, 0 credits, 1 failed" {
		t.Fatalf("summary %q", sum)
	}
	if segs := l.segments(e1); len(segs) != 0 {
		t.Fatalf("no intro from one other: %+v", segs)
	}
}

// Run does nothing while the setting is off, stops when it is turned off
// or yield reports, leaving the rest pending, and fails without recording
// a failure when chapters cannot be read.
func TestAnalyzerStops(t *testing.T) {
	l := newAnalyzerLib(t)
	shared := sharedFrames()
	e1 := l.episode(1, fakePrint(1, shared), false)
	e2 := l.episode(2, fakePrint(2, shared), false)
	e3 := l.episode(3, fakePrint(3, shared), false)
	all := []uid.ID{e1.ID, e2.ID, e3.ID}

	sum, more, err := l.analyzer(func() (bool, error) { return false, nil }, nil).Run(t.Context(), nil, nil)
	seed.Must(t, err)
	if sum != "Off in Settings" || more || !slices.Equal(l.pending(), all) {
		t.Fatalf("off: %q %v %v", sum, more, l.pending())
	}

	broken := errors.New("database is locked")
	_, _, err = l.analyzer(on, func(uid.ID) ([]detect.Chapter, error) { return nil, broken }).Run(t.Context(), nil, nil)
	if !errors.Is(err, broken) || !slices.Equal(l.pending(), all) {
		t.Fatalf("chapters failing: %v %v", err, l.pending())
	}

	sum, more, err = l.analyzer(on, nil).Run(t.Context(), nil, func() bool { return true })
	seed.Must(t, err)
	if sum != "1 file, 1 intro, 0 credits, more to do" || !more || !slices.Equal(l.pending(), all[1:]) {
		t.Fatalf("yielding: %q %v %v", sum, more, l.pending())
	}

	calls := 0
	turnedOff := func() (bool, error) { calls++; return calls == 1, nil }
	sum, more, err = l.analyzer(turnedOff, nil).Run(t.Context(), nil, nil)
	seed.Must(t, err)
	if sum != "1 file, 1 intro, 0 credits" || more || !slices.Equal(l.pending(), all[2:]) {
		t.Fatalf("turned off: %q %v %v", sum, more, l.pending())
	}
}

func abs(n int64) int64 { return max(n, -n) }
