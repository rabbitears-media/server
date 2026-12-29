package httpapi_test

import (
	"testing"

	"github.com/rabbitears-media/server/server/api"
)

// A client built for a newer server may send properties this one does not
// know; the server ignores them and applies the rest.
func TestUnknownRequestPropertiesAreIgnored(t *testing.T) {
	e := newEnv(t)
	path := "/profiles/" + itoa(e.plain.account.ID) + "/preferences"
	var got api.Account
	e.expect(200, "PUT", path, e.plain.token, map[string]any{
		"autoplay": false, "skipForwardSeconds": 30, "fromTheFuture": map[string]any{"x": 1},
	}, &got)
	if got.Autoplay == nil || *got.Autoplay || got.SkipForwardSeconds == nil || *got.SkipForwardSeconds != 30 {
		t.Fatalf("autoplay %v, skipForwardSeconds %v", got.Autoplay, got.SkipForwardSeconds)
	}
}
