package item

import (
	"database/sql"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/rabbitears-media/server/server/internal/db"
	"github.com/rabbitears-media/server/server/internal/uid"
)

// The shown tables hold what each item shows under the metadata settings:
// shown_metadata a row per item with metadata to show, each field from its
// local or remote row; shown_genre the genres of the one source an item's
// genres are shown from; shown_credit and shown_keyword every credit and
// keyword while the settings use remote data. Every write to an item's
// metadata, genres, credits or keywords calls RefreshShown in its
// transaction, and a change of the settings RefreshAllShown. An item has
// none of these rows until its metadata is written, and deleting one
// deletes them.

// Setting is the admin's metadata settings: Source ("local" or "remote")
// leads, and Mode "preferred" lets the other source fill what it lacks
// where "only" uses Source alone.
type Setting struct{ Source, Mode string }

// DefaultSetting is the setting of a server that has stored none.
var DefaultSetting = Setting{Source: "local", Mode: "only"}

// LocalFirst is whether a local value goes before a remote one.
func (s Setting) LocalFirst() bool { return s.Source == "local" }

// UsesLocal is whether local rows show at all.
func (s Setting) UsesLocal() bool { return s.Source != "remote" || s.Mode != "only" }

// UsesRemote is whether remote rows show at all; credits and keywords show
// only while they do.
func (s Setting) UsesRemote() bool { return s.Source != "local" || s.Mode != "only" }

// UsesRemoteSQL is Setting.UsesRemote over the stored setting, for a query.
const UsesRemoteSQL = `COALESCE((SELECT metadata_source <> 'local' OR metadata_mode <> 'only' FROM server_info WHERE id = 1), 0)`

// ReadSetting reads the stored metadata settings.
func ReadSetting(d db.DBTX) (Setting, error) {
	var s Setting
	err := d.QueryRow(`SELECT metadata_source, metadata_mode FROM server_info WHERE id = 1`).Scan(&s.Source, &s.Mode)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultSetting, nil
	}
	return s, db.Wrap(err)
}

// MetadataRow is one item_metadata row as stored, nil for NULL.
type MetadataRow struct {
	Provider       string
	ProviderID     *int64
	Status         string
	Title          *string
	Overview       *string
	ReleaseDate    *string
	RuntimeMinutes *int64
	ContentRating  *string
	PosterPath     *string
	BackdropPath   *string
	ExternalID     *string
	FetchedAt      *int64
	RetryAt        *int64
}

// ShownRow is what an item shows: each field from its local or remote row,
// and the provider each image came from, Local for the local row.
type ShownRow struct {
	MetadataRow
	PosterFrom, BackdropFrom string
}

// Resolve is what an item with these local and remote rows, nil for none,
// shows under s; false when s leaves it none to show. Each text, number and
// image field is the leading source's value, else, while s uses both, the
// other's. Provider, provider id, status and retry time are the remote
// row's while s uses remote rows, else "", none, Unmatched and none; the
// fetch time is the remote row's while s uses remote rows, else the local
// row's.
func Resolve(s Setting, local, remote *MetadataRow) (ShownRow, bool) {
	if !s.UsesLocal() {
		local = nil
	}
	if !s.UsesRemote() {
		remote = nil
	}
	if local == nil && remote == nil {
		return ShownRow{}, false
	}
	first, second := local, remote
	if !s.LocalFirst() {
		first, second = remote, local
	}
	text := func(f func(*MetadataRow) *string) *string { return pick(f, first, second) }
	out := ShownRow{MetadataRow: MetadataRow{
		Provider: "", Status: Unmatched,
		Title:          text(func(m *MetadataRow) *string { return m.Title }),
		Overview:       text(func(m *MetadataRow) *string { return m.Overview }),
		ReleaseDate:    text(func(m *MetadataRow) *string { return m.ReleaseDate }),
		RuntimeMinutes: pick(func(m *MetadataRow) *int64 { return m.RuntimeMinutes }, first, second),
		ContentRating:  text(func(m *MetadataRow) *string { return m.ContentRating }),
		PosterPath:     text(func(m *MetadataRow) *string { return m.PosterPath }),
		BackdropPath:   text(func(m *MetadataRow) *string { return m.BackdropPath }),
		ExternalID:     text(func(m *MetadataRow) *string { return m.ExternalID }),
	}, PosterFrom: Local, BackdropFrom: Local}
	switch {
	case remote != nil:
		out.Provider, out.ProviderID, out.Status, out.FetchedAt, out.RetryAt = remote.Provider, remote.ProviderID, remote.Status,
			remote.FetchedAt, remote.RetryAt
	case !s.UsesRemote():
		out.FetchedAt = local.FetchedAt
	}
	// An image is the remote row's unless the local row leads with one.
	localLeads := func(p *string) bool { return s.LocalFirst() && local != nil && p != nil }
	if remote != nil && remote.PosterPath != nil && !localLeads(field(local, func(m *MetadataRow) *string { return m.PosterPath })) {
		out.PosterFrom = remote.Provider
	}
	if remote != nil && remote.BackdropPath != nil && !localLeads(field(local, func(m *MetadataRow) *string { return m.BackdropPath })) {
		out.BackdropFrom = remote.Provider
	}
	return out, true
}

// pick is f of the first row that has it, nil when neither does.
func pick[T any](f func(*MetadataRow) *T, rows ...*MetadataRow) *T {
	for _, m := range rows {
		if v := field(m, f); v != nil {
			return v
		}
	}
	return nil
}

// field is f of m, nil without m.
func field[T any](m *MetadataRow, f func(*MetadataRow) *T) *T {
	if m == nil {
		return nil
	}
	return f(m)
}

// GenreSource is the source of the item_genre rows an item with genres of
// those sources shows under s: the leading source's while it is used and
// the item has some, else the other's while it is used; "" for none.
func GenreSource(s Setting, hasLocal, hasRemote bool) string {
	switch {
	case s.LocalFirst() && s.UsesLocal() && hasLocal:
		return "local"
	case !s.LocalFirst() && s.UsesRemote() && hasRemote:
		return "remote"
	case s.LocalFirst() && s.UsesRemote():
		return "remote"
	case !s.LocalFirst() && s.UsesLocal():
		return "local"
	}
	return ""
}

// SortTitleOf is the sort title of a movie or show showing title t: t less
// one leading English article, "the", "a" or "an" in any ASCII case,
// followed by ASCII whitespace and more text.
func SortTitleOf(t string) string {
	r := []rune(t)
	for _, article := range []string{"the", "an", "a"} {
		n := len(article)
		if len(r) <= n || asciiLower(string(r[:n])) != article {
			continue
		}
		rest := strings.TrimLeft(string(r[n:]), " \t\n\v\f\r")
		if k := len([]rune(rest)); k >= 1 && k <= len(r)-n-1 {
			return rest
		}
	}
	return t
}

// asciiLower lowers only ASCII letters, as SQLite's lower() does.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// RefreshShown rewrites the shown rows of ids, and the sort titles of the
// movies and shows among them, from their stored rows and the settings.
func RefreshShown(d db.DBTX, ids ...uid.ID) error {
	s, err := ReadSetting(d)
	if err != nil {
		return err
	}
	ids = slices.Compact(slices.SortedFunc(slices.Values(ids), uid.ID.Compare))
	for len(ids) > 0 {
		n := min(len(ids), 500)
		in, args := db.In(ids[:n])
		if err := refresh(d, s, func(c string) string { return c + ` IN ` + in }, args); err != nil {
			return err
		}
		ids = ids[n:]
	}
	return nil
}

// RefreshAllShown rewrites every item's shown rows and sort title, as a
// change of the settings needs.
func RefreshAllShown(d db.DBTX) error {
	s, err := ReadSetting(d)
	if err != nil {
		return err
	}
	return refresh(d, s, func(string) string { return `1` }, nil)
}

// refresh rewrites the shown rows and sort titles of the items whose id,
// in the column it is given, in selects. A row already as it should be is
// left untouched, so its sync stamp holds.
func refresh(d db.DBTX, s Setting, in func(col string) string, args []any) error {
	for _, step := range []func(db.DBTX, Setting, func(string) string, []any) error{
		refreshMetadata, refreshSortTitles, refreshGenres, refreshCredits, refreshKeywords,
	} {
		if err := step(d, s, in, args); err != nil {
			return err
		}
	}
	return nil
}

const metadataRowCols = `provider, provider_id, status, title, overview, release_date, runtime_minutes, content_rating, poster_path,
	backdrop_path, external_id, fetched_at, retry_at`

func refreshMetadata(d db.DBTX, s Setting, in func(string) string, args []any) error {
	rows, err := d.Query(`SELECT item_id, source, `+metadataRowCols+` FROM item_metadata WHERE `+in("item_id"), args...)
	if err != nil {
		return db.Wrap(err)
	}
	type pair struct{ local, remote *MetadataRow }
	stored := map[uid.ID]*pair{}
	for rows.Next() {
		var id uid.ID
		var source string
		var m MetadataRow
		if err := rows.Scan(&id, &source, &m.Provider, &m.ProviderID, &m.Status, &m.Title, &m.Overview, &m.ReleaseDate, &m.RuntimeMinutes,
			&m.ContentRating, &m.PosterPath, &m.BackdropPath, &m.ExternalID, &m.FetchedAt, &m.RetryAt); err != nil {
			_ = rows.Close()
			return db.Wrap(err)
		}
		p := stored[id]
		if p == nil {
			p = &pair{}
			stored[id] = p
		}
		if source == "local" {
			p.local = &m
		} else {
			p.remote = &m
		}
	}
	if err := rows.Close(); err != nil {
		return db.Wrap(err)
	}
	if err := rows.Err(); err != nil {
		return db.Wrap(err)
	}
	rows, err = d.Query(`SELECT item_id FROM shown_metadata WHERE `+in("item_id"), args...)
	held, err := db.Collect(rows, err, db.Column[uid.ID])
	if err != nil {
		return err
	}
	shown := map[uid.ID]bool{}
	for _, id := range slices.SortedFunc(maps.Keys(stored), uid.ID.Compare) {
		p := stored[id]
		v, ok := Resolve(s, p.local, p.remote)
		if !ok {
			continue
		}
		shown[id] = true
		if _, err := d.Exec(`INSERT INTO shown_metadata (item_id, provider, provider_id, status, title, overview, release_date, runtime_minutes,
				content_rating, poster_path, backdrop_path, external_id, fetched_at, retry_at, poster_from, backdrop_from)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT (item_id) DO UPDATE SET provider = excluded.provider, provider_id = excluded.provider_id, status = excluded.status,
				title = excluded.title, overview = excluded.overview, release_date = excluded.release_date,
				runtime_minutes = excluded.runtime_minutes, content_rating = excluded.content_rating, poster_path = excluded.poster_path,
				backdrop_path = excluded.backdrop_path, external_id = excluded.external_id, fetched_at = excluded.fetched_at,
				retry_at = excluded.retry_at, poster_from = excluded.poster_from, backdrop_from = excluded.backdrop_from
			WHERE (provider, provider_id, status, title, overview, release_date, runtime_minutes, content_rating, poster_path, backdrop_path,
				external_id, fetched_at, retry_at, poster_from, backdrop_from) IS NOT (excluded.provider, excluded.provider_id, excluded.status,
				excluded.title, excluded.overview, excluded.release_date, excluded.runtime_minutes, excluded.content_rating,
				excluded.poster_path, excluded.backdrop_path, excluded.external_id, excluded.fetched_at, excluded.retry_at,
				excluded.poster_from, excluded.backdrop_from)`,
			id, v.Provider, v.ProviderID, v.Status, v.Title, v.Overview, v.ReleaseDate, v.RuntimeMinutes, v.ContentRating, v.PosterPath,
			v.BackdropPath, v.ExternalID, v.FetchedAt, v.RetryAt, v.PosterFrom, v.BackdropFrom); err != nil {
			return db.Wrap(err)
		}
	}
	for _, id := range held {
		if shown[id] {
			continue
		}
		if _, err := d.Exec(`DELETE FROM shown_metadata WHERE item_id = ?`, id); err != nil {
			return db.Wrap(err)
		}
	}
	return nil
}

func refreshSortTitles(d db.DBTX, _ Setting, in func(string) string, args []any) error {
	rows, err := d.Query(`SELECT i.id, COALESCE(NULLIF((SELECT m.title FROM shown_metadata m WHERE m.item_id = i.id), ''), i.parsed_title),
		i.sort_title FROM item i WHERE i.kind IN ('`+Movie+`','`+Show+`') AND `+in("i.id"), args...)
	type title struct {
		id    uid.ID
		shown string
		sort  *string
	}
	titles, err := db.Collect(rows, err, func(s db.Scanner) (title, error) {
		var t title
		return t, s.Scan(&t.id, &t.shown, &t.sort)
	})
	if err != nil {
		return err
	}
	for _, t := range titles {
		if want := SortTitleOf(t.shown); t.sort == nil || *t.sort != want {
			if _, err := d.Exec(`UPDATE item SET sort_title = ? WHERE id = ?`, want, t.id); err != nil {
				return db.Wrap(err)
			}
		}
	}
	return nil
}

func refreshGenres(d db.DBTX, s Setting, in func(string) string, args []any) error {
	rows, err := d.Query(`SELECT item_id, MAX(source = 'local'), MAX(source = 'remote') FROM item_genre WHERE `+in("item_id")+` GROUP BY item_id
		UNION ALL SELECT DISTINCT item_id, 0, 0 FROM shown_genre WHERE `+in("item_id")+`
			AND item_id NOT IN (SELECT item_id FROM item_genre WHERE `+in("item_id")+`)`, slices.Concat(args, args, args)...)
	type sources struct {
		id            uid.ID
		local, remote bool
	}
	items, err := db.Collect(rows, err, func(s db.Scanner) (sources, error) {
		var x sources
		return x, s.Scan(&x.id, &x.local, &x.remote)
	})
	if err != nil {
		return err
	}
	for _, x := range items {
		src := GenreSource(s, x.local, x.remote)
		if _, err := d.Exec(`DELETE FROM shown_genre WHERE item_id = ?1
			AND genre_id NOT IN (SELECT genre_id FROM item_genre WHERE item_id = ?1 AND source = ?2)`, x.id, src); err != nil {
			return db.Wrap(err)
		}
		if _, err := d.Exec(`INSERT OR IGNORE INTO shown_genre (item_id, genre_id)
			SELECT item_id, genre_id FROM item_genre WHERE item_id = ? AND source = ?`, x.id, src); err != nil {
			return db.Wrap(err)
		}
	}
	return nil
}

func refreshCredits(d db.DBTX, s Setting, in func(string) string, args []any) error {
	q := `DELETE FROM shown_credit WHERE credit_id IN (SELECT id FROM credit WHERE ` + in("item_id") + `)`
	if s.UsesRemote() {
		q = `INSERT OR IGNORE INTO shown_credit (credit_id) SELECT id FROM credit WHERE ` + in("item_id")
	}
	_, err := d.Exec(q, args...)
	return db.Wrap(err)
}

func refreshKeywords(d db.DBTX, s Setting, in func(string) string, args []any) error {
	q := `DELETE FROM shown_keyword WHERE ` + in("item_id")
	if s.UsesRemote() {
		q += ` AND (item_id, keyword_id) NOT IN (SELECT item_id, keyword_id FROM item_keyword)`
	}
	if _, err := d.Exec(q, args...); err != nil || !s.UsesRemote() {
		return db.Wrap(err)
	}
	_, err := d.Exec(`INSERT OR IGNORE INTO shown_keyword (item_id, keyword_id) SELECT item_id, keyword_id FROM item_keyword WHERE `+in("item_id"),
		args...)
	return db.Wrap(err)
}
