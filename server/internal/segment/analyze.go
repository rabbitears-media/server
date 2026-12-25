package segment

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/rabbitears-media/server/server/internal/item"
	"github.com/rabbitears-media/server/server/internal/logstore"
	"github.com/rabbitears-media/server/server/internal/segment/detect"
	"github.com/rabbitears-media/server/server/internal/uid"
)

// Compare is how many other episodes of its season, nearest by number
// first, an episode's audio is compared with.
const Compare = 4

// Analyzer is the Skip segments task's work.
type Analyzer struct {
	Repo *Repo
	// On reports the server's skip segments setting.
	On func() (bool, error)
	// Chapters lists a file's chapters.
	Chapters func(fileID uid.ID) ([]detect.Chapter, error)
	// Read fingerprints a file's audio; detect.Read unless a test sets it.
	Read func(ctx context.Context, path string, stream int, durationMs int64) (*detect.Print, error)
}

// Run analyzes the files Pending lists, a season's episodes together: an
// episode's intro and credits are those a chapter title names, else what
// its audio shares with the Compare nearest other episodes, a movie's
// those a chapter title names. Before each file after the first it stops
// if yield reports, and then reports more: the files left are Pending's
// next time; or if the setting is off. A file whose audio cannot be read
// is recorded and left out until it changes; one not on disk is passed
// over. While the setting is off it does nothing.
func (a *Analyzer) Run(ctx context.Context, progress func(float64), yield func() bool) (string, bool, error) {
	on, err := a.On()
	if err != nil {
		return "", false, err
	}
	if !on {
		return "Off in Settings", false, nil
	}
	files, err := a.Repo.Pending(Compare)
	if err != nil {
		return "", false, err
	}
	var season *uid.ID
	var episodes []*File
	prints := map[uid.ID]*detect.Print{}
	done, intros, credits, failed, more := 0, 0, 0, 0, false
	for i, f := range files {
		if err := ctx.Err(); err != nil {
			return "", false, err
		}
		if i > 0 {
			if more = yield != nil && yield(); more {
				break
			}
			if on, err = a.On(); err != nil {
				return "", false, err
			}
			if !on {
				break
			}
		}
		if f.SeasonID != nil && (season == nil || *season != *f.SeasonID) {
			season, prints = f.SeasonID, map[uid.ID]*detect.Print{}
			if episodes, err = a.Repo.Season(*f.SeasonID); err != nil {
				return "", false, err
			}
		}
		if _, err := os.Stat(f.Path); err != nil {
			continue // a failure recorded now would outlast the outage
		}
		var others []*File
		if f.ItemKind == item.Episode && f.SeasonID != nil {
			others = nearest(f, episodes)
		}
		chs, err := a.Chapters(f.ID)
		if err != nil {
			return "", false, err
		}
		segs, err := a.analyze(ctx, f, chs, others, prints)
		if err != nil && ctx.Err() != nil {
			return "", false, ctx.Err()
		}
		if err != nil {
			failed++
			logstore.Log("scan").Warn("Skip segments failed", "path", f.Path, "err", err)
			err = a.Repo.Failed(f.ID, f.FileModifiedAt)
		} else {
			for _, s := range segs {
				switch s.Kind {
				case Intro:
					intros++
				case Credits:
					credits++
				}
			}
			err = a.Repo.Put(f.ID, f.FileModifiedAt, len(others), segs)
		}
		// The file's title was deleted while it was analyzed.
		if err != nil && !a.Repo.gone(f.ID) {
			return "", false, err
		}
		done++
		if progress != nil {
			progress(float64(i+1) / float64(len(files)))
		}
	}
	return summary(done, intros, credits, failed, more), more, nil
}

// nearest is up to Compare other episodes of f's season, nearest by
// number, then the earlier.
func nearest(f *File, episodes []*File) []*File {
	others := slices.DeleteFunc(slices.Clone(episodes), func(o *File) bool { return o.ItemID == f.ItemID || o.ID == f.ID })
	dist := func(o *File) int { return max(o.Episode-f.Episode, f.Episode-o.Episode) }
	slices.SortStableFunc(others, func(x, y *File) int { return cmp.Or(cmp.Compare(dist(x), dist(y)), cmp.Compare(x.Episode, y.Episode)) })
	return others[:min(len(others), Compare)]
}

// analyze is f's segments: those its chapter titles name, and of an
// episode with others, each kind they leave out that its audio shares
// with them. It fails only when f's own audio cannot be read; another
// episode's that cannot be is left out. Its audio is compared only when at
// least two others, or the only other, can be read: one alone of several
// could share a recap's clip with it.
func (a *Analyzer) analyze(ctx context.Context, f *File, chs []detect.Chapter, others []*File, prints map[uid.ID]*detect.Print) ([]*Segment, error) {
	intro, credits := detect.FromChapters(chs, f.DurationMs)
	var segs []*Segment
	add := func(kind, source string, s *detect.Span) {
		if s != nil {
			segs = append(segs, &Segment{Kind: kind, StartMs: s.StartMs, EndMs: s.EndMs, Source: source})
		}
	}
	add(Intro, Chapter, intro)
	add(Credits, Chapter, credits)
	if len(others) == 0 || intro != nil && credits != nil {
		return segs, nil
	}
	own, err := a.print(ctx, f, prints)
	if err != nil {
		return nil, err
	}
	var theirs []*detect.Print
	for _, o := range others {
		p, err := a.print(ctx, o, prints)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			logstore.Log("scan").Warn("Skip segments could not read an episode to compare with", "path", o.Path, "err", err)
			continue
		}
		theirs = append(theirs, p)
	}
	if len(theirs) < min(2, len(others)) {
		return segs, nil
	}
	if intro == nil {
		if s, ok := detect.Intro(own, theirs); ok {
			add(Intro, Audio, &s)
		}
	}
	if credits == nil {
		if s, ok := detect.Credits(own, theirs); ok {
			add(Credits, Audio, &s)
		}
	}
	return segs, nil
}

// print is f's fingerprint, read once per season.
func (a *Analyzer) print(ctx context.Context, f *File, prints map[uid.ID]*detect.Print) (*detect.Print, error) {
	if p := prints[f.ID]; p != nil {
		return p, nil
	}
	read := a.Read
	if read == nil {
		read = detect.Read
	}
	p, err := read(ctx, f.Path, f.AudioStream, f.DurationMs)
	if err == nil {
		prints[f.ID] = p
	}
	return p, err
}

// summary is "4 files, 3 intros, 2 credits, 1 failed, more to do", the
// failures and more only when there are some.
func summary(done, intros, credits, failed int, more bool) string {
	parts := []string{plural(done, "file"), plural(intros, "intro"), fmt.Sprintf("%d credits", credits)}
	if failed > 0 {
		parts = append(parts, fmt.Sprintf("%d failed", failed))
	}
	if more {
		parts = append(parts, "more to do")
	}
	return strings.Join(parts, ", ")
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
