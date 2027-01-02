package scan

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rabbitears-media/server/server/internal/library"
	"github.com/rabbitears-media/server/server/internal/mediafile"
	"github.com/rabbitears-media/server/server/internal/probe"
	"github.com/rabbitears-media/server/server/internal/uid"
	"github.com/rabbitears-media/server/server/internal/youtube"
)

func TestSubtitleTags(t *testing.T) {
	type want struct {
		lang        string
		forced, sdh bool
	}
	for tags, w := range map[string]want{
		"":                  {},
		".en":               {lang: "eng"},
		".eng":              {lang: "eng"},
		".EN.Forced":        {lang: "eng", forced: true},
		".en.forced":        {lang: "eng", forced: true},
		".en.foreign":       {lang: "eng", forced: true},
		".en.sdh":           {lang: "eng", sdh: true},
		".en.cc":            {lang: "eng", sdh: true},
		".en.hi":            {lang: "eng", sdh: true},
		".en.forced.sdh":    {lang: "eng", forced: true, sdh: true},
		".forced":           {forced: true},
		".sdh":              {sdh: true},
		".hi":               {lang: "hin"},
		".hi.hi":            {lang: "hin", sdh: true},
		".hin.forced":       {lang: "hin", forced: true},
		".fr":               {lang: "fre"},
		".fra":              {lang: "fre"},
		".fre":              {lang: "fre"},
		".de":               {lang: "ger"},
		".zh-Hant":          {lang: "chi"},
		".pt-BR":            {lang: "por"},
		".es":               {lang: "spa"},
		".Extended.en":      {lang: "-"},
		".en.fr":            {lang: "-"},
		".en.Directors Cut": {lang: "-"},
		".1080p":            {lang: "-"},
		".en.":              {lang: "-"},
		" 2.en":             {lang: "-"},
	} {
		lang, forced, sdh, ok := subtitleTags(tags, "mkv")
		if !ok {
			lang = "-"
		}
		if got := (want{lang, forced, sdh}); got != w {
			t.Errorf("%q: %+v, want %+v", tags, got, w)
		}
	}
	// MP4 names a language by the other of ISO 639-2's two codes, where it
	// has two.
	for tags, w := range map[string]string{".fr": "fra", ".fre": "fra", ".fra": "fra", ".en": "eng"} {
		if lang, _, _, ok := subtitleTags(tags, "mp4"); !ok || lang != w {
			t.Errorf("%q in an MP4: %q, want %q", tags, lang, w)
		}
	}
}

// subtitleEnv is an env whose files all probe as a video with an English
// subtitle stream, named by what is in the file.
func subtitleEnv(t *testing.T, kind string) *env {
	t.Helper()
	e := newEnv(t, kind, "")
	text := true
	e.s.Probe = func(_ context.Context, p string) (*probe.Result, error) {
		*e.probes++
		if b, _ := os.ReadFile(p); string(b) == "broken" { //nolint:gosec // a test file
			return nil, errors.New("unreadable")
		}
		return &probe.Result{Container: strings.TrimPrefix(filepath.Ext(p), "."), Tracks: []*mediafile.Track{
			{StreamIndex: 0, Kind: mediafile.Video, Codec: "h264"},
			{StreamIndex: 1, Kind: mediafile.Subtitle, Codec: "subrip", Language: "eng", SubtitleIsText: &text},
		}}, nil
	}
	e.s.Fingerprint = func(_ context.Context, p string) (string, error) { return "", errors.New("none") }
	return e
}

// external is the external tracks of the file at path, as "name lang title
// forced".
func (e *env) external(path string) []string {
	e.t.Helper()
	var out []string
	for _, tr := range e.externalTracks(path) {
		if tr.Kind != mediafile.Subtitle || tr.Codec != "subrip" || tr.SubtitleIsText == nil || !*tr.SubtitleIsText || tr.IsDefault {
			e.t.Fatalf("%+v", tr)
		}
		s := strings.Join([]string{filepath.Base(tr.ExternalPath), tr.Language, tr.Title}, "|")
		if tr.IsForced {
			s += "|forced"
		}
		out = append(out, s)
	}
	return out
}

func (e *env) externalTracks(path string) []*mediafile.Track {
	e.t.Helper()
	f, err := e.files.FileByPath(path)
	must(e.t, err)
	ts, err := e.files.Tracks(f.ID, "")
	must(e.t, err)
	if len(ts) < 2 || ts[0].ExternalPath != "" || ts[1].ExternalPath != "" {
		e.t.Fatalf("the video's own tracks come first: %+v", ts)
	}
	return ts[2:]
}

func (e *env) wantExternal(path string, want ...string) {
	e.t.Helper()
	if got := e.external(path); !slices.Equal(got, want) {
		e.t.Fatalf("%s has %q, want %q", filepath.Base(path), got, want)
	}
}

func write(t *testing.T, p, text string) string {
	t.Helper()
	touch(t, p)
	must(t, os.WriteFile(p, []byte(text), 0o600))
	return p
}

// Each .srt is a track of the video whose whole name it starts with, and no
// other's; full tracks come before those for the hard of hearing.
func TestSubtitleFilesJoinTheirVideo(t *testing.T) {
	const ironMan = "Iron Man (2008) {tmdb-1726} {edition-Remastered} [Bluray-1080p Proper]"
	e := subtitleEnv(t, library.Movies)
	dir := filepath.Join(e.root, "Iron Man (2008)")
	in := func(name string) string { return filepath.Join(dir, name) }
	for _, n := range []string{
		ironMan + ".mkv", ironMan + ".en.forced.srt", ironMan + ".en.sdh.srt", ironMan + ".en.srt", ironMan + ".SRT", ironMan + ".commentary.srt",
		"Iron.Man.mkv", "Iron.Man.fr.srt", "Iron.Man.en.mkv", "Iron.Man.en.srt", "Iron.Man.en.de.srt",
		"Iron.Man.mp4", "Iron Man 2.en.srt", "Iron.Man.2.en.srt", "._Iron.Man.en.srt", "Iron.Man-trailer.en.srt", "Iron.Man.en.ass",
	} {
		touch(t, in(n))
	}
	must(t, os.Mkdir(in("Iron.Man.it.srt"), 0o750))
	touch(t, filepath.Join(e.root, "Iron.Man.es.srt"))
	touch(t, filepath.Join(dir, "Subs", "Iron.Man.es.srt"))
	e.mustScan()
	e.wantExternal(in(ironMan+".mkv"), ironMan+".SRT||", ironMan+".en.forced.srt|eng||forced", ironMan+".en.srt|eng|", ironMan+".en.sdh.srt|eng|SDH")
	e.wantExternal(in("Iron.Man.mkv"), "Iron.Man.fr.srt|fre|")
	e.wantExternal(in("Iron.Man.mp4"), "Iron.Man.fr.srt|fra|")
	e.wantExternal(in("Iron.Man.en.mkv"), "Iron.Man.en.de.srt|ger|", "Iron.Man.en.srt||")
}

// A scan follows an .srt that comes, goes or is renamed while its video
// stays as it was and is not probed again; the tracks that stay keep their
// ids. A scan after it finds nothing to change.
func TestScanFollowsSubtitleFiles(t *testing.T) {
	for _, kind := range []string{library.Movies, library.TV, library.YouTube} {
		t.Run(kind, func(t *testing.T) {
			e := subtitleEnv(t, kind)
			if kind == library.YouTube {
				e.s.YouTube = youtube.New(e.d)
			}
			leaf := map[string]string{library.Movies: "movie", library.TV: "episode", library.YouTube: "video"}[kind]
			base := filepath.Join(e.root, "Lamplight", "Lamplight - S01E01")
			video, en, fr := write(t, base+".mkv", "video"), base+".en.srt", base+".fr.srt"
			step := func(what, summary string, want ...string) []*mediafile.Track {
				t.Helper()
				if got := scanSummary(t, e); got != summary {
					t.Fatalf("%s: summary %q, want %q", what, got, summary)
				}
				e.wantExternal(video, want...)
				if *e.probes != 1 {
					t.Fatalf("%s: probed %d times", what, *e.probes)
				}
				if got := scanSummary(t, e); !strings.HasPrefix(got, "No changes") {
					t.Fatalf("%s: scanned again: %q", what, got)
				}
				return e.externalTracks(video)
			}
			updated, none := "1 "+leaf+" updated", "No changes; 1 "+leaf+" checked"
			if _, err := e.s.Scan(context.Background(), e.lib, nil); err != nil {
				t.Fatal(err)
			}
			step("a library without any", none)

			write(t, fr, "un")
			was := step("one added", updated, "Lamplight - S01E01.fr.srt|fre|")
			write(t, en, "one")
			is := step("one added before it", updated, "Lamplight - S01E01.en.srt|eng|", "Lamplight - S01E01.fr.srt|fre|")
			if is[1].ID != was[0].ID {
				t.Fatal("the track that stayed has another id")
			}
			write(t, en, "one, corrected")
			must(t, os.Chtimes(en, time.Now().Add(time.Hour), time.Now().Add(time.Hour)))
			if got := step("one changed", none, "Lamplight - S01E01.en.srt|eng|", "Lamplight - S01E01.fr.srt|fre|"); got[0].ID != is[0].ID {
				t.Fatal("the track of a changed file has another id")
			}
			must(t, os.Rename(en, base+".en.forced.srt"))
			step("one renamed", updated, "Lamplight - S01E01.en.forced.srt|eng||forced", "Lamplight - S01E01.fr.srt|fre|")
			must(t, os.Remove(fr))
			step("one removed", updated, "Lamplight - S01E01.en.forced.srt|eng||forced")
		})
	}
}

// A new video with its .srt is one thing added, not one more updated.
func TestNewVideoWithSubtitlesIsOneAdded(t *testing.T) {
	e := subtitleEnv(t, library.Movies)
	touch(t, filepath.Join(e.root, "Lamplight.mkv"))
	touch(t, filepath.Join(e.root, "Lamplight.en.srt"))
	if got := scanSummary(t, e); got != "1 movie added" {
		t.Fatalf("summary %q", got)
	}
}

// Probing a video again keeps its .srt tracks, and so does failing to.
func TestProbingAgainKeepsSubtitleFiles(t *testing.T) {
	e := subtitleEnv(t, library.Movies)
	video := write(t, filepath.Join(e.root, "Lamplight.mkv"), "video")
	touch(t, filepath.Join(e.root, "Lamplight.en.srt"))
	e.mustScan()
	id := e.externalTracks(video)[0].ID
	for i, text := range []string{"another cut", "broken", "a third, longer cut"} {
		write(t, video, text)
		if err := e.scan(); err != nil {
			t.Fatal(err)
		}
		if *e.probes != int32(i+2) { //nolint:gosec // a small count
			t.Fatalf("%s: probed %d times", text, *e.probes)
		}
		e.wantExternal(video, "Lamplight.en.srt|eng|")
		if got := e.externalTracks(video)[0].ID; got != id {
			t.Fatalf("%s: the track has another id", text)
		}
	}
}

// A video ffprobe cannot read has no tracks at all, which is how playback
// knows it is unprobed; it gains its .srt once it can be read.
func TestUnprobedVideoHasNoSubtitleFiles(t *testing.T) {
	e := subtitleEnv(t, library.Movies)
	video := write(t, filepath.Join(e.root, "Lamplight.mkv"), "broken")
	touch(t, filepath.Join(e.root, "Lamplight.en.srt"))
	e.mustScan()
	f, err := e.files.FileByPath(video)
	must(t, err)
	if ts, err := e.files.Tracks(f.ID, ""); err != nil || len(ts) != 0 {
		t.Fatalf("%+v %v", ts, err)
	}
	write(t, video, "mended")
	e.mustScan()
	e.wantExternal(video, "Lamplight.en.srt|eng|")
}

// A folder that cannot be read, is not mounted or is empty, as a mount
// point without its volume is, loses no track.
func TestSubtitleFilesOutlastTheirFolder(t *testing.T) {
	for name, away := range map[string]func(t *testing.T, root, dir string){
		"unreadable": func(t *testing.T, _, dir string) {
			must(t, os.Chmod(dir, 0))
			t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // a folder needs its execute bit to be removed
			if _, err := os.ReadDir(dir); err == nil {
				t.Skip("permissions do not bind this user")
			}
		},
		"unmounted":   func(t *testing.T, root, _ string) { must(t, os.Rename(root, root+".away")) },
		"empty mount": func(t *testing.T, _, dir string) { must(t, os.Rename(dir, filepath.Join(t.TempDir(), "away"))) },
	} {
		t.Run(name, func(t *testing.T) {
			e := subtitleEnv(t, library.Movies)
			dir := filepath.Join(e.root, "Lamplight (2011)")
			video := filepath.Join(dir, "Lamplight (2011).mkv")
			touch(t, video)
			touch(t, filepath.Join(dir, "Lamplight (2011).en.srt"))
			e.mustScan()
			id := e.externalTracks(video)[0].ID
			away(t, e.root, dir)
			_, _ = e.s.Scan(context.Background(), e.lib, nil)
			e.wantExternal(video, "Lamplight (2011).en.srt|eng|")
			if got := e.externalTracks(video)[0].ID; got != id {
				t.Fatal("the track has another id")
			}
		})
	}
}

// A library scanned before subtitle files were read gains them at its next
// scan, of every file in it.
func TestEarlierLibraryGainsSubtitleFiles(t *testing.T) {
	e := subtitleEnv(t, library.TV)
	var videos []string
	for i := range 3 {
		base := filepath.Join(e.root, "Lamp Street", fmt.Sprintf("Lamp Street - S01E%02d", i+1))
		touch(t, base+".mkv")
		touch(t, base+".en.forced.srt")
		videos = append(videos, base+".mkv")
	}
	e.mustScan()
	_, err := e.d.Exec(`DELETE FROM track WHERE external_path IS NOT NULL`)
	must(t, err)
	if got := scanSummary(t, e); got != "3 episodes updated" || *e.probes != 3 {
		t.Fatalf("summary %q after %d probes", got, *e.probes)
	}
	seen := map[uid.ID]bool{}
	for _, v := range videos {
		ts := e.externalTracks(v)
		if len(ts) != 1 || !ts[0].IsForced || seen[ts[0].ID] {
			t.Fatalf("%s: %+v", v, ts)
		}
		seen[ts[0].ID] = true
	}
}
