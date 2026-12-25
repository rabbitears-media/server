package segment_test

import (
	"database/sql"
	"slices"
	"testing"
	"time"

	"github.com/rabbitears-media/server/server/internal/db/dbtest"
	"github.com/rabbitears-media/server/server/internal/db/seed"
	"github.com/rabbitears-media/server/server/internal/item"
	"github.com/rabbitears-media/server/server/internal/mediafile"
	"github.com/rabbitears-media/server/server/internal/segment"
	"github.com/rabbitears-media/server/server/internal/uid"
)

var stamp = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

type lib struct {
	t     *testing.T
	d     *sql.DB
	items *item.Repo
	files *mediafile.Repo
	dir   string // where files are said to be
}

func newLib(t *testing.T) *lib {
	d := dbtest.Open(t)
	return &lib{t, d, item.New(d), mediafile.New(d), "/media"}
}

func (l *lib) item(it *item.Item) *item.Item {
	l.t.Helper()
	seed.Must(l.t, l.items.Create(it))
	return it
}

// file is a probed file of it, its audio tracks at the stream indexes
// given, the last the default.
func (l *lib) file(it *item.Item, audio ...int) *mediafile.File {
	l.t.Helper()
	probed := stamp
	f := &mediafile.File{ItemID: &it.ID, Path: l.dir + "/" + it.ID.String() + ".mkv", SizeBytes: 1, FileModifiedAt: stamp,
		DurationMs: new(int64(1_200_000)), ProbedAt: &probed}
	seed.Must(l.t, l.files.CreateFile(f))
	var ts []*mediafile.Track
	for i, s := range audio {
		ts = append(ts, &mediafile.Track{StreamIndex: s, Kind: "audio", Codec: "aac", IsDefault: i == len(audio)-1})
	}
	seed.Must(l.t, l.files.ReplaceTracks(f.ID, ts))
	return f
}

func ids(fs []*segment.File) []uid.ID {
	out := []uid.ID{}
	for _, f := range fs {
		out = append(out, f.ID)
	}
	return out
}

// Pending lists the episodes and movies to analyze, by season and episode,
// and leaves out what cannot be analyzed and what was analyzed against as
// many other episodes as there are, up to the limit, until a file changes.
func TestPending(t *testing.T) {
	l := newLib(t)
	tv := seed.Library(t, l.d, "tv")
	show := l.item(&item.Item{LibraryID: tv.ID, Kind: item.Show, ParsedTitle: "Show"})
	season := l.item(&item.Item{LibraryID: tv.ID, ParentID: &show.ID, Kind: item.Season, ParsedTitle: "Show", SeasonNumber: new(1)})
	ep := func(n int) *item.Item {
		return l.item(&item.Item{LibraryID: tv.ID, ParentID: &season.ID, Kind: item.Episode, ParsedTitle: "Show", EpisodeNumber: new(n)})
	}
	e4, e1, e2 := l.file(ep(4), 1), l.file(ep(1), 2, 1), l.file(ep(2), 1)
	gone := l.file(ep(3), 1)
	seed.Must(t, l.files.SetMissing(gone, &stamp))
	l.file(ep(6)) // no audio
	unprobed := l.file(ep(7), 1)
	unprobed.ProbedAt = nil
	seed.Must(t, l.files.UpdateFile(unprobed))
	movie := l.file(seed.Movie(t, l.d, seed.Library(t, l.d, "movies").ID, "Film"), 1)
	repo := segment.New(l.d)

	pending := func() []uid.ID {
		t.Helper()
		fs, err := repo.Pending(segment.Compare)
		seed.Must(t, err)
		return ids(fs)
	}
	if got := pending(); !slices.Equal(got, []uid.ID{e1.ID, e2.ID, e4.ID, movie.ID}) {
		t.Fatalf("by episode, movies last: %v", got)
	}
	fs, err := repo.Season(season.ID)
	seed.Must(t, err)
	if !slices.Equal(ids(fs), []uid.ID{e1.ID, e2.ID, e4.ID}) || fs[0].AudioStream != 1 || fs[0].Episode != 1 || *fs[0].SeasonID != season.ID {
		t.Fatalf("the season, its default audio track: %v %+v", ids(fs), fs[0])
	}

	seed.Must(t, repo.Put(e1.ID, stamp, 2, nil))
	seed.Must(t, repo.Put(e2.ID, stamp, 1, nil))
	seed.Must(t, repo.Failed(e4.ID, stamp))
	seed.Must(t, repo.Put(movie.ID, stamp, 0, nil))
	if got := pending(); !slices.Equal(got, []uid.ID{e2.ID}) {
		t.Fatalf("only the episode compared with fewer than the 2 others: %v", got)
	}
	e5 := l.file(ep(5), 1)
	if got := pending(); !slices.Equal(got, []uid.ID{e1.ID, e2.ID, e5.ID}) {
		t.Fatalf("a new episode, and those it adds one to compare with: %v", got)
	}

	e4.FileModifiedAt = stamp.Add(time.Hour)
	seed.Must(t, l.files.UpdateFile(e4))
	movieAt := stamp.Add(time.Minute)
	movie.FileModifiedAt = movieAt
	seed.Must(t, l.files.UpdateFile(movie))
	if got := pending(); !slices.Equal(got, []uid.ID{e1.ID, e2.ID, e4.ID, e5.ID, movie.ID}) {
		t.Fatalf("a changed file, failed or not: %v", got)
	}
}

// Put keeps a kind's row and id, rewriting it only when it moves, and
// deletes the kinds it lacks; Failed deletes every one.
func TestPutKeepsRows(t *testing.T) {
	l := newLib(t)
	f := l.file(seed.Movie(t, l.d, seed.Library(t, l.d, "movies").ID, "Film"), 1)
	repo := segment.New(l.d)
	put := func(segs ...*segment.Segment) []*segment.Segment {
		t.Helper()
		seed.Must(t, repo.Put(f.ID, stamp, 0, segs))
		got, err := repo.ForFile(f.ID)
		seed.Must(t, err)
		return got
	}
	first := put(&segment.Segment{Kind: segment.Credits, StartMs: 1_100_000, EndMs: 1_200_000, Source: segment.Audio},
		&segment.Segment{Kind: segment.Intro, StartMs: 5_000, EndMs: 35_000, Source: segment.Chapter})
	if len(first) != 2 || first[0].Kind != segment.Intro || first[0].StartMs != 5_000 || first[1].Kind != segment.Credits {
		t.Fatalf("by start: %+v", first)
	}
	same := put(&segment.Segment{Kind: segment.Intro, StartMs: 5_000, EndMs: 35_000, Source: segment.Chapter},
		&segment.Segment{Kind: segment.Credits, StartMs: 1_100_000, EndMs: 1_200_000, Source: segment.Audio})
	if *same[0] != *first[0] || *same[1] != *first[1] {
		t.Fatalf("the same again changes nothing: %+v %+v", same, first)
	}
	moved := put(&segment.Segment{Kind: segment.Intro, StartMs: 6_000, EndMs: 35_000, Source: segment.Audio})
	if len(moved) != 1 || moved[0].ID != first[0].ID || moved[0].StartMs != 6_000 || moved[0].Source != segment.Audio {
		t.Fatalf("a moved intro keeps its id, the credits go: %+v", moved)
	}
	seed.Must(t, repo.Failed(f.ID, stamp))
	if got, _ := repo.ForFile(f.ID); len(got) != 0 {
		t.Fatalf("a failed analysis leaves none: %+v", got)
	}
}
