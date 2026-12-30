package httpapi_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/rabbitears-media/server/server/api"
	"github.com/rabbitears-media/server/server/internal/uid"
)

func (e *env) star(u user, id uid.ID) {
	e.t.Helper()
	e.expect(204, "PUT", favoritesOf(u.account.ID)+"/"+itoa(id), u.token, nil, nil)
}

func songIDs(p api.MusicSongPage) []uid.ID {
	var out []uid.ID
	for _, s := range p.Items {
		out = append(out, s.Id)
	}
	return out
}

func videoIDs(p api.YouTubeVideoPage) []uid.ID {
	var out []uid.ID
	for _, v := range p.Items {
		out = append(out, v.Id)
	}
	return out
}

// favorite keeps only what the profile starred itself, with its own total
// and paging, and order reverses a sort's key.
func TestMusicListFavoriteAndOrder(t *testing.T) {
	e := newEnv(t)
	m := e.music()
	tok := e.plain.token
	// A starred album or artist does not star its songs.
	e.star(e.plain, m.album.Id)
	e.star(e.plain, m.band.Id)
	e.star(e.plain, m.songs[2].Id)
	e.star(e.plain, m.songs[0].Id)

	var songs api.MusicSongPage
	e.expect(200, "GET", "/music/songs?favorite=true", tok, nil, &songs)
	if got := songIDs(songs); !slices.Equal(got, []uid.ID{m.songs[2].Id, m.songs[0].Id}) || songs.Total != 2 { // Last Call, Opening
		t.Fatalf("favorite songs by title: %v of %d", got, songs.Total)
	}
	e.expect(200, "GET", "/music/songs?favorite=true&limit=1", tok, nil, &songs)
	if len(songs.Items) != 1 || songs.NextOffset == nil || *songs.NextOffset != 1 || songs.Total != 2 {
		t.Fatalf("favorite songs paged: %+v", songs)
	}
	e.expect(200, "GET", "/music/songs?favorite=true&order=desc", tok, nil, &songs)
	if got := songIDs(songs); !slices.Equal(got, []uid.ID{m.songs[0].Id, m.songs[2].Id}) {
		t.Fatalf("favorite songs Z to A: %v", got)
	}
	e.expect(200, "GET", "/music/songs?favorite=false", tok, nil, &songs)
	if songs.Total != 4 {
		t.Fatalf("favorite=false is no filter: %+v", songs)
	}
	// Another profile's stars are its own.
	e.expect(200, "GET", "/music/songs?favorite=true", e.admin.token, nil, &songs)
	if len(songs.Items) != 0 || songs.Total != 0 {
		t.Fatalf("the other adult starred nothing: %+v", songs)
	}

	// An album's own direction is its track order, reversed by desc; added
	// and popular run newest and most first, so asc reverses them.
	e.expect(200, "GET", "/music/songs?albumId="+itoa(m.album.Id)+"&order=desc", tok, nil, &songs)
	if got := songIDs(songs); !slices.Equal(got, []uid.ID{m.songs[2].Id, m.songs[1].Id, m.songs[0].Id}) {
		t.Fatalf("an album's songs reversed: %v", got)
	}
	var newest, oldest api.MusicSongPage
	e.expect(200, "GET", "/music/songs?sort=added", tok, nil, &newest)
	e.expect(200, "GET", "/music/songs?sort=added&order=asc", tok, nil, &oldest)
	slices.Reverse(oldest.Items)
	if !slices.Equal(songIDs(newest), songIDs(oldest)) || len(newest.Items) != 4 {
		t.Fatalf("added: newest first %v, asc reversed %v", songIDs(newest), songIDs(oldest))
	}
	var same api.MusicSongPage
	e.expect(200, "GET", "/music/songs?order=asc", tok, nil, &same)
	e.expect(200, "GET", "/music/songs", tok, nil, &newest)
	if !slices.Equal(songIDs(same), songIDs(newest)) {
		t.Fatalf("asc is the default of title: %v %v", songIDs(same), songIDs(newest))
	}

	var albums api.MusicAlbumPage
	e.expect(200, "GET", "/music/albums?favorite=true", tok, nil, &albums)
	if len(albums.Items) != 1 || albums.Items[0].Id != m.album.Id || albums.Total != 1 {
		t.Fatalf("favorite albums: %+v", albums)
	}
	e.expect(200, "GET", "/music/albums?order=desc", tok, nil, &albums)
	if len(albums.Items) != 2 || albums.Items[0].Id != m.loose.Id || albums.Items[1].Id != m.album.Id {
		t.Fatalf("albums Z to A: %+v", albums)
	}
	e.expect(200, "GET", "/music/albums?sort=year", tok, nil, &albums)
	first := albums.Items[0].Id
	e.expect(200, "GET", "/music/albums?sort=year&order=asc", tok, nil, &albums)
	if albums.Items[len(albums.Items)-1].Id != first {
		t.Fatalf("year asc reverses newest first: %+v", albums)
	}
	e.expect(400, "GET", "/music/albums?order=sideways", tok, nil, nil)
	e.expect(400, "GET", "/music/songs?favorite=maybe", tok, nil, nil)
}

func TestYouTubeListFavoriteAndOrder(t *testing.T) {
	e := newEnv(t)
	tb := e.youtubeLibrary()
	tok := e.plain.token
	e.star(e.plain, tb.older)

	var vids api.YouTubeVideoPage
	e.expect(200, "GET", "/youtube/videos?favorite=true", tok, nil, &vids)
	if got := videoIDs(vids); !slices.Equal(got, []uid.ID{tb.older}) {
		t.Fatalf("favorite videos: %v", got)
	}
	e.expect(200, "GET", "/youtube/videos?favorite=true&unwatched=true&channelId="+itoa(tb.playlist), tok, nil, &vids)
	if len(vids.Items) != 0 {
		t.Fatalf("favorite narrows the other filters: %+v", vids)
	}
	e.expect(200, "GET", "/youtube/videos?favorite=true", e.admin.token, nil, &vids)
	if len(vids.Items) != 0 {
		t.Fatalf("the other adult starred nothing: %+v", vids)
	}

	// Newest is the default and runs newest first; oldest runs the other way.
	for query, want := range map[string][]uid.ID{
		"channelId=%s":                        {tb.newer, tb.older},
		"channelId=%s&order=desc":             {tb.newer, tb.older},
		"channelId=%s&order=asc":              {tb.older, tb.newer},
		"channelId=%s&sort=oldest":            {tb.older, tb.newer},
		"channelId=%s&sort=oldest&order=asc":  {tb.older, tb.newer},
		"channelId=%s&sort=oldest&order=desc": {tb.newer, tb.older},
		"channelId=%s&sort=title&order=desc":  {tb.older, tb.newer}, // Sharpening, Building
		"channelId=%s&sort=title":             {tb.newer, tb.older},
	} {
		var page api.YouTubeVideoPage
		e.expect(200, "GET", "/youtube/videos?"+fmt.Sprintf(query, itoa(tb.channel)), tok, nil, &page)
		if got := videoIDs(page); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", query, got, want)
		}
	}

	var chs api.YouTubeChannelPage
	e.expect(200, "GET", "/youtube/channels?order=desc", tok, nil, &chs)
	if len(chs.Items) != 2 || chs.Items[0].Id != tb.channel {
		t.Fatalf("channels Z to A: %+v", chs)
	}
	e.expect(200, "GET", "/youtube/channels?sort=latest&order=asc", tok, nil, &chs)
	if len(chs.Items) != 2 || chs.Items[0].Id != tb.playlist {
		t.Fatalf("channels by oldest latest video: %+v", chs)
	}
}

// A favorite the profile may not browse stays out of the filtered list, and
// comes back with the audience.
func TestYouTubeFavoriteKeepsAudienceRules(t *testing.T) {
	a := newAudienceEnv(t)
	tb := a.tb
	a.star(a.plain, tb.newer)
	listed := func() bool {
		var vids api.YouTubeVideoPage
		a.expect(200, "GET", "/youtube/videos?favorite=true", a.plain.token, nil, &vids)
		return slices.Contains(videoIDs(vids), tb.newer)
	}
	if !listed() {
		t.Fatal("an unmarked channel is for adults, and the adult favorite is listed")
	}
	a.mark(tb.channel, "kids")
	if listed() {
		t.Fatal("an adult hiding kids' content is not listed a kids' channel's favorite")
	}
	a.mark(tb.channel, "everyone")
	if !listed() {
		t.Fatal("a favorite is listed again once its channel is for everyone")
	}
}
