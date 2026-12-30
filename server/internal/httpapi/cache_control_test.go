package httpapi_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rabbitears-media/server/server/internal/db/dbtest"
	"github.com/rabbitears-media/server/server/internal/uid"
)

// JSON answers, errors among them, are never stored by a client's HTTP
// cache; an image keeps the caching its operation sets.
func TestJSONAnswersAreNotStored(t *testing.T) {
	e := newEnv(t)
	data := t.TempDir()
	dbtest.DataDir(t, data)
	frame := filepath.Join(data, "thumbnails", "local", "0123abcd.jpg")
	must(t, os.MkdirAll(filepath.Dir(frame), 0o750))
	must(t, os.WriteFile(frame, []byte("frame"), 0o600))
	for path, want := range map[string]string{
		"/items?kind=movie":           "no-store",
		"/items/" + itoa(uid.New()):   "no-store",
		"/health":                     "no-store",
		"/artwork/local/0123abcd.jpg": "private, max-age=31536000, immutable",
	} {
		if res, _ := e.raw("GET", path, e.plain.token); res.Header.Get("Cache-Control") != want {
			t.Errorf("%s: %d %q, want %q", path, res.StatusCode, res.Header.Get("Cache-Control"), want)
		}
	}
}
