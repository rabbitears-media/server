package httpapi_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/rabbitears-media/server/server/api"
	"github.com/rabbitears-media/server/server/internal/gravatar"
)

func creditNames(page api.Credits) []string {
	var names []string
	for _, s := range page.Sources {
		names = append(names, s.Name)
	}
	return names
}

// The server's own sources come ordered by name, TMDB carrying the notice
// getAttribution still serves, and Gravatar only while its setting is on.
func TestCreditsListTheSourcesTheServerUses(t *testing.T) {
	e := newEnv(t)
	e.expect(401, "GET", "/credits", "", nil, nil)

	var attribution api.Attribution
	e.expect(200, "GET", "/attribution", "", nil, &attribution)
	var c api.Credits
	e.expect(200, "GET", "/credits", e.plain.token, nil, &c)
	if want := []string{"Cover Art Archive", "FFmpeg", "MusicBrainz", "TMDB", "YouTube"}; !slices.Equal(creditNames(c), want) {
		t.Fatalf("%v, want %v", creditNames(c), want)
	}
	for _, s := range c.Sources {
		if s.Url == "" || s.Notice == "" {
			t.Errorf("%+v", s)
		}
		if s.Name == "TMDB" && (s.Notice != attribution.Text || s.Url != attribution.Url) {
			t.Errorf("TMDB's notice is %+v, getAttribution's %+v", s, attribution)
		}
	}
	if c.Extensions == nil || len(c.Extensions) != 0 {
		t.Fatalf("no extension credits anything: %+v", c.Extensions)
	}

	e.svc.Avatars = gravatar.New(t.TempDir())
	must(t, e.svc.Server.Save("Den"))
	e.expect(200, "PUT", "/settings", e.admin.token, map[string]any{"serverName": "Den", "gravatar": true}, nil)
	e.expect(200, "GET", "/credits", e.plain.token, nil, &c)
	if want := []string{"Cover Art Archive", "FFmpeg", "Gravatar", "MusicBrainz", "TMDB", "YouTube"}; !slices.Equal(creditNames(c), want) {
		t.Fatalf("%v, want %v", creditNames(c), want)
	}
}

// An extension's credits come under it, in its manifest's order, and only
// for extensions that credit something.
func TestCreditsGroupAnExtensionsCredits(t *testing.T) {
	e := newEnv(t)
	e.deliveries(t)
	a := newExtensionServer(t)
	a.set("id", "zed")
	a.set("name", "Zed Bridge")
	a.set("credits", []map[string]string{
		{"name": "Leaflet", "url": "https://leafletjs.com", "license": "BSD-2-Clause", "notice": "Maps by Leaflet."},
		{"name": "Axios", "url": "https://axios-http.com", "license": "MIT"},
	})
	b := newExtensionServer(t)
	b.set("id", "alpha")
	b.set("name", "Alpha Bridge")
	b.set("credits", []map[string]string{{"name": "Chart.js", "url": "https://www.chartjs.org", "license": "MIT"}})
	none := newExtensionServer(t)
	none.set("id", "plain")

	var made, madeB api.Extension
	e.createExtension(201, a, e.previewExtension(a).Digest, &made)
	e.createExtension(201, b, e.previewExtension(b).Digest, &madeB)
	e.createExtension(201, none, e.previewExtension(none).Digest, nil)

	var c api.Credits
	e.expect(200, "GET", "/credits", e.plain.token, nil, &c)
	if len(c.Extensions) != 2 || c.Extensions[0].Id != madeB.Id || c.Extensions[0].Name != "Alpha Bridge" || c.Extensions[1].Id != made.Id ||
		c.Extensions[1].Name != "Zed Bridge" {
		t.Fatalf("by name, without the extension that credits nothing: %+v", c.Extensions)
	}
	got := c.Extensions[1].Credits
	if len(got) != 2 || got[0].Name != "Leaflet" || got[0].Url != "https://leafletjs.com" || got[0].License != "BSD-2-Clause" ||
		got[0].Notice == nil || *got[0].Notice != "Maps by Leaflet." || got[1].Name != "Axios" || got[1].Notice != nil {
		t.Fatalf("%+v", got)
	}

	// An update replaces them; removing the extension removes them.
	a.set("credits", []map[string]string{{"name": "Only", "url": "https://only.test", "license": "ISC"}})
	e.expect(200, "PUT", "/extensions/"+itoa(made.Id), e.admin.token, map[string]any{"digest": e.previewExtension(a).Digest}, nil)
	e.expect(200, "GET", "/credits", e.plain.token, nil, &c)
	if len(c.Extensions[1].Credits) != 1 || c.Extensions[1].Credits[0].Name != "Only" {
		t.Fatalf("%+v", c.Extensions)
	}
	e.expect(204, "DELETE", "/extensions/"+itoa(made.Id), e.admin.token, nil, nil)
	e.expect(200, "GET", "/credits", e.plain.token, nil, &c)
	if len(c.Extensions) != 1 || c.Extensions[0].Id != madeB.Id {
		t.Fatalf("%+v", c.Extensions)
	}
}

// A manifest whose credits break a rule is refused, naming the entry.
func TestExtensionCreditsAreValidated(t *testing.T) {
	e := newEnv(t)
	x := newExtensionServer(t)
	x.set("credits", []map[string]string{
		{"name": "Fine", "url": "https://fine.test", "license": "MIT"},
		{"name": "Bad", "url": "https://bad.test", "license": "not a license"},
	})
	var er api.Error
	must(t, json.Unmarshal(e.expect(400, "POST", "/extensions/preview", e.admin.token, map[string]any{"url": x.URL}, nil), &er))
	if string(er.Code) != "bad_manifest" || er.Message == "" || !strings.Contains(er.Message, "credits[1].license") {
		t.Fatalf("%+v", er)
	}
	x.set("credits", "MIT")
	must(t, json.Unmarshal(e.expect(400, "POST", "/extensions/preview", e.admin.token, map[string]any{"url": x.URL}, nil), &er))
	if string(er.Code) != "bad_manifest" {
		t.Fatalf("%+v", er)
	}
}
