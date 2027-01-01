package person_test

import (
	"database/sql"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/rabbitears-media/server/server/internal/db"
	"github.com/rabbitears-media/server/server/internal/db/dbtest"
	"github.com/rabbitears-media/server/server/internal/item"
	"github.com/rabbitears-media/server/server/internal/library"
	"github.com/rabbitears-media/server/server/internal/person"
	"github.com/rabbitears-media/server/server/internal/uid"
)

func id64(n int64) *int64 { return &n }

func TestCRUDAndUpsert(t *testing.T) {
	r := person.New(dbtest.OpenPreferLocal(t))
	p := &person.Person{Name: "Keanu Reeves", TMDBID: id64(6384), ProfilePath: "/keanu.jpg"}
	if err := r.Create(p); err != nil || p.ID.IsZero() {
		t.Fatal(err)
	}
	if err := r.Create(&person.Person{Name: "Someone", TMDBID: id64(6384)}); !errors.Is(err, db.ErrConflict) {
		t.Fatalf("provider ids are unique: %v", err)
	}
	if err := r.Create(&person.Person{Name: "Keanu Reeves"}); err != nil {
		t.Fatalf("names need not be unique: %v", err)
	}
	again := &person.Person{Name: "K. Reeves", TMDBID: id64(6384), ProfilePath: "/new.jpg"}
	if err := r.Upsert(again); err != nil || again.ID != p.ID {
		t.Fatalf("upsert by provider id: %+v %v", again, err)
	}
	got, err := r.Get(p.ID)
	if err != nil || got.Name != "K. Reeves" || got.ProfilePath != "/new.jpg" || *got.TMDBID != 6384 {
		t.Fatalf("%+v %v", got, err)
	}
	got.ProfilePath, got.TMDBID = "", nil
	if err := r.Update(got); err != nil {
		t.Fatal(err)
	}
	if got, _ = r.Get(p.ID); got.ProfilePath != "" || got.TMDBID != nil {
		t.Fatalf("%+v", got)
	}
	if err := r.Delete(p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Get(p.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatal(err)
	}
	if err := r.Update(got); !errors.Is(err, db.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestCreditsSearchAndAudience(t *testing.T) {
	d := dbtest.OpenPreferLocal(t)
	libs, items, r := library.New(d), item.New(d), person.New(d)
	mv := &library.Library{Name: "mv", Kind: library.Movies}
	if err := libs.Create(mv, nil); err != nil {
		t.Fatal(err)
	}
	movie := func(rating string) uid.ID {
		it := &item.Item{LibraryID: mv.ID, Kind: item.Movie, ParsedTitle: rating}
		if err := items.Create(it); err != nil {
			t.Fatal(err)
		}
		if err := items.SetMetadata(&item.Metadata{ItemID: it.ID, Status: item.Matched, ContentRating: rating}); err != nil {
			t.Fatal(err)
		}
		return it.ID
	}
	g, rated := movie("G"), movie("R")
	add := func(name string) uid.ID {
		p := &person.Person{Name: name}
		if err := r.Create(p); err != nil {
			t.Fatal(err)
		}
		return p.ID
	}
	ann, bob, cy := add("Ann Lee"), add("Bob Annan"), add("Cy Young")
	if err := r.SetCredits(g, []person.Credit{
		{PersonID: bob, Kind: person.Cast, Character: "Hero"},
		{PersonID: ann, Kind: person.Crew, Job: "Director", Department: "Directing"},
		{PersonID: ann, Kind: person.Cast, Character: "Sidekick"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.SetCredits(rated, []person.Credit{{PersonID: cy, Kind: person.Cast, Character: "Villain"}}); err != nil {
		t.Fatal(err)
	}
	cs, err := r.Credits(g)
	if err != nil || len(cs) != 3 || cs[0].Name != "Bob Annan" || cs[0].Position != 0 || cs[1].Character != "Sidekick" || cs[1].Position != 1 ||
		cs[2].Kind != person.Crew || cs[2].Job != "Director" || cs[2].Position != 0 {
		t.Fatalf("cast in billing order, then crew: %+v %v", cs, err)
	}
	if err := r.SetCredits(g, []person.Credit{{PersonID: ann, Kind: person.Cast}}); err != nil {
		t.Fatal(err)
	}
	if cs, _ := r.Credits(g); len(cs) != 1 {
		t.Fatalf("replaced: %+v", cs)
	}
	if err := r.SetCredits(g, []person.Credit{{PersonID: uid.N(999), Kind: person.Cast}}); !errors.Is(err, db.ErrReference) {
		t.Fatalf("unknown person: %v", err)
	}
	if cs, _ := r.Credits(g); len(cs) != 1 {
		t.Fatal("a failed replace keeps the old credits")
	}

	if ps, _ := r.List(person.Filter{Q: "ANN"}); len(ps) != 2 || ps[0].Name != "Ann Lee" || ps[1].Name != "Bob Annan" {
		t.Fatalf("search ignores case: %+v", ps)
	}
	if ps, _ := r.List(person.Filter{Limit: 1, Offset: 2}); len(ps) != 1 || ps[0].Name != "Cy Young" {
		t.Fatalf("paging: %+v", ps)
	}
	kid := item.Audience{Kid: true, Movie: []string{"G"}}
	if ps, _ := r.List(person.Filter{Audience: kid}); len(ps) != 1 || ps[0].ID != ann {
		t.Fatalf("a kid sees people credited on visible items: %+v", ps)
	}
	if ok, _ := r.Seen(cy, kid); ok {
		t.Fatal("Cy is only in an R film")
	}
	if ok, _ := r.Seen(cy, item.Audience{}); !ok {
		t.Fatal("adults see everyone")
	}
	if err := r.Delete(ann); err != nil {
		t.Fatal(err)
	}
	if cs, _ := r.Credits(g); len(cs) != 0 {
		t.Fatal("credits cascade with the person")
	}
}

// A refresh that brings the same credits writes nothing, so replicas fetch
// nothing; a changed list still replaces them.
func TestSameCreditsSyncNothing(t *testing.T) {
	d := dbtest.OpenPreferLocal(t)
	mv := &library.Library{Name: "mv", Kind: library.Movies}
	if err := library.New(d).Create(mv, nil); err != nil {
		t.Fatal(err)
	}
	it := &item.Item{LibraryID: mv.ID, Kind: item.Movie, ParsedTitle: "m"}
	if err := item.New(d).Create(it); err != nil {
		t.Fatal(err)
	}
	r := person.New(d)
	ann, bob := &person.Person{Name: "Ann"}, &person.Person{Name: "Bob"}
	for _, p := range []*person.Person{ann, bob} {
		if err := r.Create(p); err != nil {
			t.Fatal(err)
		}
	}
	clock := func() (v int64) {
		t.Helper()
		if err := d.QueryRow(`SELECT version FROM sync_clock`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	cs := []person.Credit{
		{PersonID: bob.ID, Kind: person.Crew, Job: "Director", Department: "Directing"},
		{PersonID: ann.ID, Kind: person.Cast, Character: "Hero"},
		{PersonID: bob.ID, Kind: person.Cast},
	}
	if err := r.SetCredits(it.ID, cs); err != nil {
		t.Fatal(err)
	}
	before := clock()
	if err := r.SetCredits(it.ID, cs); err != nil || clock() != before {
		t.Fatalf("the same credits were written again: %v", err)
	}
	cs[2].Character = "Villain"
	if err := r.SetCredits(it.ID, cs); err != nil || clock() == before {
		t.Fatalf("a changed character was not written: %v", err)
	}
	if got, _ := r.Credits(it.ID); len(got) != 3 || got[1].Character != "Villain" {
		t.Fatalf("%+v", got)
	}
}

// aged writes a person made and last changed hours before now.
func aged(t *testing.T, d *sql.DB, now time.Time, name string, tmdb *int64, made, changed int) uid.ID {
	t.Helper()
	p := &person.Person{Name: name, TMDBID: tmdb}
	if err := person.New(d).Create(p); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`UPDATE person SET created_at = ?, modified_at = ? WHERE id = ?`, db.Ms(now.Add(-time.Duration(made)*time.Hour)),
		db.Ms(now.Add(-time.Duration(changed)*time.Hour)), p.ID); err != nil {
		t.Fatal(err)
	}
	return p.ID
}

// A purge deletes everyone credited on nothing and neither made nor changed
// in the last day, from TMDB or not, and no one else.
func TestPurgeUncredited(t *testing.T) {
	d := dbtest.OpenPreferLocal(t)
	mv := &library.Library{Name: "mv", Kind: library.Movies}
	if err := library.New(d).Create(mv, nil); err != nil {
		t.Fatal(err)
	}
	it := &item.Item{LibraryID: mv.ID, Kind: item.Movie, ParsedTitle: "m"}
	if err := item.New(d).Create(it); err != nil {
		t.Fatal(err)
	}
	r, now := person.New(d), db.Now()
	credited := aged(t, d, now, "Credited", id64(1), 48, 48)
	aged(t, d, now, "Old from TMDB", id64(2), 48, 25)
	aged(t, d, now, "Old by hand", nil, 25, 25)
	aged(t, d, now, "New", nil, 23, 23)
	aged(t, d, now, "Changed", id64(3), 48, 23)
	// A clock set back leaves a change before the creation.
	aged(t, d, now, "Made ahead", nil, 23, 48)
	returning := aged(t, d, now, "Returning", id64(4), 48, 48)
	if err := r.SetCredits(it.ID, []person.Credit{{PersonID: credited, Kind: person.Cast}}); err != nil {
		t.Fatal(err)
	}
	// A scan upserts its people before it writes their credits; a purge
	// between the two leaves them.
	again := &person.Person{Name: "Returning", TMDBID: id64(4)}
	if err := r.Upsert(again); err != nil || again.ID != returning {
		t.Fatalf("%+v %v", again, err)
	}
	if sum, err := r.PurgeUncredited(now); err != nil || sum != "2 people purged" {
		t.Fatalf("%q %v", sum, err)
	}
	if err := r.SetCredits(it.ID, []person.Credit{{PersonID: credited, Kind: person.Cast}, {PersonID: returning, Kind: person.Cast}}); err != nil {
		t.Fatalf("credits after a purge: %v", err)
	}
	ps, err := r.List(person.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	var left []string
	for _, p := range ps {
		left = append(left, p.Name)
	}
	if want := []string{"Changed", "Credited", "Made ahead", "New", "Returning"}; !slices.Equal(left, want) {
		t.Errorf("left %v, want %v", left, want)
	}
	// Once the last title crediting someone goes, so do they.
	if err := r.SetCredits(it.ID, nil); err != nil {
		t.Fatal(err)
	}
	if sum, err := r.PurgeUncredited(now); err != nil || sum != "1 person purged" {
		t.Errorf("%q %v", sum, err)
	}
	if sum, err := r.PurgeUncredited(now); err != nil || sum != "0 people purged" {
		t.Errorf("%q %v", sum, err)
	}
}
