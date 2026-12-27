package diagnostics

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/rabbitears-media/server/server/internal/account"
	"github.com/rabbitears-media/server/server/internal/db"
	"github.com/rabbitears-media/server/server/internal/item"
	"github.com/rabbitears-media/server/server/internal/service"
	"github.com/rabbitears-media/server/server/internal/uid"
)

var sections = []section{
	{file: "build.json", about: "version, commit, Go, operating system, container, process limits, descriptors and memory", collect: collectBuild},
	{file: "goroutines.txt", about: "every goroutine's stack, for a hang", collect: collectGoroutines, limit: 2 << 20},
	{file: "config.json", about: "settings and environment, secrets only as set or not set; listening, TLS and reverse proxy", collect: collectConfig},
	{file: "hardware.json", about: "CPU, memory and every GPU with its device nodes and drivers", collect: collectHardware, technical: true},
	{file: "ffmpeg.json", about: "ffmpeg and ffprobe builds and hardware support; every hardware device as probed, with each probe's command and " +
		"stderr, its capability matrix, the ranking of every job, and failures since", collect: collectFFmpeg, timeout: 5 * time.Minute, technical: true},
	{file: "network.json", about: "interfaces, what counts as the LAN, discovery and the public address as the server reaches it", collect: collectNetwork},
	{file: "storage.json", about: "data folder and library folders: mounts, owners, modes, access, free space, unreadable entries", collect: collectStorage,
		timeout: 60 * time.Second},
	{file: "libraries.json", about: "per library: items by state, files by technical facts, probe and keyframe failures", collect: collectLibraries},
	{file: "access.json", about: "profiles, households and what each profile may see of each library", collect: collectAccess},
	{file: "watcher.json", about: "file watching: budget and the folders watched, skipped and away", collect: collectWatcher},
	{file: "database.json", about: "schema version, SQLite version and settings, sizes, rows per table, integrity", collect: collectDatabase,
		timeout: 60 * time.Second},
	{file: "tasks.json", about: "tasks and their recent runs", collect: collectTasks},
	{file: "playback.json", about: "recent sessions with decisions, client capabilities, ffmpeg runs, throughput and conversions", collect: collectPlayback,
		limit: 4 << 20},
	{file: "devices.json", about: "devices: platform, model, app version, last seen, owner", collect: collectDevices},
	{file: "logs/server.log", about: fmt.Sprintf("server log entries, scrubbed, in time order: every WARN and ERROR, newest first while %d MiB holds them, "+
		"then the newest INFO in the room left, each of the newest %d of its kind", serverLogBytes>>20, serverLogFetch), collect: collectServerLog,
		limit: serverLogBytes + 64<<10},
	{file: "logs/clients.log", about: fmt.Sprintf("the newest %d entries client apps reported, scrubbed", clientLogMax), collect: collectClientLog,
		limit: 2 << 20},
}

// queries runs a section's queries one at a time. One that fails, as on a
// database older or newer than the server, is named with its error in the
// section's failedQueries, and the rest go on.
type queries struct {
	r      *Report
	ctx    context.Context
	out    map[string]any
	failed map[string]string
}

func (r *Report) queries(ctx context.Context) *queries {
	return &queries{r: r, ctx: ctx, out: map[string]any{}, failed: map[string]string{}}
}

// add puts q's rows at key and returns them; nil if it failed.
func (q *queries) add(key, sql string, args ...any) []row {
	rows, err := q.r.query(q.ctx, sql, args...)
	if err != nil {
		q.fail(key, err)
		return nil
	}
	q.out[key] = rows
	return rows
}

func (q *queries) fail(key string, err error) { q.failed[key] = err.Error() }

// result is the section, and an error naming how many queries failed.
func (q *queries) result() (any, error) {
	if len(q.failed) == 0 {
		return q.out, nil
	}
	q.out["failedQueries"] = q.failed
	return q.out, fmt.Errorf("%d of its queries failed; see failedQueries", len(q.failed))
}

func collectConfig(ctx context.Context, r *Report) (any, error) {
	q := r.queries(ctx)
	q.add("settings", `SELECT tasks_paused, gravatar, metadata_source, metadata_mode, read_ahead_seconds, max_transcodes,
		transcode_cache_cap_bytes, email_enabled, smtp_port, smtp_encryption, requests_enabled, requests_auto_approve, skip_segments,
		tmdb_key IS NOT NULL AND tmdb_key <> '' AS tmdb_key_set, smtp_host IS NOT NULL AND smtp_host <> '' AS smtp_host_set,
		smtp_username IS NOT NULL AND smtp_username <> '' AS smtp_username_set, smtp_password IS NOT NULL AND smtp_password <> '' AS smtp_password_set,
		tls_key IS NOT NULL AS tls_key_set, tls_certificate IS NOT NULL AS tls_certificate_set, created_at, modified_at FROM server_info`)
	env := map[string]string{}
	for _, kv := range os.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		if !strings.HasPrefix(k, "RABBIT_EARS_") {
			continue
		}
		switch k {
		case "RABBIT_EARS_PORT", "RABBIT_EARS_DEVELOPMENT":
			env[k] = v
		case "RABBIT_EARS_DB", "RABBIT_EARS_DATA":
			env[k] = r.s.Path(v)
		case "RABBIT_EARS_URL", "RABBIT_EARS_TMDB_URL":
			env[k] = r.s.Text(v)
		default:
			env[k] = Secret(v)
		}
	}
	q.add("ssoProviders", `SELECT id AS "sso:id", enabled, links_by_email, client_secret IS NOT NULL AND client_secret <> '' AS client_secret_set,
		required_group IS NOT NULL AS requires_group, issuer, created_at FROM sso_provider`)
	q.add("webhooks", `SELECT w.id AS "webhook:id", enabled, last_attempt_at, last_status, last_error,
		(SELECT group_concat(kind) FROM webhook_kind k WHERE k.webhook_id = w.id) AS kinds FROM webhook w`)
	q.add("extensions", `SELECT id AS "extension:id", version, base_url, server_url, created_at FROM extension`)
	q.add("apiKeys", `SELECT id AS "api-key:id", access, account_id AS "profile:owner", expires_at, last_used_at, created_at FROM api_key`)
	scheme := ""
	if i := strings.Index(r.src.PublicURL, "://"); i > 0 {
		scheme = r.src.PublicURL[:i]
	}
	for k, v := range map[string]any{
		"environment":    env,
		"databasePath":   r.s.Path(r.src.DBPath),
		"dataDir":        r.s.Path(r.src.DataDir),
		"listen":         fmt.Sprintf(":%d (TCP for HTTP and HTTPS on one port, UDP for discovery)", r.src.Port),
		"tls":            fixed("HTTPS on the same port with the server's own self-signed certificate once first run has made its key"),
		"publicUrl":      map[string]any{"set": r.src.PublicURL != "", "scheme": scheme, "address": r.s.Text(r.src.PublicURL)},
		"reverseProxy":   fixed("a reverse proxy on this host is trusted for X-Forwarded-For only while the public URL is set; see logs for its warning"),
		"timeZoneOffset": time.Now().Format("-07:00"),
	} {
		q.out[k] = v
	}
	return q.result()
}

// libraries lists the libraries in token order.
func (r *Report) libraries(ctx context.Context) ([]row, error) {
	return r.query(ctx, `SELECT id AS "library:id", kind, scan_hour, watch_files, last_scanned_at, created_at FROM library ORDER BY created_at, id`)
}

func collectLibraries(ctx context.Context, r *Report) (any, error) {
	q := r.queries(ctx)
	if libs, err := r.libraries(ctx); err != nil {
		q.fail("libraries", err)
	} else {
		q.out["libraries"] = libs
	}
	// A file belongs to its library through its edition's item.
	const files = `FROM media_file f JOIN edition_file ef ON ef.media_file_id = f.id JOIN edition e ON e.id = ef.edition_id
		JOIN item i ON i.id = e.item_id`
	for k, sql := range map[string]string{
		"items": `SELECT library_id AS "library:library", kind, COUNT(*) AS items,
			SUM(NOT EXISTS (SELECT 1 FROM item_metadata m WHERE m.item_id = item.id AND m.status = 'matched')) AS unmatched
			FROM item GROUP BY library_id, kind`,
		"files": `SELECT i.library_id AS "library:library", COUNT(DISTINCT f.id) AS files, SUM(f.missing_at IS NOT NULL) AS missing,
			SUM(f.probed_at IS NULL) AS unprobed, SUM(f.probe_failed_at IS NOT NULL) AS probe_failed, SUM(f.size_bytes) AS bytes ` + files + `
			GROUP BY i.library_id`,
		"orphanFiles":     `SELECT COUNT(*) AS files FROM media_file f WHERE NOT EXISTS (SELECT 1 FROM edition_file ef WHERE ef.media_file_id = f.id)`,
		"containers":      `SELECT i.library_id AS "library:library", f.container, COUNT(DISTINCT f.id) AS files ` + files + ` GROUP BY 1, 2 ORDER BY 1, 3 DESC`,
		"probeErrors":     `SELECT i.library_id AS "library:library", f.id AS "media-file:file", f.path AS "path:path", f.probe_failed_at, f.probe_error ` + files + ` WHERE f.probe_failed_at IS NOT NULL ORDER BY f.probe_failed_at DESC LIMIT 50`,
		"keyframeProbes":  `SELECT i.library_id AS "library:library", COUNT(*) AS probed, SUM(k.failed) AS failed FROM keyframe_probe k JOIN edition_file ef ON ef.media_file_id = k.media_file_id JOIN edition e ON e.id = ef.edition_id JOIN item i ON i.id = e.item_id GROUP BY 1`,
		"segmentAnalysis": `SELECT COUNT(*) AS analyzed, SUM(failed) AS failed FROM segment_analysis`,
		"video": `SELECT i.library_id AS "library:library", t.codec, t.profile, t.level, t.bit_depth, COALESCE(t.hdr_format, 'SDR') AS hdr, t.dv_profile,
			CASE WHEN t.height >= 2000 THEN '2160p' WHEN t.height >= 1000 THEN '1080p' WHEN t.height >= 700 THEN '720p' ELSE 'SD' END AS resolution,
			round(t.frame_rate, 2) AS frame_rate, t.pixel_format, COUNT(DISTINCT f.id) AS files, round(avg(f.bitrate)) AS avg_bitrate, max(f.bitrate) AS max_bitrate
			` + files + ` JOIN track t ON t.media_file_id = f.id AND t.kind = 'video' GROUP BY 1,2,3,4,5,6,7,8,9,10 ORDER BY 1, files DESC LIMIT 300`,
		"audio": `SELECT i.library_id AS "library:library", t.codec, t.profile, t.channels, t.channel_layout, t.sample_rate, COUNT(*) AS tracks
			` + files + ` JOIN track t ON t.media_file_id = f.id AND t.kind = 'audio' GROUP BY 1,2,3,4,5,6 ORDER BY 1, tracks DESC LIMIT 300`,
		"subtitles": `SELECT i.library_id AS "library:library", t.codec, t.subtitle_is_text, t.is_forced, COUNT(*) AS tracks
			` + files + ` JOIN track t ON t.media_file_id = f.id AND t.kind = 'subtitle' GROUP BY 1,2,3,4 ORDER BY 1, tracks DESC`,
		"previews":      `SELECT COUNT(*) AS files_with_previews FROM seek_preview`,
		"previewFailed": `SELECT COUNT(*) AS files FROM media_file WHERE previews_failed_for IS NOT NULL`,
	} {
		q.add(k, sql)
	}
	return q.result()
}

func collectAccess(ctx context.Context, r *Report) (any, error) {
	q := r.queries(ctx)
	q.add("profiles", `SELECT id AS "profile:id", kind, is_admin, household_id AS "household:household",
		password_hash IS NOT NULL AS has_password, pin_hash IS NOT NULL AS has_pin, pin_failures, pin_locked_until AS pin_locked_until_at,
		filter_mode, movie_ceiling, tv_ceiling, hide_kids_content, revoked_at,
		(SELECT COUNT(*) FROM account_identity ai WHERE ai.account_id = account.id) AS sso_links,
		(SELECT COUNT(*) FROM account_allow aa WHERE aa.account_id = account.id) AS allow_list_items,
		(SELECT COUNT(*) FROM device d WHERE d.account_id = account.id AND d.revoked_at IS NULL AND d.deleted_at IS NULL) AS devices,
		created_at FROM account ORDER BY created_at, id`)
	// A household's members are its own profiles and those shared into it.
	for _, h := range q.add("households", `SELECT h.id AS "household:id", h.adult_id AS "profile:owner",
		(SELECT group_concat(hex(account_id)) FROM membership m WHERE m.household_id = h.id) AS members_hex FROM household h ORDER BY h.created_at, h.id`) {
		for i, f := range h {
			if f.key == "members_hex" {
				h[i] = field{"members", r.hexIDs("profile", f.val)}
			}
		}
	}
	q.add("visibility", `SELECT profile_id AS "profile:profile", COUNT(*) AS sees_people FROM account_visible GROUP BY profile_id`)
	if matrix, err := r.matrix(ctx); err != nil {
		q.fail("libraryAccess", err)
	} else {
		q.out["libraryAccess"] = map[string]any{
			"about": fixed("top-level items (movies, shows, artists, channels) each profile may browse in each library, by the same rules the API applies"),
			"rows":  matrix,
		}
	}
	return q.result()
}

func (r *Report) hexIDs(kind string, v any) []string {
	s, _ := v.(string)
	out := []string{}
	for h := range strings.SplitSeq(s, ",") {
		if len(h) != 32 {
			continue
		}
		if id, err := uid.Parse(strings.ToLower(h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32])); err == nil {
			out = append(out, r.s.ID(kind, id))
		}
	}
	return out
}

// matrix counts, for every profile and library, the top-level items the
// profile may browse and the library holds.
func (r *Report) matrix(ctx context.Context) ([]row, error) {
	ids, err := collect(ctx, r, db.Column[uid.ID], `SELECT id FROM account ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	totals := map[uid.ID]int{}
	libs, err := collect(ctx, r, scanLibCount, `SELECT library_id, COUNT(*) FROM item WHERE parent_id IS NULL GROUP BY library_id`)
	if err != nil {
		return nil, err
	}
	for _, l := range libs {
		totals[l.id] = l.n
	}
	repo := account.New(r.src.DB)
	var out []row
	for _, id := range ids {
		a, err := repo.Get(id)
		if err != nil {
			return nil, err
		}
		args := append([]any{nil, nil, nil, nil, nil}, service.BrowseAudienceFor(a).Args()...)
		seen, err := collect(ctx, r, scanLibCount, `SELECT library_id, COUNT(*) FROM item WHERE parent_id IS NULL AND `+item.VisibleWhere+
			` GROUP BY library_id`, args...)
		if err != nil {
			return nil, err
		}
		sees := map[uid.ID]int{}
		for _, c := range seen {
			sees[c.id] = c.n
		}
		for _, l := range libs {
			out = append(out, row{{"profile", r.s.ID("profile", id)}, {"library", r.s.ID("library", l.id)},
				{"visible", sees[l.id]}, {"total", totals[l.id]}})
		}
	}
	return out, nil
}

type libCount struct {
	id uid.ID
	n  int
}

func scanLibCount(s db.Scanner) (libCount, error) {
	var c libCount
	return c, s.Scan(&c.id, &c.n)
}

func collect[T any](ctx context.Context, r *Report, scan func(db.Scanner) (T, error), q string, args ...any) ([]T, error) {
	rows, err := r.src.DB.QueryContext(ctx, q, args...)
	return db.Collect(rows, err, scan)
}

func collectWatcher(_ context.Context, r *Report) (any, error) {
	if r.src.Watcher == nil {
		return nil, errors.New("no running server: file watching is not running")
	}
	st := r.src.Watcher.State()
	watched, skipped := map[string]int{}, map[string]int{}
	for p, n := range st.Watched {
		watched[r.s.Path(p)] = n
	}
	for p, n := range st.Skipped {
		skipped[r.s.Path(p)] = n
	}
	away := make([]string, 0, len(st.Away))
	for _, p := range st.Away {
		away = append(away, r.s.Path(p))
	}
	slices.Sort(away)
	return map[string]any{"budget": st.Budget, "watches": st.Watches, "errors": st.Errors, "watched": watched, "skipped": skipped, "away": away}, nil
}

func collectDatabase(ctx context.Context, r *Report) (any, error) {
	out := map[string]any{}
	v, err := db.Version(r.src.DB)
	if err != nil {
		return nil, err
	}
	out["schemaVersion"], out["latestSchemaVersion"] = v, db.LatestVersion()
	out["sqliteVersion"], _ = r.one(ctx, `SELECT sqlite_version()`)
	pragmas := map[string]any{}
	for _, p := range []string{"journal_mode", "synchronous", "foreign_keys", "busy_timeout", "page_size", "page_count", "freelist_count",
		"cache_size", "auto_vacuum", "wal_autocheckpoint", "user_version"} {
		pragmas[p], _ = r.one(ctx, `PRAGMA `+p)
	}
	out["pragmas"] = pragmas
	files := map[string]any{}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if st, err := os.Stat(r.src.DBPath + suffix); err == nil {
			files["db"+suffix] = st.Size()
		}
	}
	out["fileBytes"] = files
	tables, err := collect(ctx, r, db.Column[string], `SELECT name FROM sqlite_schema WHERE type = 'table' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	counts := row{}
	for _, t := range tables {
		n, err := r.one(ctx, `SELECT COUNT(*) FROM "`+strings.ReplaceAll(t, `"`, `""`)+`"`)
		if err != nil {
			n = err.Error()
		}
		counts = append(counts, field{t, n})
	}
	out["rows"] = counts
	check, err := collect(ctx, r, db.Column[string], `PRAGMA quick_check`)
	if err != nil {
		out["quickCheck"] = err.Error()
	} else {
		out["quickCheck"] = check
	}
	return out, nil
}

func collectTasks(ctx context.Context, r *Report) (any, error) {
	q := r.queries(ctx)
	q.add("tasks", `SELECT id AS "task:id", kind, interval_seconds, enabled, next_run_at, run_requested_at FROM task ORDER BY kind`)
	q.add("recentRuns", `SELECT r.task_id AS "task:task", t.kind, r.status, round(r.progress, 3) AS progress, r.started_at, r.finished_at,
		(r.finished_at - r.started_at) / 1000.0 AS seconds, r.summary, r.error FROM task_run r JOIN task t ON t.id = r.task_id
		ORDER BY r.started_at DESC LIMIT 200`)
	q.add("byKind", `SELECT t.kind, COUNT(*) AS runs, SUM(r.status = 'failed') AS failed, round(avg((r.finished_at - r.started_at) / 1000.0), 1) AS avg_seconds,
		max(r.started_at) AS last_started_at FROM task_run r JOIN task t ON t.id = r.task_id GROUP BY t.kind ORDER BY t.kind`)
	return q.result()
}

func collectDevices(ctx context.Context, r *Report) (any, error) {
	return r.query(ctx, `SELECT id AS "device:id", platform, model, app_version, account_id AS "profile:owner", profile_id AS "profile:active_profile",
		household_id AS "household:household", linked, last_seen_at, locked_at, revoked_at, deleted_at, created_at FROM device ORDER BY last_seen_at DESC`)
}

func collectPlayback(ctx context.Context, r *Report) (any, error) {
	q := r.queries(ctx)
	out := q.out
	sessions := q.add("sessions", `SELECT s.id AS "session:id", s.device_id AS "device:device", d.platform, d.model, d.app_version,
		s.account_id AS "profile:profile", s.item_id AS "item:item", i.kind AS item_kind, s.media_file_id AS "media-file:file", f.container,
		f.bitrate AS file_bitrate, f.duration_ms AS file_duration_ms, s.started_at, s.ended_at, s.end_reason, s.end_message, s.client_ip, s.local,
		s.station, s.current_entry, s.position_ms FROM playback_session s JOIN device d ON d.id = s.device_id JOIN item i ON i.id = s.item_id
		JOIN media_file f ON f.id = s.media_file_id ORDER BY s.started_at DESC LIMIT 100`)
	for _, s := range sessions {
		r.addressCell(s, "client_ip")
	}
	q.add("planEntries", `SELECT p.session_id AS "session:session", p.position, p.verdict, p.video_action, p.audio_action, p.subtitle_action,
		p.bad, p.bad_reason, p.audio_channels, p.video_codec, p.encoder, p.tone_map, p.top_height, p.top_bitrate, p.single_rung, p.floor_rung, p.ts_segments
		FROM session_plan_entry p WHERE p.session_id IN (SELECT id FROM playback_session ORDER BY started_at DESC LIMIT 100) ORDER BY p.session_id, p.position`)
	q.add("tracksOfSessionFiles", `SELECT t.media_file_id AS "media-file:file", t.stream_index, t.kind, t.codec, t.profile, t.level, t.language, t.is_default,
		t.is_forced, t.bitrate, t.width, t.height, round(t.frame_rate, 3) AS frame_rate, t.bit_depth, t.pixel_format, t.color_primaries, t.color_transfer,
		t.hdr_format, t.dv_profile, t.channels, t.channel_layout, t.sample_rate, t.subtitle_is_text FROM track t
		WHERE t.media_file_id IN (SELECT media_file_id FROM playback_session ORDER BY started_at DESC LIMIT 100) ORDER BY 1, 2`)
	q.add("throughput", `SELECT session_id AS "session:session", COUNT(*) AS samples, min(measured_bitrate) AS min_bitrate,
		round(avg(measured_bitrate)) AS avg_bitrate, max(measured_bitrate) AS max_bitrate, min(buffer_ms) AS min_buffer_ms, max(stall_count) AS stalls,
		min(rung_height) AS lowest_rung_height, max(rung_height) AS highest_rung_height, min(at) AS first_at, max(at) AS last_at
		FROM throughput_sample WHERE session_id IN (SELECT id FROM playback_session ORDER BY started_at DESC LIMIT 100) GROUP BY session_id`)
	q.add("conversions", `SELECT id AS "conversion:id", media_file_id AS "media-file:file", verdict, video_action, video_codec, tone_map, height, bitrate,
		audio_action, audio_channels, container, status, predicted_bytes, size_bytes, error, created_at, started_at, finished_at
		FROM conversion ORDER BY created_at DESC LIMIT 50`)
	q.add("limits", `SELECT max_transcodes, transcode_cache_cap_bytes, read_ahead_seconds FROM server_info`)
	if e := r.src.Engine; e != nil {
		encoders, slots := e.Active()
		out["engine"] = map[string]any{"cacheBytes": e.Usage(), "encoders": encoders, "slotsHeld": slots}
		var runs []row
		for _, run := range e.Runs() {
			runs = append(runs, row{{"session", r.s.ID("session", run.SessionID)}, {"started_at", run.Started.UTC()}, {"ended_at", run.Ended.UTC()},
				{"from_segment", run.FromSegment}, {"segments", run.Segments}, {"running_seconds", run.Running.Seconds()},
				{"speed_x_realtime", run.Speed}, {"stopped_by_server", run.Stopped}, {"device", run.Device}, {"error", run.Err}, {"stderr_tail", run.Stderr},
				{"ffmpeg", r.args(run.Args)}})
		}
		out["encoderRuns"] = runs
	} else {
		out["engine"] = fixed("no running server: encoder runs are kept only in a running server's memory")
	}
	if d := r.src.Decisions; d != nil {
		var ds []row
		for _, x := range d.List() {
			ds = append(ds, row{{"at", x.At.UTC()}, {"session", r.s.ID("session", x.SessionID)}, {"device", r.s.ID("device", x.DeviceID)},
				{"profile", r.s.ID("profile", x.AccountID)}, {"what", x.What}, {"verdict", x.Verdict}, {"reason", x.Reason},
				{"client_capabilities", x.Snapshot}})
		}
		out["decisions"] = ds
	}
	q.add("loggedCommands", `SELECT at AS at, session_id AS "session:session", level, transcode_reason, ffmpeg_command FROM log_entry
		WHERE ffmpeg_command IS NOT NULL OR transcode_reason IS NOT NULL ORDER BY at DESC LIMIT 100`)
	return q.result()
}

// addressCell shows a row's address column by its token and class.
func (r *Report) addressCell(rw row, key string) {
	for i, f := range rw {
		if s, ok := f.val.(string); ok && f.key == key && s != "" {
			rw[i].val = r.s.Text(s)
		}
	}
}

// args shows an ffmpeg command one argument at a time, each path
// tokenized whole, spaces and all.
func (r *Report) args(args []string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		if strings.HasPrefix(a, "/") {
			out[i] = r.s.Path(a)
		} else {
			out[i] = a
		}
	}
	return out
}

func collectStorage(ctx context.Context, r *Report) (any, error) {
	var dirs []row
	add := func(label, p string) {
		dirs = append(dirs, append(row{{"role", label}, {"path", r.s.Path(p)}}, inspect(ctx, p)...))
	}
	add("data", r.src.DataDir)
	add("database folder", filepath.Dir(r.src.DBPath))
	for _, sub := range []string{"transcode", "cache", "images", "thumbnails", "previews"} {
		add("data/"+sub, filepath.Join(r.src.DataDir, sub))
	}
	rows, err := r.src.DB.QueryContext(ctx, `SELECT f.library_id, f.path FROM library_folder f JOIN library l ON l.id = f.library_id ORDER BY l.created_at, l.id`)
	if err != nil {
		return nil, err
	}
	type folder struct {
		lib uid.ID
		p   string
	}
	var folders []folder
	for rows.Next() {
		var f folder
		if err := rows.Scan(&f.lib, &f.p); err != nil {
			_ = rows.Close()
			return nil, err
		}
		folders = append(folders, f)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for _, f := range folders {
		add("library "+r.s.ID("library", f.lib), f.p)
	}
	return map[string]any{
		"process":     map[string]any{"uid": os.Getuid(), "gid": os.Getgid(), "euid": os.Geteuid(), "groups": groups()},
		"walkLimit":   walkMax,
		"directories": dirs,
	}, nil
}

func groups() []int {
	g, _ := os.Getgroups()
	return g
}

// walkMax bounds the entries a folder's walk visits.
const walkMax = 20000

// inspect is what the server's process finds at p: whether it exists, its
// owner, group and mode in numbers, what the process may do there, its
// volume's file system and free space, and the unreadable entries a
// bounded walk meets.
func inspect(ctx context.Context, p string) row {
	st, err := os.Stat(p)
	if err != nil {
		return row{{"exists", false}, {"error", err.Error()}}
	}
	out := row{{"exists", true}, {"is_dir", st.IsDir()}, {"mode", fmt.Sprintf("%#o", st.Mode().Perm())}}
	if s, ok := st.Sys().(*syscall.Stat_t); ok {
		out = append(out, field{"uid", s.Uid}, field{"gid", s.Gid}, field{"device", uint64(s.Dev)}) //nolint:gosec,unconvert // a device number is not negative
	}
	out = append(out, field{"can_read", unix.Access(p, unix.R_OK) == nil}, field{"can_write", unix.Access(p, unix.W_OK) == nil},
		field{"can_list", unix.Access(p, unix.X_OK) == nil})
	var fsst unix.Statfs_t
	if err := unix.Statfs(p, &fsst); err == nil {
		out = append(out, statfs(p, &fsst)...)
		out = append(out, field{"free_bytes", fsst.Bavail * uint64(fsst.Bsize)}, field{"total_bytes", fsst.Blocks * uint64(fsst.Bsize)}) //nolint:gosec // block size is positive
	}
	if st.IsDir() {
		var entries, unreadable int
		var first string
		_ = filepath.WalkDir(p, func(q string, d fs.DirEntry, err error) error {
			entries++
			if err != nil {
				unreadable++
				if first == "" {
					first = err.Error()
				}
				return nil
			}
			if entries >= walkMax || ctx.Err() != nil {
				return fs.SkipAll
			}
			return nil
		})
		out = append(out, field{"walked_entries", entries}, field{"walk_complete", entries < walkMax && ctx.Err() == nil},
			field{"unreadable_entries", unreadable}, field{"first_unreadable_error", first})
	}
	return out
}
