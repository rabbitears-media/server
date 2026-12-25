package service_test

import (
	"testing"

	"github.com/rabbitears-media/server/server/internal/account"
	"github.com/rabbitears-media/server/server/internal/db/dbtest"
	"github.com/rabbitears-media/server/server/internal/service"
)

// A household nobody named, as first-run setup makes for the owner, is named
// for its owner by the possessive rule: a name ending in s takes an
// apostrophe alone.
func TestSetupNamesTheOwnersHousehold(t *testing.T) {
	for owner, want := range map[string]string{
		"Ada":   "Ada’s house",
		"Chris": "Chris’ house",
	} {
		s := service.New(dbtest.Open(t))
		sg, err := s.Auth.Setup("Den", owner, "o@example.test", "right-password", "Laptop", "web")
		if err != nil {
			t.Fatal(err)
		}
		h, err := s.Households.Repo().Get(*sg.Adult.HouseholdID)
		if err != nil {
			t.Fatal(err)
		}
		if h.Name != want {
			t.Errorf("owner %q: household %q, want %q", owner, h.Name, want)
		}
	}
}

// A household created with a name keeps exactly that name, whatever the
// owner's name would have made.
func TestCreateForKeepsTheGivenName(t *testing.T) {
	s := service.New(dbtest.Open(t))
	a := &account.Account{Kind: account.Adult, Email: "c@example.test", Name: "Chris", PasswordHash: "x"}
	must(t, s.Accounts.Repo().Create(a, nil))
	h, err := s.Households.CreateFor("The Tonkinsons", a, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if h.Name != "The Tonkinsons" {
		t.Fatalf("household %q", h.Name)
	}
}
