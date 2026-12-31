package scan

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/rabbitears-media/server/server/internal/db/dbtest"
	"github.com/rabbitears-media/server/server/internal/item"
	"github.com/rabbitears-media/server/server/internal/library"
	"github.com/rabbitears-media/server/server/internal/mediafile"
	"github.com/rabbitears-media/server/server/internal/review"
)

type noMusic struct{ MusicProvider }

// The hourly lookup of a library whose titles are all matched and unchanged
// reads it in as many queries with three titles as with one: nothing is read
// per movie, show, episode or album.
func TestUnchangedLookUpReadsTheLibraryInBulk(t *testing.T) {
	for _, kind := range []string{library.Movies, library.TV, library.Music} {
		t.Run(kind, func(t *testing.T) {
			e := newEnv(t, kind, "")
			e.s.Provider, e.s.Music = noShows{}, noMusic{}
			id := int64(0)
			matched := func(it *item.Item) {
				id++
				must(t, e.items.SetMetadata(&item.Metadata{ItemID: it.ID, Provider: "tmdb", ProviderID: &id, Status: item.Matched, FetchedAt: e.clock}))
			}
			title := func() {
				n := fmt.Sprint(id)
				dir := filepath.Join(e.root, "T"+n+" (2001)")
				var st stated
				var err error
				switch kind {
				case library.Movies:
					m := &item.Item{LibraryID: e.lib.ID, Kind: item.Movie, ParsedTitle: "T" + n}
					must(t, e.items.Create(m))
					must(t, e.files.CreateFile(&mediafile.File{ItemID: &m.ID, Path: filepath.Join(dir, "T"+n+" (2001).mkv")}))
					matched(m)
					st, err = e.s.statedVideo(m)
					must(t, err)
					must(t, e.items.SetIdentityStamp(m.ID, st.stamp))
				case library.TV:
					show := &item.Item{LibraryID: e.lib.ID, Kind: item.Show, ParsedTitle: "T" + n, Path: dir}
					must(t, e.items.Create(show))
					matched(show)
					one := 1
					season := &item.Item{LibraryID: e.lib.ID, ParentID: &show.ID, Kind: item.Season, SeasonNumber: &one}
					must(t, e.items.Create(season))
					for ep := range 3 {
						number := ep + 1
						it := &item.Item{LibraryID: e.lib.ID, ParentID: &season.ID, Kind: item.Episode, SeasonNumber: &one, EpisodeNumber: &number}
						must(t, e.items.Create(it))
						must(t, e.files.CreateFile(&mediafile.File{ItemID: &it.ID, Path: filepath.Join(dir, fmt.Sprintf("T%s S01E0%d.mkv", n, number))}))
						matched(it)
					}
					st, err = e.s.statedVideo(show)
					must(t, err)
					must(t, e.items.SetIdentityStamp(show.ID, st.stamp))
				case library.Music:
					artist := &item.Item{LibraryID: e.lib.ID, Kind: item.Artist, ParsedTitle: "A" + n}
					must(t, e.items.Create(artist))
					al := &item.Item{LibraryID: e.lib.ID, ParentID: &artist.ID, Kind: item.Album, ParsedTitle: "T" + n}
					must(t, e.items.Create(al))
					for tr := range 3 {
						must(t, e.items.Create(&item.Item{LibraryID: e.lib.ID, ParentID: &al.ID, Kind: item.Song, ParsedTitle: fmt.Sprint(tr),
							Path: filepath.Join(dir, fmt.Sprintf("%d.flac", tr))}))
					}
					matched(al)
					st, err = e.s.statedAlbum(al)
					must(t, err)
					must(t, e.items.SetIdentityStamp(al.ID, st.stamp))
				}
			}
			queries := func() int {
				p := &dbtest.Planner{DBTX: e.d}
				items, files, libs, reviews := e.s.Items, e.s.Files, e.s.Libraries, e.s.Reviews
				e.s.Items, e.s.Files, e.s.Libraries, e.s.Reviews = item.New(p), mediafile.New(p), library.New(p), review.New(p)
				defer func() { e.s.Items, e.s.Files, e.s.Libraries, e.s.Reviews = items, files, libs, reviews }()
				if failed, more, err := e.s.lookUp(context.Background(), e.lib, nil); failed != 0 || more || err != nil {
					t.Fatalf("lookUp: %d failed, more %v, %v", failed, more, err)
				}
				return len(p.Plans)
			}
			title()
			one := queries()
			title()
			title()
			if three := queries(); three != one {
				t.Fatalf("%d queries with one title, %d with three", one, three)
			}
		})
	}
}
