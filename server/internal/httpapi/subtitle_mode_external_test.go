package httpapi_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/rabbitears-media/server/server/internal/library"
	"github.com/rabbitears-media/server/server/internal/scan"
)

// An English-audio video with a "<name>.en.forced.srt" beside it starts that
// subtitle for a profile whose audio language is eng, whose subtitle
// language is Default and whose mode is foreign.
func TestExternalForcedSubtitleStartsForForeignMode(t *testing.T) {
	e := synced(t)
	lib := e.library("movies")
	root := t.TempDir()
	base := filepath.Join(root, "Iron Man (2008)", "Iron Man (2008) {tmdb-1726}")
	must(t, os.MkdirAll(filepath.Dir(base), 0o750))
	plain := filepath.Join(t.TempDir(), "plain.mp4")
	fixtureCopy(t, "h264-high41.mp4", plain)
	if out, err := exec.Command("ffmpeg", "-v", "error", "-i", plain, "-c", "copy", "-metadata:s:a:0", "language=eng", base+".mp4").CombinedOutput(); err != nil { //nolint:gosec // test temp paths
		t.Fatalf("%v: %s", err, out)
	}
	must(t, os.WriteFile(base+".en.forced.srt", []byte("1\n00:00:00,500 --> 00:00:02,000\nHola.\n"), 0o600))
	must(t, e.svc.Libraries.Repo().AddFolder(&library.Folder{LibraryID: lib, Path: root}, nil))
	l, err := e.svc.Libraries.Repo().Get(lib)
	must(t, err)
	sc := scan.New(scan.Config{Libraries: e.svc.Libraries.Repo(), Items: e.svc.Items.Repo(), Files: e.svc.MediaFiles.Repo(),
		Editions: e.svc.Editions.Repo(), Genres: e.svc.Genres.Repo(), People: e.svc.People.Repo(), Previews: e.svc.Previews.Repo()})
	_, err = sc.Scan(context.Background(), l, nil)
	must(t, err)
	f, err := e.svc.MediaFiles.Repo().FileByPath(base + ".mp4")
	must(t, err)
	m := *f.ItemID
	e.rate(m, "G")

	e.expect(200, "PUT", "/profiles/"+itoa(e.plain.account.ID)+"/preferences", e.plain.token,
		map[string]any{"audioLanguage": "eng", "subtitleLanguage": "", "subtitleMode": "foreign"}, nil)
	if got := sidecar(e.start(m, sdrWeb())); got != "eng forced" {
		t.Fatalf("started %q, want the external forced track", got)
	}
}
