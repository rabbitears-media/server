package watchstate_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/rabbitears-media/server/server/internal/watchstate"
)

// vectors is fixtures/watch-step.json, which every client's tests read too.
type vectors struct {
	Titles []struct {
		Name       string
		Watched    bool
		PositionMs int64
		DurationMs *int64
		Step       int
	}
	Containers []struct {
		Name    string
		Total   int
		Watched int
		Started bool
		Step    int
	}
}

func readVectors(t *testing.T) vectors {
	b, err := os.ReadFile("../../../fixtures/watch-step.json")
	if err != nil {
		t.Fatal(err)
	}
	var v vectors
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Titles) == 0 || len(v.Containers) == 0 {
		t.Fatal("fixtures/watch-step.json has no titles or containers")
	}
	return v
}

func TestTitleStep(t *testing.T) {
	for _, c := range readVectors(t).Titles {
		if got := watchstate.TitleStep(c.Watched, c.PositionMs, c.DurationMs); got != c.Step {
			t.Errorf("%s: TitleStep(%v, %d, %v) = %d, want %d", c.Name, c.Watched, c.PositionMs, c.DurationMs, got, c.Step)
		}
	}
}

func TestContainerStep(t *testing.T) {
	for _, c := range readVectors(t).Containers {
		if got := watchstate.ContainerStep(c.Total, c.Watched, c.Started); got != c.Step {
			t.Errorf("%s: ContainerStep(%d, %d, %v) = %d, want %d", c.Name, c.Total, c.Watched, c.Started, got, c.Step)
		}
	}
}
