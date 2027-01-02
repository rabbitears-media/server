package httpapi_test

import (
	"testing"

	"github.com/rabbitears-media/server/server/api"
	"github.com/rabbitears-media/server/server/internal/mediafile"
	"github.com/rabbitears-media/server/server/internal/uid"
)

// Every profile, kids too, keeps a default audio and subtitle language,
// blank until set and blank again when set to "".
func TestProfileLanguages(t *testing.T) {
	e := newEnv(t)
	tok := e.plain.token
	me := "/profiles/" + itoa(e.plain.account.ID)
	type langs struct{ AudioLanguage, SubtitleLanguage *string }
	str := func(p *string) string {
		if p == nil {
			return "<absent>"
		}
		return *p
	}
	check := func(what string, got langs, audio, subtitle string) {
		t.Helper()
		if str(got.AudioLanguage) != audio || str(got.SubtitleLanguage) != subtitle {
			t.Fatalf("%s: %s, %s; want %s, %s", what, str(got.AudioLanguage), str(got.SubtitleLanguage), audio, subtitle)
		}
	}
	var got langs
	e.expect(200, "GET", me, tok, nil, &got)
	check("a new profile", got, "<absent>", "<absent>")
	e.expect(200, "PUT", me+"/preferences", tok, map[string]any{"audioLanguage": "fra"}, &got)
	check("audio alone", got, "fra", "<absent>")
	e.expect(200, "PUT", me+"/preferences", tok, map[string]any{"subtitleLanguage": "eng", "autoplay": false}, &got)
	check("subtitle keeps audio", got, "fra", "eng")
	e.expect(200, "GET", me, tok, nil, &got)
	check("stored", got, "fra", "eng")
	e.expect(200, "PUT", me+"/preferences", tok, map[string]any{"audioLanguage": ""}, &got)
	check("blank clears", got, "<absent>", "eng")
	for _, field := range []string{"audioLanguage", "subtitleLanguage"} {
		for _, bad := range []any{"e", "english language", "fr_FR", 3, "abcdefghijklmnopqrstuvwxyzabcdefghij"} {
			e.expect(400, "PUT", me+"/preferences", tok, map[string]any{field: bad}, nil)
		}
	}
	e.expect(200, "PUT", me+"/preferences", tok, map[string]any{"subtitleLanguage": "pt-BR"}, &got)
	check("a tag with a region", got, "<absent>", "pt-BR")

	k := e.kid(e.plain, "Kid")
	kp := "/profiles/" + itoa(k.Id) + "/preferences"
	e.expect(200, "PUT", kp, tok, map[string]any{"audioLanguage": "jpn"}, &got)
	check("an adult sets a kid's", got, "jpn", "<absent>")
	kid := e.kidDevice(e.plain, k.Id)
	e.expect(200, "PUT", kp, kid, map[string]any{"subtitleLanguage": "eng"}, &got)
	check("a kid sets their own", got, "jpn", "eng")
	e.expect(403, "PUT", me+"/preferences", kid, map[string]any{"audioLanguage": "deu"}, nil)
}

// langTracks gives an item's file English audio by default, French audio,
// undetermined audio, and French, forced English and English text
// subtitles.
func (e *env) langTracks(itemID uid.ID) {
	e.t.Helper()
	fs, err := e.svc.MediaFiles.Repo().FilesForItem(itemID)
	must(e.t, err)
	fs[0].Container = "mp4"
	must(e.t, e.svc.MediaFiles.Repo().UpdateFile(fs[0]))
	must(e.t, e.svc.MediaFiles.Repo().ReplaceTracks(fs[0].ID, []*mediafile.Track{
		{StreamIndex: 0, Kind: mediafile.Video, Codec: "h264", Profile: "High", Level: ptr(41), Width: ptr(1920), Height: ptr(1080),
			FrameRate: ptr(24.0), BitDepth: ptr(8), PixelFormat: "yuv420p"},
		{StreamIndex: 1, Kind: mediafile.Audio, Codec: "aac", Channels: ptr(2), IsDefault: true, Language: "eng"},
		{StreamIndex: 2, Kind: mediafile.Audio, Codec: "aac", Channels: ptr(2), Language: "fra"},
		{StreamIndex: 3, Kind: mediafile.Subtitle, Codec: "subrip", SubtitleIsText: ptr(true), Language: "fra"},
		{StreamIndex: 4, Kind: mediafile.Subtitle, Codec: "subrip", SubtitleIsText: ptr(true), Language: "eng", IsForced: true},
		{StreamIndex: 5, Kind: mediafile.Subtitle, Codec: "subrip", SubtitleIsText: ptr(true), Language: "eng"},
		{StreamIndex: 6, Kind: mediafile.Audio, Codec: "aac", Channels: ptr(2), Language: "und"},
	}))
}

// startPlayback picks the tracks the request leaves out by the playing
// profile's languages.
func TestPlaybackFollowsTheProfileLanguages(t *testing.T) {
	e := newEnv(t)
	m, _ := e.playable()
	e.langTracks(m)
	k := e.kid(e.plain, "Kid")
	prefs := "/profiles/" + itoa(k.Id) + "/preferences"
	play := func(what, audio, subtitle string, forced bool) {
		t.Helper()
		var st api.PlaybackStream
		e.expect(201, "POST", "/playback/sessions", e.plain.token, map[string]any{"profileId": k.Id, "itemId": m, "snapshot": snapshot()}, &st)
		plan, err := e.svc.Sessions.Repo().Plan(st.SessionId)
		must(t, err)
		a, err := e.svc.MediaFiles.Repo().Track(*plan[0].AudioTrackID)
		must(t, err)
		if a.Language != audio {
			t.Errorf("%s: audio %s, want %s", what, a.Language, audio)
		}
		if subtitle == "" && len(st.Sidecars) != 0 ||
			subtitle != "" && (len(st.Sidecars) != 1 || *st.Sidecars[0].Language != subtitle || st.Sidecars[0].Forced != forced) {
			t.Errorf("%s: sidecars %+v, want %s forced %v", what, st.Sidecars, subtitle, forced)
		}
	}
	play("blank", "eng", "eng", true)
	e.expect(200, "PUT", prefs, e.plain.token, map[string]any{"audioLanguage": "fra", "subtitleLanguage": "eng"}, nil)
	play("French audio, English subtitles", "fra", "eng", false)
	e.expect(200, "PUT", prefs, e.plain.token, map[string]any{"audioLanguage": "", "subtitleLanguage": "fra"}, nil)
	play("English audio, French subtitles", "eng", "fra", false)
	e.expect(200, "PUT", prefs, e.plain.token, map[string]any{"audioLanguage": "fra", "subtitleLanguage": "fra"}, nil)
	play("French audio, French subtitles, none forced", "fra", "", false)
	e.expect(200, "PUT", prefs, e.plain.token, map[string]any{"audioLanguage": "deu", "subtitleLanguage": ""}, nil)
	play("no German audio, so English audio, which German subtitles are none of", "eng", "", false)
}

// Every profile, kids too, keeps a subtitle mode: foreign until set, and
// only always, foreign or never.
func TestProfileSubtitleMode(t *testing.T) {
	e := newEnv(t)
	tok := e.plain.token
	me := "/profiles/" + itoa(e.plain.account.ID)
	var got struct{ SubtitleMode *string }
	mode := func(what, want string) {
		t.Helper()
		if got.SubtitleMode == nil || *got.SubtitleMode != want {
			t.Fatalf("%s: %v, want %s", what, got.SubtitleMode, want)
		}
	}
	e.expect(200, "GET", me, tok, nil, &got)
	mode("a new profile", "foreign")
	e.expect(200, "PUT", me+"/preferences", tok, map[string]any{"subtitleMode": "never"}, &got)
	mode("set", "never")
	e.expect(200, "PUT", me+"/preferences", tok, map[string]any{"autoplay": false}, &got)
	mode("absent keeps it", "never")
	e.expect(200, "GET", me, tok, nil, &got)
	mode("stored", "never")
	for _, bad := range []any{"", "Always", "off", "forced", 1, true} {
		e.expect(400, "PUT", me+"/preferences", tok, map[string]any{"subtitleMode": bad}, nil)
	}
	e.expect(200, "GET", me, tok, nil, &got)
	mode("a refused value changed nothing", "never")

	k := e.kid(e.plain, "Kid")
	kp := "/profiles/" + itoa(k.Id) + "/preferences"
	e.expect(200, "GET", "/profiles/"+itoa(k.Id), tok, nil, &got)
	mode("a new kid", "foreign")
	e.expect(200, "PUT", kp, tok, map[string]any{"subtitleMode": "always"}, &got)
	mode("an adult sets a kid's", "always")
	kid := e.kidDevice(e.plain, k.Id)
	e.expect(200, "PUT", kp, kid, map[string]any{"subtitleMode": "never"}, &got)
	mode("a kid sets their own", "never")
	e.expect(403, "PUT", me+"/preferences", kid, map[string]any{"subtitleMode": "always"}, nil)
}

// startPlayback picks the subtitle by the playing profile's subtitle mode.
func TestPlaybackFollowsTheSubtitleMode(t *testing.T) {
	e := newEnv(t)
	m, _ := e.playable()
	e.langTracks(m)
	k := e.kid(e.plain, "Kid")
	prefs := "/profiles/" + itoa(k.Id) + "/preferences"
	for _, c := range []struct {
		mode, audio, subtitle string
		forced                bool
		want                  string // "" is none
	}{
		{"always", "", "eng", false, "eng"},
		{"always", "fra", "eng", false, "eng"},
		{"always", "fra", "fra", false, "fra"},
		{"foreign", "", "eng", true, "eng"},
		{"foreign", "fra", "eng", false, "eng"},
		{"never", "", "eng", false, ""},
		{"never", "fra", "eng", false, ""},
	} {
		e.expect(200, "PUT", prefs, e.plain.token, map[string]any{"subtitleMode": c.mode, "audioLanguage": c.audio, "subtitleLanguage": c.subtitle}, nil)
		var st api.PlaybackStream
		e.expect(201, "POST", "/playback/sessions", e.plain.token, map[string]any{"profileId": k.Id, "itemId": m, "snapshot": snapshot()}, &st)
		if c.want == "" && len(st.Sidecars) != 0 ||
			c.want != "" && (len(st.Sidecars) != 1 || *st.Sidecars[0].Language != c.want || st.Sidecars[0].Forced != c.forced) {
			t.Errorf("%+v: sidecars %+v", c, st.Sidecars)
		}
	}
}

// A session of a profile that never shows subtitles keeps them off when the
// viewer changes tracks without naming a subtitle.
func TestSelectingTracksKeepsNeverOff(t *testing.T) {
	e := newEnv(t)
	m, _ := e.playable()
	e.langTracks(m)
	k := e.kid(e.plain, "Kid")
	e.expect(200, "PUT", "/profiles/"+itoa(k.Id)+"/preferences", e.plain.token, map[string]any{"subtitleMode": "never"}, nil)
	var st api.PlaybackStream
	e.expect(201, "POST", "/playback/sessions", e.plain.token, map[string]any{"profileId": k.Id, "itemId": m, "snapshot": snapshot()}, &st)
	var up api.PlaybackUpdate
	e.expect(200, "PUT", "/playback/sessions/"+itoa(st.SessionId)+"/tracks", e.plain.token, map[string]any{}, &up)
	if len(up.Stream.Sidecars) != 0 {
		t.Fatalf("sidecars %+v", up.Stream.Sidecars)
	}
	e.expect(200, "PUT", "/profiles/"+itoa(k.Id)+"/preferences", e.plain.token, map[string]any{"subtitleMode": "foreign"}, nil)
	e.expect(201, "POST", "/playback/sessions", e.plain.token, map[string]any{"profileId": k.Id, "itemId": m, "snapshot": snapshot()}, &st)
	e.expect(200, "PUT", "/playback/sessions/"+itoa(st.SessionId)+"/tracks", e.plain.token, map[string]any{}, &up)
	if len(up.Stream.Sidecars) != 1 || !up.Stream.Sidecars[0].Forced {
		t.Fatalf("with the default mode the forced track stays: %+v", up.Stream.Sidecars)
	}
}

// listTrackLanguages names every language of the library's audio and
// subtitle tracks once, sorted, leaving out untagged and undetermined ones.
func TestListTrackLanguages(t *testing.T) {
	e := newEnv(t)
	var got api.TrackLanguages
	e.expect(200, "GET", "/track-languages", e.plain.token, nil, &got)
	if len(got.Audio) != 0 || len(got.Subtitle) != 0 {
		t.Fatalf("empty library: %+v", got)
	}
	m, _ := e.playable()
	e.langTracks(m)
	e.expect(200, "GET", "/track-languages", e.plain.token, nil, &got)
	if len(got.Audio) != 2 || got.Audio[0] != "eng" || got.Audio[1] != "fra" || len(got.Subtitle) != 2 || got.Subtitle[0] != "eng" || got.Subtitle[1] != "fra" {
		t.Fatalf("%+v", got)
	}
	e.expect(401, "GET", "/track-languages", "", nil, nil)
}

// sidecar names the subtitle a stream starts, as "eng", "eng forced" or "".
func sidecar(st api.PlaybackStream) string {
	if len(st.Sidecars) == 0 {
		return ""
	}
	return *st.Sidecars[0].Language + map[bool]string{true: " forced", false: ""}[st.Sidecars[0].Forced]
}

// startPlayback's subtitleMode stands in for the profile's for that session,
// and an explicit subtitleTrackId wins over it.
func TestPlaybackRequestSubtitleMode(t *testing.T) {
	e := newEnv(t)
	m, _ := e.playable()
	e.langTracks(m)
	k := e.kid(e.plain, "Kid")
	prefs := "/profiles/" + itoa(k.Id) + "/preferences"
	start := func(body map[string]any, status int) api.PlaybackStream {
		t.Helper()
		body["profileId"], body["itemId"], body["snapshot"] = k.Id, m, snapshot()
		var st api.PlaybackStream
		e.expect(status, "POST", "/playback/sessions", e.plain.token, body, &st)
		return st
	}
	for _, c := range []struct {
		what    string
		profile map[string]any
		mode    any // nil leaves it out
		want    string
	}{
		{"always, as it is", map[string]any{"subtitleMode": "always", "subtitleLanguage": "eng", "audioLanguage": ""}, nil, "eng"},
		{"always, for foreign speech on English audio: the forced track", map[string]any{"subtitleMode": "always", "subtitleLanguage": "eng", "audioLanguage": ""}, "foreign", "eng forced"},
		{"always, for foreign speech on French audio: the full track", map[string]any{"subtitleMode": "always", "subtitleLanguage": "eng", "audioLanguage": "fra"}, "foreign", "eng"},
		{"always, for foreign speech on audio in the subtitle language without a forced track: none", map[string]any{"subtitleMode": "always", "subtitleLanguage": "fra", "audioLanguage": "fra"}, "foreign", ""},
		{"always, never", map[string]any{"subtitleMode": "always", "subtitleLanguage": "eng", "audioLanguage": ""}, "never", ""},
		{"never, as it is", map[string]any{"subtitleMode": "never", "subtitleLanguage": "eng", "audioLanguage": ""}, nil, ""},
		{"never, for foreign speech on English audio: the forced track", map[string]any{"subtitleMode": "never", "subtitleLanguage": "eng", "audioLanguage": ""}, "foreign", "eng forced"},
		{"never, for foreign speech on French audio: the full track", map[string]any{"subtitleMode": "never", "subtitleLanguage": "eng", "audioLanguage": "fra"}, "foreign", "eng"},
		{"never, always", map[string]any{"subtitleMode": "never", "subtitleLanguage": "eng", "audioLanguage": ""}, "always", "eng"},
		{"foreign, always on French audio", map[string]any{"subtitleMode": "foreign", "subtitleLanguage": "eng", "audioLanguage": "fra"}, "always", "eng"},
	} {
		e.expect(200, "PUT", prefs, e.plain.token, c.profile, nil)
		body := map[string]any{}
		if c.mode != nil {
			body["subtitleMode"] = c.mode
		}
		if got := sidecar(start(body, 201)); got != c.want {
			t.Errorf("%s: %q, want %q", c.what, got, c.want)
		}
	}

	e.expect(200, "PUT", prefs, e.plain.token, map[string]any{"subtitleMode": "always", "subtitleLanguage": "eng", "audioLanguage": ""}, nil)
	fs, err := e.svc.MediaFiles.Repo().FilesForItem(m)
	must(t, err)
	subs, err := e.svc.MediaFiles.Repo().Tracks(fs[0].ID, mediafile.Subtitle)
	must(t, err)
	var french uid.ID
	for _, s := range subs {
		if s.Language == "fra" {
			french = s.ID
		}
	}
	if got := sidecar(start(map[string]any{"subtitleMode": "never", "subtitleTrackId": french}, 201)); got != "fra" {
		t.Errorf("an explicit track wins over never: %q", got)
	}
	start(map[string]any{"subtitleMode": "Foreign"}, 400)
	start(map[string]any{"subtitleMode": ""}, 400)

	// The session remembers it when the stream is decided again.
	st := start(map[string]any{"subtitleMode": "foreign"}, 201)
	var up api.PlaybackUpdate
	e.expect(200, "PUT", "/playback/sessions/"+itoa(st.SessionId)+"/display", e.plain.token,
		map[string]any{"width": 1920, "height": 1080, "refreshRate": 60, "hdrFormats": []string{}}, &up)
	if got := sidecar(up.Stream); got != "eng forced" {
		t.Errorf("after a change of display: %q", got)
	}
}

// selectPlaybackTracks takes a subtitleMode the same way, with the profile's
// languages; without one it leaves only a forced track, and none under never.
func TestSelectingTracksTakesASubtitleMode(t *testing.T) {
	e := newEnv(t)
	m, _ := e.playable()
	e.langTracks(m)
	k := e.kid(e.plain, "Kid")
	e.expect(200, "PUT", "/profiles/"+itoa(k.Id)+"/preferences", e.plain.token,
		map[string]any{"subtitleMode": "always", "subtitleLanguage": "eng", "audioLanguage": ""}, nil)
	var st api.PlaybackStream
	e.expect(201, "POST", "/playback/sessions", e.plain.token, map[string]any{"profileId": k.Id, "itemId": m, "snapshot": snapshot()}, &st)
	if got := sidecar(st); got != "eng" {
		t.Fatalf("starts with %q", got)
	}
	tracks := "/playback/sessions/" + itoa(st.SessionId) + "/tracks"
	pick := func(body map[string]any) api.PlaybackStream {
		t.Helper()
		var up api.PlaybackUpdate
		e.expect(200, "PUT", tracks, e.plain.token, body, &up)
		return up.Stream
	}
	for _, c := range []struct {
		body map[string]any
		want string
	}{
		{map[string]any{"subtitleMode": "foreign"}, "eng forced"},
		{map[string]any{"subtitleMode": "never"}, ""},
		{map[string]any{"subtitleMode": "always"}, "eng"},
		{map[string]any{}, "eng forced"},
	} {
		if got := sidecar(pick(c.body)); got != c.want {
			t.Errorf("%v: %q, want %q", c.body, got, c.want)
		}
	}
	e.expect(400, "PUT", tracks, e.plain.token, map[string]any{"subtitleMode": "sometimes"}, nil)

	pick(map[string]any{"subtitleMode": "never"})
	var up api.PlaybackUpdate
	e.expect(200, "PUT", "/playback/sessions/"+itoa(st.SessionId)+"/display", e.plain.token,
		map[string]any{"width": 1920, "height": 1080, "refreshRate": 60, "hdrFormats": []string{}}, &up)
	if got := sidecar(up.Stream); got != "" {
		t.Errorf("remembered after a change of display: %q", got)
	}
	// The audio track and the subtitle mode go together; the mode alone keeps the profile's audio language.
	if got := sidecar(pick(map[string]any{"subtitleMode": "foreign"})); got != "eng forced" {
		t.Errorf("for foreign speech again: %q", got)
	}
}
