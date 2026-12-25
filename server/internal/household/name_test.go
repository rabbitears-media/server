package household_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/rabbitears-media/server/server/internal/household"
)

// fixtures/possessive.json holds the cases every client's tests read too.
func possessiveCases(t *testing.T) []struct{ Case, Name, Possessive string } {
	t.Helper()
	b, err := os.ReadFile("../../../fixtures/possessive.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Cases []struct{ Case, Name, Possessive string }
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Cases) == 0 {
		t.Fatal("fixtures/possessive.json has no cases")
	}
	return f.Cases
}

func TestPossessive(t *testing.T) {
	for _, c := range possessiveCases(t) {
		if got := household.Possessive(c.Name); got != c.Possessive {
			t.Errorf("%s: Possessive(%q) = %q, want %q", c.Case, c.Name, got, c.Possessive)
		}
	}
}

func TestDefaultName(t *testing.T) {
	for name, want := range map[string]string{
		"Ada":   "Ada’s house",
		"Chris": "Chris’ house",
	} {
		if got := household.DefaultName(name); got != want {
			t.Errorf("DefaultName(%q) = %q, want %q", name, got, want)
		}
	}
}
