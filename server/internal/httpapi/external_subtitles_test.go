package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rabbitears-media/server/server/api"
	"github.com/rabbitears-media/server/server/internal/library"
	"github.com/rabbitears-media/server/server/internal/mediafile"
	"github.com/rabbitears-media/server/server/internal/scan"
)

// A scanned .srt beside a video is a track like the video's own: picked when
// forced, and WebVTT in direct play, HLS, AirPlay and a download. Clients
// are told neither its path nor its name.
func TestSubtitleFileBesideAVideo(t *testing.T) {
	e := synced(t)
	lib := e.library("movies")
	root := t.TempDir()
	base := filepath.Join(root, "Iron Man (2008)", "Iron Man (2008) {tmdb-1726} {edition-Remastered} [Bluray-1080p Proper]")
	must(t, os.MkdirAll(filepath.Dir(base), 0o750))
	fixtureCopy(t, "h264-high41.mp4", base+".mp4")
	srt := func(tags, text string, at time.Time) {
		t.Helper()
		must(t, os.WriteFile(base+tags+".srt", []byte("1\r\n00:00:00,500 --> 00:00:02,000\r\n"+text+"\r\n"), 0o600))
		must(t, os.Chtimes(base+tags+".srt", at, at))
	}
	at := time.Now().Add(-time.Hour)
	srt(".en.forced", "The caf\xe9 is closed.", at) // Windows-1252
	srt(".en", "Everything they say.", at)
	must(t, e.svc.Libraries.Repo().AddFolder(&library.Folder{LibraryID: lib, Path: root}, nil))
	l, err := e.svc.Libraries.Repo().Get(lib)
	must(t, err)
	sc := scan.New(scan.Config{Libraries: e.svc.Libraries.Repo(), Items: e.svc.Items.Repo(), Files: e.svc.MediaFiles.Repo(),
		Editions: e.svc.Editions.Repo(), Genres: e.svc.Genres.Repo(), People: e.svc.People.Repo(), Previews: e.svc.Previews.Repo()})
	rescan := func() {
		t.Helper()
		_, err := sc.Scan(context.Background(), l, nil)
		must(t, err)
	}
	rescan()
	f, err := e.svc.MediaFiles.Repo().FileByPath(base + ".mp4")
	must(t, err)
	m := *f.ItemID
	e.rate(m, "G")
	read := func(url, want string) {
		t.Helper()
		if res, b := e.get(url); res.StatusCode != 200 || res.Header.Get("Content-Type") != "text/vtt" || !strings.Contains(string(b), want) {
			t.Fatalf("%d %q, want %q", res.StatusCode, b, want)
		}
	}

	direct := e.start(m, sdrWeb())
	if direct.Entry.Verdict != api.DirectPlay || len(direct.Sidecars) != 1 || !direct.Sidecars[0].Forced || *direct.Sidecars[0].Language != "eng" {
		t.Fatalf("%+v", direct)
	}
	read(direct.Sidecars[0].Url, "The café is closed.")
	srt(".en.forced", "The café is open.", at.Add(time.Minute))
	read(direct.Sidecars[0].Url, "The café is open.")

	hls := e.start(m, hlsOnly())
	if hls.StreamKind != api.PlaybackStreamStreamKindHls || len(hls.Sidecars) != 1 {
		t.Fatalf("%+v", hls)
	}
	read(hls.Sidecars[0].Url, "The café is open.")

	ts, err := e.svc.MediaFiles.Repo().Tracks(f.ID, mediafile.Subtitle)
	must(t, err)
	if len(ts) != 2 || !ts[0].IsForced || ts[1].IsForced {
		t.Fatalf("%+v", ts)
	}
	full := ts[1].ID
	air := e.start(m, airplay(sdrWeb()))
	_, master := e.get(air.StreamUrl)
	for _, tr := range ts {
		if !strings.Contains(string(master), `URI="subtitles/`+tr.ID.String()+`.m3u8"`) {
			t.Fatalf("no rendition of %s: %s", tr.ID, master)
		}
	}
	read(strings.TrimSuffix(air.StreamUrl, "master.m3u8")+"subtitles/"+full.String()+".webvtt",
		"X-TIMESTAMP-MAP=MPEGTS:90000,LOCAL:00:00:00.000\n\n00:00.500 --> 00:02.000\nEverything they say.")

	me, tok := e.plain.account.ID, e.plain.token
	var d api.Download
	e.expect(201, "POST", downloadsOf(me), tok, map[string]any{"itemId": m, "quality": "original", "snapshot": sdrWeb()}, &d)
	if len(d.Subtitles) != 2 || !d.Subtitles[0].IsForced || d.Subtitles[1].TrackId != full {
		t.Fatalf("%+v", d.Subtitles)
	}
	if res, b := e.fetch(d.Subtitles[1].Url, tok, nil); res.StatusCode != 200 || !strings.Contains(string(b), "Everything they say.") {
		t.Fatalf("%d %q", res.StatusCode, b)
	}

	if n := e.replicaCount(tok, `SELECT COUNT(*) FROM track WHERE kind = 'subtitle' AND codec = 'subrip' AND subtitle_is_text = 1 AND stream_index >= 10000`); n != 2 {
		t.Fatalf("%d in the replica", n)
	}
	snapshot, _, _ := e.snapshot(tok)
	var file json.RawMessage
	e.expect(200, "GET", "/media-files/"+itoa(f.ID), e.admin.token, nil, &file)
	if !strings.Contains(string(file), full.String()) {
		t.Fatalf("%s", file)
	}
	for what, b := range map[string][]byte{"replica": snapshot, "media file": file, "playlist": master} {
		if bytes.Contains(b, []byte(".srt")) || bytes.Contains(b, []byte(".en.forced")) {
			t.Errorf("the %s names the file", what)
		}
	}

	// Gone from disk it cannot be read, and after a scan it is no track.
	must(t, os.Remove(base+".en.forced.srt"))
	if res, b := e.get(direct.Sidecars[0].Url); res.StatusCode != 503 && res.StatusCode != 404 || bytes.Contains(b, []byte(root)) {
		t.Fatalf("%d %s", res.StatusCode, b)
	}
	rescan()
	if st := e.start(m, sdrWeb()); len(st.Sidecars) != 0 {
		t.Fatalf("%+v", st.Sidecars)
	}
}
