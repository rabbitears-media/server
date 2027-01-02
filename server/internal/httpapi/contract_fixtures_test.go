package httpapi_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/rabbitears-media/server/server/api"
	"github.com/rabbitears-media/server/server/internal/httpapi"
	"github.com/rabbitears-media/server/server/internal/uid"
)

// Contract fixtures are a seeded server's answers, as served, that clients
// decode in their own tests: current/ as this server answers, and future/
// derived from it as a later server could answer, with unknown properties,
// enum values, feature names, tables and columns.
type fixtureManifest struct {
	Version string         `json:"version"`
	Future  bool           `json:"future"`
	Files   []fixtureEntry `json:"files"`
}

type fixtureEntry struct {
	File        string `json:"file"`
	OperationID string `json:"operationId"`
	Method      string `json:"method"`
	Path        string `json:"path"`
	Status      int    `json:"status"`
}

// TestContractFixtures records into $CONTRACT_FIXTURES_DIR, or a directory
// of the test's own, and checks both sets are whole.
func TestContractFixtures(t *testing.T) {
	dir := os.Getenv("CONTRACT_FIXTURES_DIR")
	if dir == "" {
		dir = t.TempDir()
	}
	current, future := filepath.Join(dir, "current"), filepath.Join(dir, "future")
	recordFixtures(t, current)
	deriveFutureFixtures(t, current, future)
	for _, d := range []string{current, future} {
		checkFixtures(t, d)
	}
}

type fixtureRecorder struct {
	e   *env
	dir string
	m   fixtureManifest
}

func (r *fixtureRecorder) save(name, op, method, path string, status int, body []byte) {
	r.e.t.Helper()
	must(r.e.t, os.WriteFile(filepath.Join(r.dir, name), body, 0o600))
	r.m.Files = append(r.m.Files, fixtureEntry{name, op, method, httpapi.BasePath + path, status})
}

// record saves the answer to method path as name.json, failing unless it is
// want; out, when not nil, receives a 2xx answer.
func (r *fixtureRecorder) record(name, op string, want int, method, path, token string, body, out any) {
	r.e.t.Helper()
	status, raw := r.e.do(method, path, token, body, out)
	if status != want {
		r.e.t.Fatalf("%s %s = %d, want %d: %s", method, path, status, want, raw)
	}
	r.save(name+".json", op, method, path, status, raw)
}

func recordFixtures(t *testing.T, dir string) {
	t.Setenv("TZ", "UTC")
	doc, err := api.GetSpec()
	must(t, err)
	e := newEnvAt(t, doc.Info.Version)
	e.svc.Sync.Dir = t.TempDir()
	// The host's facts and paths stay out of Settings.
	e.svc.Sampler, e.svc.DataDir = &fakeSampler{}, "/data/rabbit-ears"
	e.svc.Port, e.svc.DatabasePath = 8477, "/data/rabbit-ears/rabbit-ears.db"
	must(t, os.MkdirAll(dir, 0o750)) //nolint:gosec // within the fixtures directory asked for
	r := &fixtureRecorder{e: e, dir: dir, m: fixtureManifest{Version: doc.Info.Version}}
	me, tok := e.admin.account.ID, e.admin.token
	profile := "/profiles/" + itoa(me)

	films, tv := e.library("movies"), e.library("tv")
	movie := e.film(films, "Lantern", "2001-01-01", "PG")
	e.expect(201, "POST", "/media-files", tok, map[string]any{"itemId": movie, "path": e.onDisk("/films/lantern.mp4"),
		"sizeBytes": 1, "durationMs": 5400000, "fileModifiedAt": "2026-01-01T00:00:00Z"}, nil)
	show, ep1 := e.show(tv, "Alpha", "TV-PG")
	season := *e.parentOf(ep1)
	ep2 := e.child(tv, season, "episode", 2)
	e.kid(e.admin, "Kit")
	e.expect(200, "PUT", profile+"/watch-state/"+itoa(ep1), tok, map[string]any{"watched": true, "positionMs": 0}, nil)
	// Home's Next up.
	e.expect(200, "PUT", runPath(me, show), tok, map[string]any{"episodeId": ep2}, nil)
	time.Sleep(2 * time.Millisecond)
	e.expect(200, "PUT", profile+"/watch-state/"+itoa(movie), tok, map[string]any{"watched": false, "positionMs": 600000}, nil)

	r.record("getHealth", "getHealth", 200, "GET", "/health", "", nil, nil)
	r.record("getMe", "getMe", 200, "GET", "/me", tok, nil, nil)
	r.record("getSettings", "getSettings", 200, "GET", "/settings", tok, nil, nil)
	r.record("listProfiles", "listProfiles", 200, "GET", "/profiles", tok, nil, nil)
	r.record("setProfilePreferences", "setProfilePreferences", 200, "PUT", profile+"/preferences", tok,
		map[string]any{"autoplay": true, "skipForwardSeconds": 30}, nil)
	r.record("getHome", "getHome", 200, "GET", profile+"/home?date="+inSeason, tok, nil, nil)
	r.record("listLibraries", "listLibraries", 200, "GET", "/libraries", tok, nil, nil)
	r.record("listItems-library", "listItems", 200, "GET", "/items?libraryId="+itoa(films), tok, nil, nil)
	r.record("getItem-movie", "getItem", 200, "GET", "/items/"+itoa(movie), tok, nil, nil)
	r.record("getItem-show", "getItem", 200, "GET", "/items/"+itoa(show), tok, nil, nil)
	r.record("listItems-seasons", "listItems", 200, "GET", "/items?parentId="+itoa(show), tok, nil, nil)
	r.record("listItems-episodes", "listItems", 200, "GET", "/items?parentId="+itoa(season), tok, nil, nil)
	r.record("getShowProgress", "getShowProgress", 200, "GET", profile+"/show-progress/"+itoa(show), tok, nil, nil)
	r.record("listWatchStates", "listWatchStates", 200, "GET", profile+"/watch-state", tok, nil, nil)
	r.record("search", "search", 200, "GET", "/search?q=Lantern", tok, nil, nil)
	r.record("startPlayback", "startPlayback", 201, "POST", "/playback/sessions", tok,
		map[string]any{"profileId": me, "itemId": movie, "snapshot": snapshot()}, nil)
	r.record("listDevices", "listDevices", 200, "GET", "/devices", tok, nil, nil)
	r.record("getSyncChanges", "getSyncChanges", 200, "GET", "/sync/changes?schema=1", tok, nil, nil)

	res := e.syncGet("/sync/snapshot?schema=1", tok)
	raw, err := io.ReadAll(res.Body)
	_ = res.Body.Close()
	must(t, err)
	if res.StatusCode != 200 {
		t.Fatalf("snapshot %d: %s", res.StatusCode, raw)
	}
	r.save("snapshot.sqlite", "getSyncSnapshot", "GET", "/sync/snapshot?schema=1", res.StatusCode, raw)
	snap := filepath.Join(dir, "snapshot.sqlite")
	dumpSchema(t, snap)
	var version int64
	withSQLite(t, snap, func(d *sql.DB) { must(t, d.QueryRow(`SELECT version FROM replica_meta`).Scan(&version)) })
	e.expect(200, "PUT", profile+"/watch-state/"+itoa(movie), tok, map[string]any{"watched": false, "positionMs": 900000}, nil)
	r.record("getSyncChanges-diff", "getSyncChanges", 200, "GET", fmt.Sprintf("/sync/changes?schema=1&afterVersion=%d", version), tok, nil, nil)

	r.record("getItem-404", "getItem", 404, "GET", "/items/"+itoa(uid.N(999)), tok, nil, nil)
	r.record("getMe-401", "getMe", 401, "GET", "/me", "", nil, nil)
	writeManifest(t, dir, r.m)
}

func withSQLite(t *testing.T, path string, f func(*sql.DB)) {
	t.Helper()
	d, err := sql.Open("sqlite", "file:"+path)
	must(t, err)
	defer func() { must(t, d.Close()) }()
	f(d)
}

// dumpSchema writes path's schema beside it, as path with .sql for its
// extension.
func dumpSchema(t *testing.T, path string) {
	t.Helper()
	var b strings.Builder
	withSQLite(t, path+"?mode=ro", func(d *sql.DB) {
		rows, err := d.Query(`SELECT sql FROM sqlite_master WHERE sql IS NOT NULL ORDER BY rowid`)
		must(t, err)
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var s string
			must(t, rows.Scan(&s))
			b.WriteString(s + ";\n")
		}
		must(t, rows.Err())
	})
	must(t, os.WriteFile(strings.TrimSuffix(path, filepath.Ext(path))+".sql", []byte(b.String()), 0o600)) //nolint:gosec // within the fixtures directory asked for
}

func writeManifest(t *testing.T, dir string, m fixtureManifest) {
	t.Helper()
	b, err := json.MarshalIndent(m, "", "  ")
	must(t, err)
	must(t, os.WriteFile(filepath.Join(dir, "manifest.json"), append(b, '\n'), 0o600)) //nolint:gosec // within the fixtures directory asked for
}

func readManifest(t *testing.T, dir string) fixtureManifest {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "manifest.json")) //nolint:gosec // within the fixtures directory asked for
	must(t, err)
	var m fixtureManifest
	must(t, json.Unmarshal(b, &m))
	return m
}

// deriveFutureFixtures writes to the set from with, by the spec's schemas:
// an unknown property in every object; in every array of objects whose
// items have enum properties, a copy of the last with each it holds set to
// an unknown value and a new id; an unknown name in Health.features; and an
// unknown table, and an unknown column in every table, in the snapshot.
func deriveFutureFixtures(t *testing.T, from, to string) {
	t.Helper()
	doc, err := api.GetSpec()
	must(t, err)
	must(t, os.RemoveAll(to))       //nolint:gosec // within the fixtures directory asked for
	must(t, os.MkdirAll(to, 0o750)) //nolint:gosec // within the fixtures directory asked for
	m := readManifest(t, from)
	m.Future = true
	for _, f := range m.Files {
		raw, err := os.ReadFile(filepath.Join(from, f.File)) //nolint:gosec // within the fixtures directory asked for
		must(t, err)
		if filepath.Ext(f.File) == ".sqlite" {
			p := filepath.Join(to, f.File)
			must(t, os.WriteFile(p, raw, 0o600)) //nolint:gosec // within the fixtures directory asked for
			futureSnapshot(t, p)
			dumpSchema(t, p)
			continue
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		var v any
		must(t, dec.Decode(&v))
		v = futureValue(v, responseSchema(t, doc, f))
		if f.OperationID == "getHealth" {
			h := v.(map[string]any)
			features, _ := h["features"].([]any)
			h["features"] = append(features, "future-feature")
		}
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		must(t, enc.Encode(v))
		must(t, os.WriteFile(filepath.Join(to, f.File), bytes.TrimSuffix(b.Bytes(), []byte("\n")), 0o600)) //nolint:gosec // within the fixtures directory asked for
	}
	writeManifest(t, to, m)
}

func responseSchema(t *testing.T, doc *openapi3.T, f fixtureEntry) *openapi3.Schema {
	t.Helper()
	for _, item := range doc.Paths.Map() {
		for _, op := range item.Operations() {
			if op.OperationID != f.OperationID {
				continue
			}
			res := op.Responses.Status(f.Status)
			if res == nil || res.Value == nil {
				t.Fatalf("%s answers no %d", f.OperationID, f.Status)
			}
			if mt := res.Value.Content.Get("application/json"); mt != nil && mt.Schema != nil {
				return mt.Schema.Value
			}
			t.Fatalf("%s %d has no JSON schema", f.OperationID, f.Status)
		}
	}
	t.Fatalf("no operation %s", f.OperationID)
	return nil
}

// fixtureProperties are s's properties, its compositions' included.
func fixtureProperties(s *openapi3.Schema) map[string]*openapi3.Schema {
	out := map[string]*openapi3.Schema{}
	if s == nil {
		return out
	}
	for name, p := range s.Properties {
		out[name] = p.Value
	}
	for _, group := range []openapi3.SchemaRefs{s.AllOf, s.OneOf, s.AnyOf} {
		for _, c := range group {
			for name, p := range fixtureProperties(c.Value) {
				if out[name] == nil {
					out[name] = p
				}
			}
		}
	}
	return out
}

func isEnumString(s *openapi3.Schema) bool {
	if s == nil {
		return false
	}
	if len(s.Enum) > 0 && (s.Type == nil || s.Type.Includes(openapi3.TypeString)) {
		return true
	}
	for _, group := range []openapi3.SchemaRefs{s.AllOf, s.OneOf, s.AnyOf} {
		for _, c := range group {
			if isEnumString(c.Value) {
				return true
			}
		}
	}
	return false
}

func fixtureItems(s *openapi3.Schema) *openapi3.Schema {
	if s == nil {
		return nil
	}
	if s.Items != nil {
		return s.Items.Value
	}
	for _, group := range []openapi3.SchemaRefs{s.AllOf, s.OneOf, s.AnyOf} {
		for _, c := range group {
			if it := fixtureItems(c.Value); it != nil {
				return it
			}
		}
	}
	return nil
}

func futureValue(v any, s *openapi3.Schema) any {
	switch x := v.(type) {
	case map[string]any:
		props := fixtureProperties(s)
		for k, val := range x {
			p := props[k]
			if p == nil && s != nil && s.AdditionalProperties.Schema != nil {
				p = s.AdditionalProperties.Schema.Value
			}
			x[k] = futureValue(val, p)
		}
		x["futureField"] = "x"
		return x
	case []any:
		items := fixtureItems(s)
		if last, ok := lastObject(x); ok {
			var enums []string
			for name, p := range fixtureProperties(items) {
				if _, there := last[name]; there && isEnumString(p) {
					enums = append(enums, name)
				}
			}
			if len(enums) > 0 {
				c := copyJSON(last).(map[string]any)
				for _, name := range enums {
					c[name] = "future-value"
				}
				if _, ok := c["id"].(string); ok {
					c["id"] = uid.New().String()
				}
				x = append(x, c)
			}
		}
		for i := range x {
			x[i] = futureValue(x[i], items)
		}
		return x
	}
	return v
}

func lastObject(a []any) (map[string]any, bool) {
	if len(a) == 0 {
		return nil, false
	}
	o, ok := a[len(a)-1].(map[string]any)
	return o, ok
}

func copyJSON(v any) any {
	switch x := v.(type) {
	case map[string]any:
		c := make(map[string]any, len(x))
		for k, val := range x {
			c[k] = copyJSON(val)
		}
		return c
	case []any:
		c := make([]any, len(x))
		for i, val := range x {
			c[i] = copyJSON(val)
		}
		return c
	}
	return v
}

// futureSnapshot adds a table and a column to every table of the replica at
// path, leaving its views as they are.
func futureSnapshot(t *testing.T, path string) {
	t.Helper()
	withSQLite(t, path, func(d *sql.DB) {
		rows, err := d.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
		must(t, err)
		var tables []string
		for rows.Next() {
			var n string
			must(t, rows.Scan(&n))
			tables = append(tables, n)
		}
		must(t, rows.Err())
		_ = rows.Close()
		for _, n := range tables {
			_, err := d.Exec(`ALTER TABLE "` + n + `" ADD COLUMN future_column TEXT`)
			must(t, err)
		}
		_, err = d.Exec(`CREATE TABLE future_table (id TEXT PRIMARY KEY, value TEXT);
			INSERT INTO future_table (id, value) VALUES ('future-id', 'x')`)
		must(t, err)
	})
}

// checkFixtures fails unless every file dir's manifest lists is there and
// reads as what it is.
func checkFixtures(t *testing.T, dir string) {
	t.Helper()
	m := readManifest(t, dir)
	if m.Version == "" || len(m.Files) == 0 {
		t.Fatalf("%s: manifest %+v", dir, m)
	}
	for _, f := range m.Files {
		p := filepath.Join(dir, f.File)
		if filepath.Ext(f.File) == ".sqlite" {
			withSQLite(t, p+"?mode=ro", func(d *sql.DB) {
				var n int
				must(t, d.QueryRow(`SELECT count(*) FROM replica_meta`).Scan(&n))
			})
			continue
		}
		b, err := os.ReadFile(p) //nolint:gosec // within the fixtures directory asked for
		must(t, err)
		if !json.Valid(b) {
			t.Errorf("%s is not JSON", p)
		}
	}
}
