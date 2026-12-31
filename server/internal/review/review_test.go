package review_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/rabbitears-media/server/server/internal/db"
	"github.com/rabbitears-media/server/server/internal/db/dbtest"
	"github.com/rabbitears-media/server/server/internal/db/seed"
	"github.com/rabbitears-media/server/server/internal/item"
	"github.com/rabbitears-media/server/server/internal/library"
	"github.com/rabbitears-media/server/server/internal/review"
	"github.com/rabbitears-media/server/server/internal/uid"
)

var must = seed.Must

// A review raised again keeps its id, its age and its dismissal and takes
// the new evidence; reviews go with their item, and a file's review is its
// own subject.
func TestRaiseSettleAndSweep(t *testing.T) {
	d := dbtest.OpenPreferLocal(t)
	l := &library.Library{Name: "L", Kind: library.TV, ScanHour: 3}
	must(t, library.New(d).Create(l, nil))
	items := item.New(d)
	show := &item.Item{LibraryID: l.ID, Kind: item.Show, Path: "/tv/The Office", ParsedTitle: "The Office"}
	must(t, items.Create(show))
	r := review.New(d)
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	year := 2001
	rv := &review.Review{LibraryID: l.ID, ItemID: &show.ID, Reason: review.TiedCandidates, RaisedAt: t0, Evidence: []review.Evidence{
		{Role: review.Candidate, Provider: "tmdb", ExternalID: "2316", Title: "The Office", Countries: []string{"US", "GB", "CA"}},
		{Role: review.Candidate, Provider: "tmdb", ExternalID: "2996", Title: "The Office", Year: &year, Countries: []string{"GB"}}}}
	must(t, r.Raise(rv))
	first, err := r.Get(rv.ID)
	must(t, err)
	if ev := first.Evidence; len(ev) != 2 || !slices.Equal(ev[0].Countries, []string{"US", "GB", "CA"}) || !slices.Equal(ev[1].Countries, []string{"GB"}) {
		t.Fatalf("countries %+v", ev)
	}
	loose := &review.Review{LibraryID: l.ID, Path: "/tv/loose.mkv", Reason: review.Unrecognized, RaisedAt: t0.Add(time.Minute)}
	must(t, r.Raise(loose))
	must(t, r.SetDismissed(rv.ID, &t0, nil))

	again := &review.Review{LibraryID: l.ID, ItemID: &show.ID, Reason: review.TiedCandidates, RaisedAt: t0.Add(time.Hour),
		Evidence: []review.Evidence{{Role: review.Stated, Provider: "tvdb", ExternalID: "78107", Path: "/tv/The Office"}}}
	must(t, r.Raise(again))
	got, err := r.Get(rv.ID)
	must(t, err)
	if again.ID != rv.ID || !got.RaisedAt.Equal(t0) || got.DismissedAt == nil || len(got.Evidence) != 1 || got.Evidence[0].ExternalID != "78107" ||
		got.ItemKind != item.Show || got.Title != "The Office" {
		t.Fatalf("raised again: %+v", got)
	}

	yes, no := true, false
	all, err := r.List(review.Filter{LibraryID: &l.ID})
	must(t, err)
	open, err := r.List(review.Filter{Dismissed: &no})
	must(t, err)
	dismissed, err := r.List(review.Filter{Dismissed: &yes, Reason: review.TiedCandidates})
	must(t, err)
	if len(all) != 2 || all[0].ID != loose.ID || all[0].Path != "/tv/loose.mkv" || all[0].ItemID != nil ||
		len(open) != 1 || open[0].ID != loose.ID || len(dismissed) != 1 || dismissed[0].ID != rv.ID {
		t.Fatalf("all %+v open %+v dismissed %+v", all, open, dismissed)
	}

	must(t, r.Settle(show.ID, review.TiedCandidates, review.TiedCandidates, review.NoMatch))
	if _, err := r.Get(rv.ID); err != nil {
		t.Fatalf("the kept reason goes: %v", err)
	}
	must(t, r.Settle(show.ID, "", review.TiedCandidates, review.NoMatch))
	if _, err := r.Get(rv.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("settled review stays: %v", err)
	}
	must(t, r.Sweep(l.ID, review.Unrecognized, []uid.ID{loose.ID}))
	if _, err := r.Get(loose.ID); err != nil {
		t.Fatalf("a kept review is swept: %v", err)
	}
	must(t, r.Sweep(l.ID, review.Unrecognized, nil))
	must(t, r.Raise(rv))
	must(t, items.Delete(show.ID))
	if left, err := r.List(review.Filter{}); err != nil || len(left) != 0 {
		t.Fatalf("left %+v %v", left, err)
	}
}

// A page holds the newest reviews at its offset, each with its own evidence
// in order; ItemsOfIdentity names the items with a review of identity.
func TestListPagesWithEvidenceAndItemsOfIdentity(t *testing.T) {
	d := dbtest.OpenPreferLocal(t)
	l := &library.Library{Name: "L", Kind: library.TV, ScanHour: 3}
	must(t, library.New(d).Create(l, nil))
	items := item.New(d)
	r := review.New(d)
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	var shows []*item.Item
	for i, reason := range []string{review.NoMatch, review.TiedCandidates, review.Unrecognized} {
		it := &item.Item{LibraryID: l.ID, Kind: item.Show, Path: "/tv/" + reason, ParsedTitle: reason}
		must(t, items.Create(it))
		shows = append(shows, it)
		ev := make([]review.Evidence, i+1)
		for j := range ev {
			ev[j] = review.Evidence{Role: review.Candidate, Provider: "tmdb", ExternalID: reason + string(rune('a'+j)), Countries: []string{"US", "GB"}[:j%2+1]}
		}
		must(t, r.Raise(&review.Review{LibraryID: l.ID, ItemID: &it.ID, Reason: reason, RaisedAt: t0.Add(time.Duration(i) * time.Hour), Evidence: ev}))
	}
	must(t, r.SetDismissed(mustList(t, r, review.Filter{Reason: review.NoMatch})[0].ID, &t0, nil))

	page := mustList(t, r, review.Filter{Limit: 2, Offset: 1})
	if len(page) != 2 || page[0].Reason != review.TiedCandidates || page[1].Reason != review.NoMatch {
		t.Fatalf("page %+v", page)
	}
	if ev := page[0].Evidence; len(ev) != 2 || ev[0].ExternalID != review.TiedCandidates+"a" || ev[1].ExternalID != review.TiedCandidates+"b" ||
		!slices.Equal(ev[1].Countries, []string{"US", "GB"}) {
		t.Fatalf("evidence of the second review %+v", ev)
	}
	if ev := page[1].Evidence; len(ev) != 1 || ev[0].ExternalID != review.NoMatch+"a" {
		t.Fatalf("evidence of the third review %+v", ev)
	}
	if all := mustList(t, r, review.Filter{}); len(all) != 3 || len(all[0].Evidence) != 3 {
		t.Fatalf("all %+v", all)
	}

	got, err := r.ItemsOfIdentity(l.ID)
	must(t, err)
	if len(got) != 2 || !got[shows[0].ID] || !got[shows[1].ID] || got[shows[2].ID] {
		t.Fatalf("items of identity (a dismissed review counts, one of another reason does not) %v", got)
	}
}

func mustList(t *testing.T, r *review.Repo, f review.Filter) []*review.Review {
	t.Helper()
	rs, err := r.List(f)
	must(t, err)
	return rs
}
