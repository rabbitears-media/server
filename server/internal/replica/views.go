package replica

import (
	"fmt"
	"slices"
	"strings"

	"github.com/rabbitears-media/server/server/internal/account"
	"github.com/rabbitears-media/server/server/internal/collection"
	"github.com/rabbitears-media/server/server/internal/db"
	"github.com/rabbitears-media/server/server/internal/item"
	"github.com/rabbitears-media/server/server/internal/playlist"
	"github.com/rabbitears-media/server/server/internal/station"
)

// copied are the server's views a snapshot carries as the server defines
// them.
var copied = []string{"membership", "playlist_reach"}

// deprecated are the views a snapshot carries for the clients that read
// them, as the server defined them before it stored what they derive or
// computed it in Go, or in place of a table it no longer syncs;
// docs/deprecations.md names what replaces each. Over the replica's own
// tables they answer as they did, so a released client's reads and its
// change notifications keep their meaning.
var deprecated = []string{
	`CREATE VIEW item_file AS
  SELECT e.item_id, ef.edition_id, ef.media_file_id FROM edition e JOIN edition_file ef ON ef.edition_id = e.id`,
	`CREATE VIEW metadata_setting AS
  SELECT COALESCE(s.metadata_source, 'local') = 'local' AS local_first,
    NOT (COALESCE(s.metadata_source, 'local') = 'remote' AND COALESCE(s.metadata_mode, 'only') = 'only') AS use_local,
    NOT (COALESCE(s.metadata_source, 'local') = 'local' AND COALESCE(s.metadata_mode, 'only') = 'only') AS use_remote
  FROM (SELECT 1) LEFT JOIN server_info s ON s.id = 1`,
	`CREATE VIEW item_shown AS
  SELECT i.id AS item_id,
    CASE WHEN z.use_remote AND r.item_id IS NOT NULL THEN r.provider ELSE '' END AS provider,
    CASE WHEN z.use_remote THEN r.provider_id END AS provider_id,
    CASE WHEN z.use_remote AND r.item_id IS NOT NULL THEN r.status ELSE 'unmatched' END AS status,
    CASE WHEN z.local_first THEN COALESCE(CASE WHEN z.use_local THEN l.title END, CASE WHEN z.use_remote THEN r.title END)
      ELSE COALESCE(CASE WHEN z.use_remote THEN r.title END, CASE WHEN z.use_local THEN l.title END) END AS title,
    CASE WHEN z.local_first THEN COALESCE(CASE WHEN z.use_local THEN l.overview END, CASE WHEN z.use_remote THEN r.overview END)
      ELSE COALESCE(CASE WHEN z.use_remote THEN r.overview END, CASE WHEN z.use_local THEN l.overview END) END AS overview,
    CASE WHEN z.local_first THEN COALESCE(CASE WHEN z.use_local THEN l.release_date END, CASE WHEN z.use_remote THEN r.release_date END)
      ELSE COALESCE(CASE WHEN z.use_remote THEN r.release_date END, CASE WHEN z.use_local THEN l.release_date END) END AS release_date,
    CASE WHEN z.local_first THEN COALESCE(CASE WHEN z.use_local THEN l.runtime_minutes END, CASE WHEN z.use_remote THEN r.runtime_minutes END)
      ELSE COALESCE(CASE WHEN z.use_remote THEN r.runtime_minutes END, CASE WHEN z.use_local THEN l.runtime_minutes END) END AS runtime_minutes,
    CASE WHEN z.local_first THEN COALESCE(CASE WHEN z.use_local THEN l.content_rating END, CASE WHEN z.use_remote THEN r.content_rating END)
      ELSE COALESCE(CASE WHEN z.use_remote THEN r.content_rating END, CASE WHEN z.use_local THEN l.content_rating END) END AS content_rating,
    CASE WHEN z.local_first THEN COALESCE(CASE WHEN z.use_local THEN l.poster_path END, CASE WHEN z.use_remote THEN r.poster_path END)
      ELSE COALESCE(CASE WHEN z.use_remote THEN r.poster_path END, CASE WHEN z.use_local THEN l.poster_path END) END AS poster_path,
    CASE WHEN z.local_first THEN COALESCE(CASE WHEN z.use_local THEN l.backdrop_path END, CASE WHEN z.use_remote THEN r.backdrop_path END)
      ELSE COALESCE(CASE WHEN z.use_remote THEN r.backdrop_path END, CASE WHEN z.use_local THEN l.backdrop_path END) END AS backdrop_path,
    CASE WHEN z.local_first THEN COALESCE(CASE WHEN z.use_local THEN l.external_id END, CASE WHEN z.use_remote THEN r.external_id END)
      ELSE COALESCE(CASE WHEN z.use_remote THEN r.external_id END, CASE WHEN z.use_local THEN l.external_id END) END AS external_id,
    CASE WHEN z.use_remote THEN r.fetched_at ELSE l.fetched_at END AS fetched_at,
    CASE WHEN z.use_remote THEN r.retry_at END AS retry_at,
    CASE WHEN z.use_remote AND r.poster_path IS NOT NULL AND NOT (z.local_first AND z.use_local AND l.poster_path IS NOT NULL)
      THEN r.provider ELSE 'local' END AS poster_from,
    CASE WHEN z.use_remote AND r.backdrop_path IS NOT NULL AND NOT (z.local_first AND z.use_local AND l.backdrop_path IS NOT NULL)
      THEN r.provider ELSE 'local' END AS backdrop_from
  FROM item i CROSS JOIN metadata_setting z
    LEFT JOIN item_metadata l ON l.item_id = i.id AND l.source = 'local'
    LEFT JOIN item_metadata r ON r.item_id = i.id AND r.source = 'remote'
  WHERE z.use_local AND l.item_id IS NOT NULL OR z.use_remote AND r.item_id IS NOT NULL`,
	`CREATE VIEW item_genre_shown AS
  SELECT g.item_id, g.genre_id FROM item_genre g CROSS JOIN metadata_setting z
  WHERE g.source = CASE
    WHEN z.local_first AND z.use_local AND EXISTS (SELECT 1 FROM item_genre x WHERE x.item_id = g.item_id AND x.source = 'local') THEN 'local'
    WHEN NOT z.local_first AND z.use_remote AND EXISTS (SELECT 1 FROM item_genre x WHERE x.item_id = g.item_id AND x.source = 'remote') THEN 'remote'
    WHEN z.local_first AND z.use_remote THEN 'remote'
    WHEN NOT z.local_first AND z.use_local THEN 'local' END`,
	`CREATE VIEW credit_shown AS
  SELECT c.* FROM credit c CROSS JOIN metadata_setting z WHERE z.use_remote`,
	`CREATE VIEW shown_credit AS
  SELECT id AS credit_id FROM credit_shown`,
	`CREATE VIEW item_keyword_shown AS
  SELECT k.* FROM item_keyword k CROSS JOIN metadata_setting z WHERE z.use_remote`,
	`CREATE VIEW profile_home_row AS
SELECT a.id AS account_id, k.kind, COALESCE(r.position, 100 + k.rank) AS position, COALESCE(r.enabled, 1) AS enabled
FROM account a
CROSS JOIN (SELECT 'next_up' AS kind, 0 AS rank UNION ALL SELECT 'on_now', 1 UNION ALL SELECT 'occasion', 2
  UNION ALL SELECT 'recently_added', 3 UNION ALL SELECT 'new_videos', 4) k
LEFT JOIN home_row r ON r.account_id = a.id AND r.kind = k.kind`,
}

// Deprecated is the name of every view in deprecated.
func Deprecated() []string {
	out := make([]string, len(deprecated))
	for i, q := range deprecated {
		out[i] = strings.Fields(q)[2] // CREATE VIEW name
	}
	return out
}

// Views is the CREATE VIEW statement of every view of a snapshot,
// dependencies first: the deprecated ones, the server's own as d defines
// them, then those generated from the fragments the server's queries use.
func Views(d db.DBTX) ([]string, error) {
	out := slices.Clone(deprecated)
	for _, name := range copied {
		var q string
		if err := d.QueryRow(`SELECT sql FROM sqlite_schema WHERE type = 'view' AND name = ?`, name).Scan(&q); err != nil {
			return nil, fmt.Errorf("view %s: %w", name, db.Wrap(err))
		}
		out = append(out, q)
	}
	return append(out, generated...), nil
}

// ceilings is, for the ceiling column c, the ratings of scale it allows as
// Audience.Args lists them.
func ceilings(scale []string, c string) string {
	q := `CASE ` + c
	for _, r := range scale {
		q += ` WHEN '` + r + `' THEN ',` + strings.Join(account.AtOrBelow(scale, r), ",") + `,'`
	}
	return q + ` ELSE ',,' END`
}

// audience is VisibleTo for profile_audience a with mode as its mode.
func audience(mode string) item.AudienceSQL {
	return item.AudienceSQL{Mode: "a." + mode, AccountID: "a.account_id", AllowList: "a.allow_list", Movie: "a.movie", TV: "a.tv"}
}

// generated are the views built from the server's own fragments, each
// after those it reads. profile_audience holds an account's Audience.Args
// as service.AudienceFor (mode) and service.BrowseAudienceFor (browse_mode)
// derive them.
var generated = []string{
	`CREATE VIEW profile_audience AS SELECT id AS account_id, kind = '` + account.Kid + `' AS mode,
		CASE WHEN kind = '` + account.Kid + `' THEN 1 WHEN hide_kids_content THEN 2 ELSE 0 END AS browse_mode,
		kind = '` + account.Kid + `' AND filter_mode = '` + account.FilterAllowList + `' AS allow_list,
		` + ceilings(account.MovieRatings, "movie_ceiling") + ` AS movie, ` + ceilings(account.TVRatings, "tv_ceiling") + ` AS tv
	FROM account`,
	`CREATE VIEW profile_item AS SELECT a.account_id, item.id AS item_id FROM profile_audience a CROSS JOIN item
	WHERE ` + item.VisibleTo("item", audience("browse_mode")),
	`CREATE VIEW profile_item_open AS SELECT a.account_id, item.id AS item_id FROM profile_audience a CROSS JOIN item
	WHERE ` + item.VisibleTo("item", audience("mode")),
	// What each item and collection shows each profile, as the server's
	// responses carry it.
	`CREATE VIEW profile_art AS SELECT a.account_id, i.id AS item_id, ` + item.URLOf(item.PosterOf("i", "a.mode")) + ` AS poster_url,
		` + item.URLOf(item.BackdropOf("i")) + ` AS backdrop_url
	FROM profile_audience a CROSS JOIN item i`,
	`CREATE VIEW profile_collection_art AS SELECT a.account_id, c.id AS collection_id,
		` + item.URLOf(collection.ArtOf("c", item.VisibleTo("item", audience("browse_mode")), false)) + ` AS poster_url,
		` + item.URLOf(collection.ArtOf("c", item.VisibleTo("item", audience("browse_mode")), true)) + ` AS backdrop_url
	FROM profile_audience a CROSS JOIN collection c`,
	`CREATE VIEW kids_item AS SELECT id AS item_id FROM item WHERE ` + item.KidsContentOf("item"),
	// Deprecated, as deprecated is: occasion_member, music_artist,
	// music_album and music_song, which clients compute themselves.
	`CREATE VIEW occasion_member AS SELECT o.id AS occasion_id, m.id AS item_id FROM occasion o CROSS JOIN item m
	WHERE m.id IN (` + item.OccasionMembersOf("o.id") + `)`,
	// Every playlist's play order to everyone; joined to profile_item it is
	// the order a member reads, seq numbering it before that filter. Its
	// clients' own play order is deprecated; profile_playlist and
	// profile_station read it.
	`CREATE VIEW playlist_row AS WITH e AS (SELECT id, rank, item_id, collection_id, edition_id FROM playlist_entry)` + playlist.Branches + `
		SELECT pe.playlist_id, ROW_NUMBER() OVER (PARTITION BY pe.playlist_id ORDER BY ` + playlist.RowOrder + `) - 1 AS seq, x.entry_id,
			x.item_id, x.edition_id, ` + playlist.Runtime + ` AS runtime_ms
		FROM x CROSS JOIN playlist_entry pe ON pe.id = x.entry_id WHERE ` + playlist.Playable,
	// The playlists each profile lists, as playlist.Repo.List: its own, and
	// those that reach it, a kid's only while one plays something it may see.
	`CREATE VIEW profile_playlist AS SELECT a.account_id, p.id AS playlist_id FROM profile_audience a CROSS JOIN playlist p
	WHERE NOT p.station_owned AND (p.owner_id = a.account_id
		OR p.id IN (SELECT r.playlist_id FROM playlist_reach r WHERE r.account_id = a.account_id) AND (a.mode = 0 OR EXISTS (
			SELECT 1 FROM playlist_row x CROSS JOIN item ON item.id = x.item_id WHERE x.playlist_id = p.id AND ` +
		item.VisibleTo("item", audience("mode")) + `)))`,
	// The stations each profile lists on the replica's household's devices.
	`CREATE VIEW profile_station AS SELECT a.account_id, s.id AS station_id FROM profile_audience a CROSS JOIN station s
	WHERE ` + station.SeenOf("s", "s.owner_id", "s.owner_household_id", "a.account_id", "(SELECT household_id FROM replica_meta)") + ` AND (a.browse_mode = 0 OR
		(SELECT ` + playlist.AllowsOf("a.browse_mode = 2") + ` FROM (SELECT COUNT(*) AS total, COALESCE(SUM(` +
		item.VisibleTo("item", audience("browse_mode")) + `), 0) AS seen
			FROM playlist_row x CROSS JOIN item ON item.id = x.item_id WHERE x.playlist_id = s.playlist_id)))`,
	`CREATE VIEW music_artist AS SELECT a.id AS item_id, ` + item.CleanOf("a") + ` AS clean,
		` + item.ArtistAlbumsOf("a", "0") + ` AS album_count, ` + item.ArtistSongsOf("a", "0") + ` AS song_count,
		` + item.ArtistAlbumsOf("a", "1") + ` AS clean_album_count, ` + item.ArtistSongsOf("a", "1") + ` AS clean_song_count
	FROM item a WHERE a.kind = 'artist'`,
	`CREATE VIEW music_album AS SELECT al.id AS item_id, ar.parsed_title AS artist_name, ` + item.CleanOf("al") + ` AS clean,
		` + item.AlbumSongsOf("al", "0") + ` AS song_count, ` + item.AlbumDurationOf("al", "0") + ` AS duration_ms,
		` + item.AlbumSongsOf("al", "1") + ` AS clean_song_count, ` + item.AlbumDurationOf("al", "1") + ` AS clean_duration_ms,
		` + item.AlbumLosslessOf("al") + ` AS lossless
	FROM ` + item.AlbumRows + ` WHERE al.kind = 'album'`,
	`CREATE VIEW music_song AS SELECT s.id AS item_id, ` + item.SongColumns + `, ` + item.CleanOf("s") + ` AS clean
	FROM ` + item.SongRows + ` WHERE s.kind = 'song'`,
}
