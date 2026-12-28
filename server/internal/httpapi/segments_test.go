package httpapi_test

import (
	"testing"
	"time"

	"github.com/rabbitears-media/server/server/api"
	"github.com/rabbitears-media/server/server/internal/scan"
	"github.com/rabbitears-media/server/server/internal/segment"
	"github.com/rabbitears-media/server/server/internal/task"
)

func TestSkipModePreferences(t *testing.T) {
	e := newEnv(t)
	tok := e.plain.token
	me := "/profiles/" + itoa(e.plain.account.ID)
	type modes struct{ IntroSkip, CreditsSkip string }
	var got modes
	e.expect(200, "GET", me, tok, nil, &got)
	if got != (modes{"button", "button"}) {
		t.Fatalf("a new profile shows the button for both: %+v", got)
	}
	e.expect(200, "PUT", me+"/preferences", tok, map[string]any{"introSkip": "auto"}, &got)
	if got != (modes{"auto", "button"}) {
		t.Fatalf("intro alone: %+v", got)
	}
	e.expect(200, "PUT", me+"/preferences", tok, map[string]any{"creditsSkip": "off", "autoplay": false}, &got)
	e.expect(200, "GET", me, tok, nil, &got)
	if got != (modes{"auto", "off"}) {
		t.Fatalf("credits keeps intro: %+v", got)
	}
	for _, field := range []string{"introSkip", "creditsSkip"} {
		for _, bad := range []any{"", "Auto", "skip", 1, true} {
			e.expect(400, "PUT", me+"/preferences", tok, map[string]any{field: bad}, nil)
		}
	}

	k := e.kid(e.plain, "Kid")
	kp := "/profiles/" + itoa(k.Id) + "/preferences"
	e.expect(200, "PUT", kp, tok, map[string]any{"creditsSkip": "auto"}, &got)
	if got != (modes{"button", "auto"}) {
		t.Fatalf("an adult sets a kid's: %+v", got)
	}
	kid := e.kidDevice(e.plain, k.Id)
	e.expect(200, "PUT", kp, kid, map[string]any{"introSkip": "off"}, &got)
	if got != (modes{"off", "auto"}) {
		t.Fatalf("a kid sets their own: %+v", got)
	}
	e.expect(403, "PUT", me+"/preferences", kid, map[string]any{"introSkip": "button"}, nil)
	e.expect(200, "GET", me, tok, nil, &got)
	if got != (modes{"auto", "off"}) {
		t.Fatalf("the kid's change left the adult's: %+v", got)
	}
}

// A file shows its segments, by start, only while the setting is on, and
// turning it on makes the Skip segments task due.
func TestSegmentsFollowTheSetting(t *testing.T) {
	e := newEnv(t)
	m := e.movie(e.library("movies"), "Film")
	e.file(m, 600_000)
	files := func() []api.MediaFile {
		var page api.MediaFilePage
		e.expect(200, "GET", "/media-files?itemId="+itoa(m), e.plain.token, nil, &page)
		return page.Items
	}
	f := files()[0]
	must(t, e.svc.Segments.Put(f.Id, f.FileModifiedAt, 0, []*segment.Segment{
		{Kind: segment.Credits, StartMs: 570_000, EndMs: 600_000, Source: segment.Audio},
		{Kind: segment.Intro, StartMs: 1_000, EndMs: 31_000, Source: segment.Chapter},
	}))
	tk := &task.Task{Name: "Skip segments", Kind: scan.SegmentsKind, Enabled: true}
	must(t, e.svc.Tasks.Repo().Create(tk, nil))

	var set api.Settings
	e.expect(200, "GET", "/settings", e.admin.token, nil, &set)
	if set.SkipSegments == nil || *set.SkipSegments {
		t.Fatal("skip segments starts off, and says so")
	}
	if got := files()[0]; got.Segments != nil {
		t.Fatalf("off, a file shows none: %+v", *got.Segments)
	}

	before := time.Now().Add(-time.Second)
	e.expect(200, "PUT", "/settings", e.admin.token, map[string]any{"serverName": "Den", "skipSegments": true}, &set)
	if set.SkipSegments == nil || !*set.SkipSegments {
		t.Fatal("on")
	}
	if due, err := e.svc.Tasks.Repo().Get(tk.ID); err != nil || due.NextRunAt == nil || due.NextRunAt.Before(before) {
		t.Fatalf("turning it on makes the task due: %+v %v", due, err)
	}
	segs := files()[0].Segments
	if segs == nil || len(*segs) != 2 {
		t.Fatalf("on, a file shows its segments: %+v", segs)
	}
	intro, credits := (*segs)[0], (*segs)[1]
	if intro.Kind != api.MediaSegmentKindIntro || intro.StartMs != 1_000 || intro.EndMs != 31_000 || intro.Source != api.MediaSegmentSourceChapter ||
		credits.Kind != api.MediaSegmentKindCredits || credits.StartMs != 570_000 || credits.EndMs != 600_000 || credits.Source != api.MediaSegmentSourceAudio {
		t.Fatalf("by start, as found: %+v", *segs)
	}
	var one api.MediaFile
	e.expect(200, "GET", "/media-files/"+itoa(f.Id), e.plain.token, nil, &one)
	if one.Segments == nil || len(*one.Segments) != 2 {
		t.Fatalf("one file shows them too: %+v", one.Segments)
	}

	e.expect(200, "PUT", "/settings", e.admin.token, map[string]any{"serverName": "Den", "skipSegments": false}, &set)
	if set.SkipSegments == nil || *set.SkipSegments || files()[0].Segments != nil {
		t.Fatal("off again, none show")
	}
	e.expect(200, "PUT", "/settings", e.admin.token, map[string]any{"serverName": "Den", "skipSegments": true}, nil)
	if segs := files()[0].Segments; segs == nil || len(*segs) != 2 {
		t.Fatalf("those found were kept: %+v", segs)
	}
	e.expect(403, "PUT", "/settings", e.plain.token, map[string]any{"serverName": "Den", "skipSegments": false}, nil)
}

// Me tells every profile, admin or not, whether the setting is on, so clients
// offer the intro and credits preferences only while it is.
func TestMeReportsSkipSegments(t *testing.T) {
	e := newEnv(t)
	k := e.kid(e.plain, "Kid")
	kid := e.kidDevice(e.plain, k.Id)
	reported := func(tok string) *bool {
		var me struct {
			SkipSegments *bool `json:"skipSegments"`
		}
		e.expect(200, "GET", "/me", tok, nil, &me)
		return me.SkipSegments
	}
	for _, tok := range []string{e.plain.token, kid} {
		if got := reported(tok); got == nil || *got {
			t.Fatalf("off from the start: %v", got)
		}
	}
	e.expect(200, "PUT", "/settings", e.admin.token, map[string]any{"serverName": "Den", "skipSegments": true}, nil)
	for _, tok := range []string{e.plain.token, kid} {
		if got := reported(tok); got == nil || !*got {
			t.Fatalf("on once the admin turns it on: %v", got)
		}
	}
}
