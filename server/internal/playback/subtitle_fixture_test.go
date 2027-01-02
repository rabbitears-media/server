package playback_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/rabbitears-media/server/server/internal/mediafile"
	"github.com/rabbitears-media/server/server/internal/playback"
	"github.com/rabbitears-media/server/server/internal/uid"
)

// TestSubtitleFixtureCases runs fixtures/subtitle-pick.json, which every
// client's tests check too, through Decide.
func TestSubtitleFixtureCases(t *testing.T) {
	b, err := os.ReadFile("../../../fixtures/subtitle-pick.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Cases []struct {
			Name             string
			Mode             string
			SubtitleLanguage string
			AudioLanguage    string
			Audio            string
			Tracks           []struct {
				ID       string
				Language string
				Title    string
				Forced   bool
			}
			Chosen *string
			Pick   *string
		}
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Cases) == 0 {
		t.Fatal("fixtures/subtitle-pick.json has no cases")
	}
	for _, c := range f.Cases {
		t.Run(c.Name, func(t *testing.T) {
			ids := map[string]uid.ID{}
			tracks := []*mediafile.Track{h264(), in(audio(2, "aac", 2, true), c.Audio)}
			for i, s := range c.Tracks {
				tr := in(sub(10+i, "subrip", true, s.Forced), s.Language)
				tr.Title = s.Title
				ids[s.ID], tracks = tr.ID, append(tracks, tr)
			}
			sel := playback.Selection{AudioLanguage: c.AudioLanguage, SubtitleLanguage: c.SubtitleLanguage, SubtitleMode: c.Mode}
			if c.Chosen != nil {
				i := uid.N(999)
				if known, ok := ids[*c.Chosen]; ok {
					i = known
				}
				sel.SubtitleTrackID = &i
			}
			got := playback.Decide(mp4(tracks...), web(), sel)[0].SubtitleTrackID
			switch {
			case c.Pick == nil && got != nil:
				t.Errorf("picked %v, want none", *got)
			case c.Pick != nil && (got == nil || *got != ids[*c.Pick]):
				t.Errorf("picked %v, want %s (%v)", got, *c.Pick, ids[*c.Pick])
			}
		})
	}
}
