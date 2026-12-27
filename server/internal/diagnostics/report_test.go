package diagnostics

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rabbitears-media/server/server/internal/db/dbtest"
	"github.com/rabbitears-media/server/server/internal/library"
	"github.com/rabbitears-media/server/server/internal/logstore"
	"github.com/rabbitears-media/server/server/internal/playback"
	"github.com/rabbitears-media/server/server/internal/scan"
	"github.com/rabbitears-media/server/server/internal/uid"
)

// seeded is a database and folders with a canary in every sensitive field,
// and the admin who asks for the report.
type seeded struct {
	db       *sql.DB
	src      Sources
	canaries []string
	admin    Admin
}

// sink stores each entry the log handler accepts at once.
type sink struct{ repo *logstore.Repo }

func (s sink) Write(e *logstore.Entry) { _ = s.repo.Insert(e) }

func seed(t *testing.T) seeded {
	t.Helper()
	d := dbtest.Open(t)
	dir := t.TempDir()
	c := func(name string) string { return "Canary" + name + "Zq9" }
	data := filepath.Join(dir, c("DataDir"))
	lib := filepath.Join(dir, c("Volume"), "Movies Of "+c("Lib"))
	movieDir := filepath.Join(lib, c("Title")+" - Part: Two (2001) [1080p]")
	moviePath := filepath.Join(movieDir, c("Title")+" - Part: Two, Cut.mkv")
	for _, p := range []string{data, movieDir} {
		if err := os.MkdirAll(p, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(moviePath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	ids := map[string]uid.ID{}
	id := func(k string) uid.ID {
		if _, ok := ids[k]; !ok {
			ids[k] = uid.New()
		}
		return ids[k]
	}
	now := time.Now().UnixMilli()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := d.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	adult := func(key, name, email string, admin bool) {
		exec(`INSERT INTO account (id, kind, email, name, is_admin, password_hash, pin_hash, created_at, modified_at) VALUES (?,?,?,?,?,?,?,?,?)`,
			id(key), "adult", email, name, admin, c("PasswordHash"+key), c("PinHash"+key), now, now)
		exec(`INSERT INTO household (id, name, adult_id, created_at, modified_at) VALUES (?,?,?,?,?)`, id(key+"-hh"), c("Household"+key), id(key), now, now)
		exec(`UPDATE account SET household_id = ? WHERE id = ?`, id(key+"-hh"), id(key))
	}
	adult("me", "Reporting Admin "+c("Me"), "me-"+strings.ToLower(c("Me"))+"@example.org", true)
	adult("other", c("OtherAdminName"), strings.ToLower(c("OtherAdminEmail"))+"@mail.example.net", true)
	adult("plain", c("PlainName"), strings.ToLower(c("PlainEmail"))+"@example.com", false)
	exec(`INSERT INTO account (id, kind, name, household_id, filter_mode, movie_ceiling, created_at, modified_at) VALUES (?,?,?,?,?,?,?,?)`,
		id("kid"), "kid", c("KidName"), id("plain-hh"), "ratings", "PG", now, now)
	exec(`INSERT INTO device (id, token_hash, name, platform, account_id, household_id, model, app_version, created_at, modified_at)
		VALUES (?,?,?,?,?,?,?,?,?,?)`, id("dev"), c("TokenHash"), c("DeviceName"), "ios", id("plain"), id("plain-hh"), "iPhone15,2", "1.2.3", now, now)
	exec(`INSERT INTO library (id, name, kind, created_at, modified_at) VALUES (?,?,?,?,?)`, id("lib"), c("LibraryName"), "movies", now, now)
	exec(`INSERT INTO library_folder (id, library_id, path, created_at, modified_at) VALUES (?,?,?,?,?)`, id("folder"), id("lib"), lib, now, now)
	exec(`INSERT INTO item (id, library_id, kind, path, parsed_title, added_at, created_at, modified_at) VALUES (?,?,?,?,?,?,?,?)`,
		id("item"), id("lib"), "movie", movieDir, c("Title")+" Part Two", now, now, now)
	exec(`INSERT INTO item_metadata (item_id, title, status, content_rating) VALUES (?,?,?,?)`, id("item"), c("MetaTitle")+" Returns", "matched", "PG")
	exec(`INSERT INTO media_file (id, path, size_bytes, file_modified_at, container, bitrate, duration_ms, probe_failed_at, probe_error, created_at, modified_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)`, id("file"), moviePath, 1, now, "matroska", 8e6, 6e6, now, "ffprobe: "+moviePath+": Invalid data", now, now)
	exec(`INSERT INTO edition (id, item_id, created_at, modified_at) VALUES (?,?,?,?)`, id("ed"), id("item"), now, now)
	exec(`INSERT INTO edition_file (edition_id, media_file_id) VALUES (?,?)`, id("ed"), id("file"))
	exec(`INSERT INTO track (id, media_file_id, stream_index, kind, codec, profile, title, width, height, created_at, modified_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)`, id("track"), id("file"), 0, "video", "hevc", "Main 10", c("TrackTitle"), 3840, 2160, now, now)
	exec(`INSERT INTO server_info (id, name, tmdb_key, smtp_host, smtp_username, smtp_password, email_from, server_id, tls_key, created_at, modified_at)
		VALUES (1,?,?,?,?,?,?,?,?,?,?)`, c("ServerName"), c("TmdbKey"), c("SmtpHost")+".example.com", c("SmtpUser"), c("SmtpPassword"),
		strings.ToLower(c("From"))+"@example.com", id("server"), []byte(c("TLSKey")), now, now)
	exec(`INSERT INTO sso_provider (id, name, issuer, client_id, client_secret, created_at, modified_at) VALUES (?,?,?,?,?,?,?)`,
		id("sso"), c("SSOName"), "https://"+strings.ToLower(c("Issuer"))+".example.com/realms/x", c("ClientID"), c("ClientSecret"), now, now)
	exec(`INSERT INTO account_identity (id, account_id, provider_id, subject, email, created_at, modified_at) VALUES (?,?,?,?,?,?,?)`,
		id("ident"), id("plain"), id("sso"), c("Subject"), strings.ToLower(c("IdentEmail"))+"@example.com", now, now)
	exec(`INSERT INTO webhook (id, name, url, secret, enabled, last_error, created_at, modified_at) VALUES (?,?,?,?,1,?,?,?)`,
		id("hook"), c("HookName"), "https://"+strings.ToLower(c("HookHost"))+".example.com/"+c("HookPath"), c("HookSecret"),
		"Post https://"+strings.ToLower(c("HookHost"))+".example.com/"+c("HookPath")+": refused", now, now)
	exec(`INSERT INTO api_key (id, name, access, token_hash, account_id, created_at, modified_at) VALUES (?,?,?,?,?,?,?)`,
		id("key"), c("KeyName"), "admin", c("KeyHash"), id("me"), now, now)
	exec(`INSERT INTO join_code (id, code, account_id, expires_at, created_at, modified_at) VALUES (?,?,?,?,?,?)`, id("join"), c("JoinCode"), id("me"), now, now, now)
	exec(`INSERT INTO playlist (id, account_id, name, kind, created_at, modified_at) VALUES (?,?,?,?,?,?)`, id("pl"), id("plain"), c("PlaylistName"), "movies", now, now)
	exec(`INSERT INTO station (id, account_id, playlist_id, name, visibility, created_at, modified_at) VALUES (?,?,?,?,?,?,?)`,
		id("st"), id("plain"), id("pl"), c("StationName"), "private", now, now)
	exec(`INSERT INTO device_link (id, code, poll_token_hash, device_name, platform, source, expires_at, created_at, modified_at) VALUES (?,?,?,?,?,?,?,?,?)`,
		id("link"), c("LinkCode"), c("PollHash"), c("LinkDevice"), "roku", "203.0.113.200", now, now, now)
	exec(`INSERT INTO playback_session (id, device_id, account_id, item_id, media_file_id, started_at, stream_key, client_ip, local, end_reason, end_message,
		created_at, modified_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`, id("sess"), id("dev"), id("plain"), id("item"), id("file"), now,
		c("StreamKey"), "203.0.113.77", 0, "error", "player failed on "+c("Title")+" Part Two", now, now)
	exec(`INSERT INTO session_plan_entry (session_id, position, verdict, video_action, audio_action, subtitle_action, bad_reason)
		VALUES (?,0,'video_transcode','convert','copy','none',?)`, id("sess"), "encoder failed: "+moviePath)
	exec(`INSERT INTO task (id, name, kind, created_at, modified_at) VALUES (?,?,?,?,?)`, id("task"), "Scan "+c("LibraryName"), "scan", now, now)
	exec(`INSERT INTO task_run (id, task_id, status, error, started_at, created_at, modified_at) VALUES (?,?,?,?,?,?,?)`,
		id("run"), id("task"), "failed", "open "+moviePath+": permission denied", now, now, now)
	exec(`INSERT INTO conversion (id, media_file_id, source_modified_at, verdict, video_action, audio_action, container, status, predicted_bytes, error,
		created_at, modified_at) VALUES (?,?,?,'remux','copy','copy','mp4','failed',1,?,?,?)`, id("conv"), id("file"), now, "ffmpeg: "+moviePath+": EIO", now, now)
	exec(`INSERT INTO extension (id, slug, name, version, base_url, server_url, proxy_secret, api_key_id, webhook_id, created_at, modified_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)`, id("ext"), strings.ToLower(c("slug")), c("ExtName"), "1.0", "http://"+strings.ToLower(c("ExtHost"))+".lan:9000",
		"http://192.168.50.9:8477", c("ProxySecret"), id("key"), id("hook"), now, now)

	repo := logstore.New(d)
	log := slog.New(logstore.NewHandler(slog.DiscardHandler, sink{repo}, slog.LevelDebug))
	log.With("source", "tmdb").Warn("Metadata lookup failed; will retry", "item_id", id("item"), "title", c("Title")+" Part Two",
		"err", "Get \"https://api.themoviedb.org/3/search?query="+c("Title")+"\": dial tcp 192.168.50.1:53: i/o timeout")
	log.With("source", "scan").Warn("File skipped", "path", moviePath, "err", "open "+moviePath+": permission denied")
	log.With("source", "auth").Warn("Failed sign-in for " + strings.ToLower(c("Typed")) + "@example.com on " + c("TypedDevice"))
	log.With("source", "scan").Warn("Watcher left a folder too large to watch", "library", c("LibraryName"), "path", lib, "entries", 9)
	log.With("source", "discovery").Warn("Discovery reply failed", "to", "[fe80::1c2b:3cff:fe4d:5e6f%en0]:8477", "err", "host is down")
	log.With("source", "musicbrainz").Warn("Cover not cached", "release", c("ReleaseID"), "err", "status 503")
	log.With("source", "http").Error("Request failed", "method", "GET", "path", "/api/v2/link/"+c("LinkCode"), "err", "write tcp 203.0.113.9:443->198.51.100.4:51000: broken pipe")
	log.With("source", "transcode", "session_id", id("sess")).Info("Encoder started from segment 0", "ffmpeg_command", "ffmpeg -i "+moviePath+" -map 0:v out.m3u8")
	log.With("source", "playback").Error("Encoder exited", "err", "exit status 1", "stderr", "["+moviePath+"] Error opening input on host "+strings.ToLower(c("NasHost"))+".local")
	logstore.Msg("Put ", logstore.Profile.Of(id("plain"), c("PlainName")), " into household ", logstore.Household.Of(id("plain-hh"), c("Householdplain")),
		" by ", logstore.Profile.Of(id("me"), "Reporting Admin "+c("Me"))).Info(log.With("source", "auth"))
	logstore.Msg("Scan of ", logstore.Library.Of(id("lib"), c("LibraryName")), " finished: 1 movie added").Info(log.With("source", "scan"))
	devID, profID := id("dev"), id("plain")
	if err := repo.InsertClient(&logstore.Entry{ID: uid.New(), At: time.Now(), Level: "error", Source: logstore.ClientSource,
		Message: "Playback of " + c("Title") + " Part Two failed for " + c("PlainName"), Client: &logstore.Client{Platform: "ios", AppVersion: "1.2.3",
			OSVersion: "18.1", Context: "player " + c("DeviceName"), Detail: "url http://192.168.50.9:8477/api/v2/streams/" + c("StreamKey") + "/x and ssid " +
				c("Title") + " Part Two on " + strings.ToLower(c("ClientMail")) + "@example.org", DeviceID: &devID, ProfileID: &profID}}); err != nil {
		t.Fatal(err)
	}
	decisions := &playback.Recent{}
	decisions.Add(playback.Decision{At: time.Now(), SessionID: id("sess"), DeviceID: id("dev"), AccountID: id("plain"), What: "started",
		Verdict: "video_transcode", Reason: "video hevc Main 10 3840x2160 10-bit SDR is not hardware-decodable here",
		Snapshot: playback.Snapshot{Containers: []string{"mp4"}, Video: []playback.VideoDecoder{{Codec: "h264", Hardware: true}}}})
	w, err := scan.NewWatcher(library.New(d), func(uid.ID) {}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	w.Sync()

	t.Setenv("RABBIT_EARS_URL", "https://"+strings.ToLower(c("PublicHost"))+".example.com")
	t.Setenv("RABBIT_EARS_TMDB_KEY", c("EnvTmdbKey"))
	admin := Admin{ID: id("me"), Name: "Reporting Admin " + c("Me"), Email: "me-" + strings.ToLower(c("Me")) + "@example.org"}
	s := seeded{db: d, admin: admin, src: Sources{DB: d, DBPath: filepath.Join(data, "rabbit-ears.db"), DataDir: data,
		PublicURL: "https://" + strings.ToLower(c("PublicHost")) + ".example.com", Port: 8477, Version: "0.0.0-test", Admin: &admin, Started: time.Now(),
		Decisions: decisions, Watcher: w}}
	for k, v := range ids {
		if k != "me" {
			s.canaries = append(s.canaries, v.String())
		}
	}
	s.canaries = append(s.canaries, "203.0.113.77", "203.0.113.200", "192.168.50", "fe80::1c2b", "198.51.100.4", c("Subject"), c("ReleaseID"))
	return s
}

// unzip returns every file of a report archive by name.
func unzip(t *testing.T, b []byte) ([]*zip.File, map[string][]byte) {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, f := range z.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		files[f.Name], _ = io.ReadAll(rc)
		_ = rc.Close()
	}
	return z.File, files
}

func write(t *testing.T, src Sources) []byte {
	t.Helper()
	r, err := New(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := r.Write(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// The safety net: every sensitive field holds a canary, and no canary
// reaches any byte of the archive but the reporting admin's own name,
// email and id.
func TestReportLeaksNoCanary(t *testing.T) {
	s := seed(t)
	raw := write(t, s.src)
	order, files := unzip(t, raw)
	if order[0].Name != "README.txt" || order[1].Name != "manifest.json" {
		t.Fatalf("archive begins %s, %s", order[0].Name, order[1].Name)
	}
	var all []byte
	for name, b := range files {
		all = append(all, name...)
		all = append(all, b...)
	}
	keep := strings.NewReplacer(s.admin.Name, "", s.admin.Email, "", s.admin.ID.String(), "").Replace(string(all))
	for _, line := range strings.Split(keep, "\n") {
		if i := strings.Index(strings.ToLower(line), "zq9"); i >= 0 {
			t.Errorf("canary in %q", line)
		}
	}
	for _, c := range s.canaries {
		if strings.Contains(keep, c) {
			t.Errorf("canary %q leaked", c)
		}
	}
	for _, want := range []string{s.admin.Name, s.admin.Email} {
		if !bytes.Contains(all, []byte(want)) {
			t.Errorf("the reporting admin's %q is missing", want)
		}
	}
	// The report still says what a diagnosis needs.
	for file, want := range map[string]string{
		"playback.json":    "not hardware-decodable here",
		"libraries.json":   "hevc",
		"logs/server.log":  "Metadata lookup failed; will retry",
		"logs/clients.log": "ios 1.2.3 on 18.1",
		"access.json":      `"visible"`,
		"watcher.json":     "library-1:",
		"config.json":      `"tmdb_key_set": 1`,
	} {
		if !bytes.Contains(files[file], []byte(want)) {
			t.Errorf("%s lacks %q:\n%s", file, want, files[file])
		}
	}
	var m manifest
	if err := json.Unmarshal(files["manifest.json"], &m); err != nil {
		t.Fatal(err)
	}
	for _, sec := range m.Sections {
		if !sec.OK && sec.File != "goroutines.txt" {
			t.Errorf("%s failed: %s", sec.File, sec.Error)
		}
	}
}

// A collector that fails, panics or overruns is named in the manifest and
// the report goes on.
func TestFailingCollectorDoesNotAbortTheReport(t *testing.T) {
	saved := sections
	t.Cleanup(func() { sections = saved })
	sections = []section{
		{file: "bad.json", about: "fails", collect: func(context.Context, *Report) (any, error) {
			return nil, errors.New("cannot read /home/carol/secret folder/x: denied")
		}},
		{file: "panic.json", about: "panics", collect: func(context.Context, *Report) (any, error) { panic("boom") }},
		{file: "slow.json", about: "overruns", timeout: 10 * time.Millisecond, collect: func(ctx context.Context, _ *Report) (any, error) {
			<-ctx.Done()
			time.Sleep(50 * time.Millisecond)
			return "late", nil
		}},
		{file: "good.json", about: "works", collect: func(context.Context, *Report) (any, error) { return map[string]int{"ok": 1}, nil }},
	}
	_, files := unzip(t, write(t, Sources{DB: dbtest.Open(t)}))
	var m manifest
	if err := json.Unmarshal(files["manifest.json"], &m); err != nil {
		t.Fatal(err)
	}
	got := map[string]manifestSection{}
	for _, s := range m.Sections {
		got[s.File] = s
	}
	if g := got["bad.json"]; g.OK || !strings.Contains(g.Error, "denied") || strings.Contains(g.Error, "carol") || strings.Contains(g.Error, "secret") {
		t.Errorf("bad: %+v", g)
	}
	if g := got["panic.json"]; g.OK || !strings.Contains(g.Error, "panicked") {
		t.Errorf("panic: %+v", g)
	}
	if g := got["slow.json"]; g.OK || !strings.Contains(g.Error, "gave up") {
		t.Errorf("slow: %+v", g)
	}
	if g := got["good.json"]; !g.OK || files["good.json"] == nil {
		t.Errorf("good: %+v", g)
	}
	if !strings.Contains(string(files["README.txt"]), "bad.json: fails (failed: ") {
		t.Errorf("README: %s", files["README.txt"])
	}
}

// A report cut to its limit says so.
func TestEncodeCutsAtTheLimit(t *testing.T) {
	r := &Report{s: NewScrubber()}
	out, cut, err := r.encode(strings.Repeat("line\n", 100), 50)
	if err != nil || !cut || !strings.HasSuffix(string(out), "[cut at 50 bytes]\n") || len(out) > 80 {
		t.Fatalf("%q %v %v", out, cut, err)
	}
}
