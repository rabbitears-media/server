package httpapi_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/rabbitears-media/server/server/api"
)

// The spec's floor for ios is 0.60.0: 0.9.0 and 0.100.0 tell a numeric
// comparison from a string one.
func TestClientFloor(t *testing.T) {
	e := newEnv(t)
	for _, c := range []struct {
		name    string
		headers []string
		want    int
	}{
		{"below floor", []string{"X-Client-Name", "ios", "X-Client-Api-Version", "0.9.0"}, 426},
		{"below floor, pre-release", []string{"X-Client-Name", "tvos", "X-Client-Api-Version", "0.60.0-rc1"}, 426},
		{"at floor", []string{"X-Client-Name", "ios", "X-Client-Api-Version", "0.60.0"}, 200},
		{"above floor", []string{"X-Client-Name", "ios", "X-Client-Api-Version", "0.100.0"}, 200},
		{"no headers", nil, 200},
		{"name only", []string{"X-Client-Name", "ios"}, 200},
		{"version only", []string{"X-Client-Api-Version", "0.1.0"}, 200},
		{"unknown name", []string{"X-Client-Name", "toaster", "X-Client-Api-Version", "0.1.0"}, 200},
		{"web has no floor", []string{"X-Client-Name", "web", "X-Client-Api-Version", "0.1.0"}, 200},
		{"garbage version", []string{"X-Client-Name", "ios", "X-Client-Api-Version", "old"}, 200},
	} {
		got, _, raw := e.send("GET", "/me", e.plain.token, "", nil, c.headers...)
		if got != c.want {
			t.Errorf("%s: %d, want %d: %s", c.name, got, c.want, raw)
			continue
		}
		if got == 426 {
			var body api.Error
			must(t, json.Unmarshal(raw, &body))
			if body.Code != api.ErrorCodeClientTooOld || !strings.Contains(body.Message, "0.60.0") {
				t.Errorf("%s: %+v", c.name, body)
			}
		}
	}
	if got, _, raw := e.send("GET", "/health", "", "", nil, "X-Client-Name", "ios", "X-Client-Api-Version", "0.9.0"); got != 200 {
		t.Errorf("health below floor: %d: %s", got, raw)
	}
}
