package detect

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rabbitears-media/server/server/internal/probe"
)

// segments is fixtures/segments, which scripts/fetch-fixtures.sh writes.
func segments(t *testing.T) string {
	t.Helper()
	dir, _ := filepath.Abs(filepath.Join("..", "..", "..", "..", "fixtures", "segments"))
	if _, err := os.Stat(dir); err != nil || testing.Short() {
		t.Skip("fixtures/segments missing; run scripts/fetch-fixtures.sh")
	}
	return dir
}

type fixture struct {
	print    *Print
	chapters []Chapter
	decode   time.Duration
}

// read probes and fingerprints the file at path as the scan would.
func read(t *testing.T, path string) fixture {
	t.Helper()
	r, err := probe.Run(context.Background(), path)
	if err != nil || r.DurationMs == nil {
		t.Fatalf("%s: %v", path, err)
	}
	stream := -1
	for _, tr := range r.Tracks {
		if tr.Kind == "audio" && stream < 0 {
			stream = tr.StreamIndex
		}
	}
	start := time.Now()
	p, err := Read(context.Background(), path, stream, *r.DurationMs)
	if err != nil {
		t.Fatal(err)
	}
	f := fixture{print: p, decode: time.Since(start)}
	if p.TailStartMs != p.DurationMs-tailMs(p.DurationMs) || abs(int64(len(p.Head))*FrameMs-headMs(p.DurationMs)) > 2*FrameMs+frameLen*1000/sampleRate ||
		abs(int64(len(p.Tail))*FrameMs-tailMs(p.DurationMs)) > 2*FrameMs+frameLen*1000/sampleRate {
		t.Errorf("%s: %d head frames, %d tail frames from %d ms, for %d ms", path, len(p.Head), len(p.Tail), p.TailStartMs, p.DurationMs)
	}
	for _, c := range r.Chapters {
		f.chapters = append(f.chapters, Chapter{c.StartMs, c.EndMs, c.Title})
	}
	return f
}

// Signal Hill's intros and credits, as scripts/fetch-fixtures.sh lays them
// out: E01 has no cold open, E03 a recap and a stinger, E05 a short intro.
var signalHill = []struct {
	name           string
	intro, credits Span
}{
	{"Signal Hill - S01E01.mkv", Span{0, 36000}, Span{155000, 180000}},
	{"Signal Hill - S01E02.mkv", Span{7300, 43300}, Span{158300, 183300}},
	{"Signal Hill - S01E03.mkv", Span{24650, 60650}, Span{150650, 175650}},
	{"Signal Hill - S01E05.mkv", Span{18850, 42850}, Span{157850, 182850}},
	{"Signal Hill - S01E06.mkv", Span{11100, 47100}, Span{160100, 185100}},
}

func TestFixtureSeason(t *testing.T) {
	dir := filepath.Join(segments(t), "TV", "Signal Hill", "Season 01")
	var prints []*Print
	for _, e := range signalHill {
		f := read(t, filepath.Join(dir, e.name))
		prints = append(prints, f.print)
		t.Logf("%s: decoded in %v", e.name, f.decode.Round(time.Millisecond))
		if intro, credits := FromChapters(f.chapters, f.print.DurationMs); intro != nil || credits != nil {
			t.Errorf("%s: chapters %v %v", e.name, intro, credits)
		}
	}
	var worst, sum, n int64
	for i, e := range signalHill {
		start := time.Now()
		intro, iok := Intro(prints[i], others(prints, i))
		credits, cok := Credits(prints[i], others(prints, i))
		t.Logf("%s: intro %v credits %v, compared in %v", e.name, intro, credits, time.Since(start).Round(time.Millisecond))
		if !iok || !near(intro, e.intro) {
			t.Errorf("%s: intro %v %v, want %v", e.name, intro, iok, e.intro)
		}
		if !cok || !near(credits, e.credits) {
			t.Errorf("%s: credits %v %v, want %v", e.name, credits, cok, e.credits)
		}
		for _, d := range []int64{intro.StartMs - e.intro.StartMs, intro.EndMs - e.intro.EndMs, credits.StartMs - e.credits.StartMs, credits.EndMs - e.credits.EndMs} {
			worst, sum, n = max(worst, abs(d)), sum+abs(d), n+1
		}
	}
	t.Logf("edge error: worst %d ms, mean %d ms", worst, sum/n)
}

// Episodes that share only a short ident, an episode alone and a movie
// alone have no intro and no credits.
func TestFixtureNegatives(t *testing.T) {
	dir := segments(t)
	var tide []*Print
	for _, name := range []string{"Tidewater - S01E01.mkv", "Tidewater - S01E02.mkv", "Tidewater - S01E03.mkv"} {
		tide = append(tide, read(t, filepath.Join(dir, "TV", "Tidewater", "Season 01", name)).print)
	}
	for i, p := range tide {
		if s, ok := Intro(p, others(tide, i)); ok {
			t.Errorf("Tidewater %d: intro %v", i+1, s)
		}
		if s, ok := Credits(p, others(tide, i)); ok {
			t.Errorf("Tidewater %d: credits %v", i+1, s)
		}
	}
	for _, path := range []string{filepath.Join("TV", "Lantern Row", "Season 01", "Lantern Row - S01E01.mkv"),
		filepath.Join("Movies", "Quiet Harbor (2024)", "Quiet Harbor (2024).mkv")} {
		f := read(t, filepath.Join(dir, path))
		if s, ok := Intro(f.print, nil); ok {
			t.Errorf("%s: intro %v", path, s)
		}
		if s, ok := Credits(f.print, nil); ok {
			t.Errorf("%s: credits %v", path, s)
		}
		if intro, credits := FromChapters(f.chapters, f.print.DurationMs); intro != nil || credits != nil {
			t.Errorf("%s: chapters %v %v", path, intro, credits)
		}
	}
}

func TestFixtureChapters(t *testing.T) {
	f := read(t, filepath.Join(segments(t), "TV", "Chapter Bay", "Season 01", "Chapter Bay - S01E01.mkv"))
	intro, credits := FromChapters(f.chapters, f.print.DurationMs)
	if !same(intro, &Span{8000, 38000}) || !same(credits, &Span{110000, 140000}) {
		t.Errorf("%v %v", intro, credits)
	}
}
