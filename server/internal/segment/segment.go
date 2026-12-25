// Package segment holds the intros and credits players may skip, which the
// Skip segments task finds, the record of the files it analyzed, and their
// repository.
package segment

import (
	"strings"
	"time"

	"github.com/rabbitears-media/server/server/internal/db"
	"github.com/rabbitears-media/server/server/internal/uid"
)

// Kinds and sources.
const (
	Intro   = "intro"
	Credits = "credits"
	// Audio is a segment the file's audio shares with other episodes of its
	// season; Chapter one a chapter's title names.
	Audio   = "audio"
	Chapter = "chapter"
)

// Segment is a stretch of a file a viewer may skip, at most one of each
// kind per file.
type Segment struct {
	ID          uid.ID
	MediaFileID uid.ID
	Kind        string
	StartMs     int64
	EndMs       int64
	Source      string
	CreatedAt   time.Time
	ModifiedAt  time.Time
}

// Repo persists segments and analyses.
type Repo struct{ d db.DBTX }

// New returns a repository over d.
func New(d db.DBTX) *Repo { return &Repo{d} }

const cols = `id, media_file_id, kind, start_ms, end_ms, source, created_at, modified_at`

func scan(s db.Scanner) (*Segment, error) {
	var v Segment
	var created, modified int64
	if err := s.Scan(&v.ID, &v.MediaFileID, &v.Kind, &v.StartMs, &v.EndMs, &v.Source, &created, &modified); err != nil {
		return nil, db.Wrap(err)
	}
	v.CreatedAt, v.ModifiedAt = db.FromMs(created), db.FromMs(modified)
	return &v, nil
}

// ForFile lists a file's segments by start.
func (r *Repo) ForFile(fileID uid.ID) ([]*Segment, error) {
	rows, err := r.d.Query(`SELECT `+cols+` FROM media_segment WHERE media_file_id = ? ORDER BY start_ms, kind`, fileID)
	return db.Collect(rows, err, scan)
}

// Put records that the file was analyzed as it was at modifiedAt against
// compared other episodes, and makes segs, by kind, start, end and source,
// its segments: a kind it had
// keeps its row and id, changed only where segs moves it, and a kind segs
// lacks is deleted, so analyzing again unchanged writes no synced change.
func (r *Repo) Put(fileID uid.ID, modifiedAt time.Time, compared int, segs []*Segment) error {
	return db.InTx(r.d, func(tx db.DBTX) error {
		now := db.Now()
		kinds := []any{fileID}
		for _, s := range segs {
			kinds = append(kinds, s.Kind)
			if _, err := tx.Exec(`INSERT INTO media_segment (id, media_file_id, kind, start_ms, end_ms, source, created_at, modified_at)
				VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?7)
				ON CONFLICT (media_file_id, kind) DO UPDATE SET start_ms = excluded.start_ms, end_ms = excluded.end_ms,
				source = excluded.source, modified_at = excluded.modified_at
				WHERE start_ms != excluded.start_ms OR end_ms != excluded.end_ms OR source != excluded.source`,
				uid.New(), fileID, s.Kind, s.StartMs, s.EndMs, s.Source, db.Ms(now)); err != nil {
				return db.Wrap(err)
			}
		}
		marks := strings.TrimSuffix(strings.Repeat("?,", len(kinds)-1), ",")
		q := `DELETE FROM media_segment WHERE media_file_id = ?`
		if len(segs) > 0 {
			q += ` AND kind NOT IN (` + marks + `)`
		}
		if _, err := tx.Exec(q, kinds...); err != nil {
			return db.Wrap(err)
		}
		return analyzed(tx, fileID, modifiedAt, compared, false)
	})
}

// Failed records that analyzing the file as it was at modifiedAt failed,
// and deletes its segments; it is not analyzed again until it changes.
func (r *Repo) Failed(fileID uid.ID, modifiedAt time.Time) error {
	return db.InTx(r.d, func(tx db.DBTX) error {
		if _, err := tx.Exec(`DELETE FROM media_segment WHERE media_file_id = ?`, fileID); err != nil {
			return db.Wrap(err)
		}
		return analyzed(tx, fileID, modifiedAt, 0, true)
	})
}

func analyzed(tx db.DBTX, fileID uid.ID, modifiedAt time.Time, compared int, failed bool) error {
	_, err := tx.Exec(`INSERT INTO segment_analysis (media_file_id, source_modified_at, compared, failed, analyzed_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (media_file_id) DO UPDATE SET source_modified_at = excluded.source_modified_at, compared = excluded.compared,
		failed = excluded.failed, analyzed_at = excluded.analyzed_at`, fileID, db.Ms(modifiedAt), compared, failed, db.Ms(db.Now()))
	return db.Wrap(err)
}

// File is a media file the task may analyze, as one item it belongs to,
// an episode or a movie, holds it.
type File struct {
	ID             uid.ID
	Path           string
	FileModifiedAt time.Time
	DurationMs     int64
	// AudioStream is the ffmpeg stream index of the file's default audio
	// track, else its first.
	AudioStream int
	ItemID      uid.ID
	ItemKind    string
	SeasonID    *uid.ID // an episode's parent
	Episode     int     // an episode's number, 0 when it has none
}

// analyzable selects, once each, the probed files on disk, with audio and
// a length, of episodes and movies, each with the item it is first listed
// under.
const analyzable = `WITH f AS (SELECT mf.id, mf.path, mf.file_modified_at, mf.duration_ms,
		(SELECT t.stream_index FROM track t WHERE t.media_file_id = mf.id AND t.kind = 'audio' ORDER BY t.is_default DESC, t.stream_index LIMIT 1) AS audio,
		i.id AS item_id, i.kind, i.parent_id, COALESCE(i.episode_number, 0) AS episode,
		row_number() OVER (PARTITION BY mf.id ORDER BY i.episode_number, i.id) AS nth
	FROM media_file mf JOIN edition_file ef ON ef.media_file_id = mf.id JOIN edition e ON e.id = ef.edition_id JOIN item i ON i.id = e.item_id
	WHERE mf.probed_at IS NOT NULL AND mf.missing_at IS NULL AND mf.duration_ms > 0 AND i.kind IN ('episode', 'movie'))
	SELECT id, path, file_modified_at, duration_ms, audio, item_id, kind, parent_id, episode FROM f WHERE nth = 1 AND audio IS NOT NULL`

func scanFile(s db.Scanner) (*File, error) {
	var f File
	var modified int64
	if err := s.Scan(&f.ID, &f.Path, &modified, &f.DurationMs, &f.AudioStream, &f.ItemID, &f.ItemKind, &f.SeasonID, &f.Episode); err != nil {
		return nil, db.Wrap(err)
	}
	f.FileModifiedAt = db.FromMs(modified)
	return &f, nil
}

// Pending lists the files to analyze, by season and episode, then movies:
// each one never analyzed as it is on disk now, and each episode analyzed
// against fewer other episodes than both most and the number of other
// episodes its season has now.
func (r *Repo) Pending(most int) ([]*File, error) {
	rows, err := r.d.Query(`WITH a AS (`+analyzable+`)
		SELECT a.id, a.path, a.file_modified_at, a.duration_ms, a.audio, a.item_id, a.kind, a.parent_id, a.episode FROM a
		LEFT JOIN segment_analysis s ON s.media_file_id = a.id
		WHERE s.media_file_id IS NULL OR s.source_modified_at != a.file_modified_at
			OR a.kind = 'episode' AND s.failed = 0 AND s.compared < min(?, (SELECT count(DISTINCT b.item_id) FROM a b
				WHERE b.parent_id = a.parent_id AND b.item_id != a.item_id))
		ORDER BY a.kind = 'movie', a.parent_id, a.episode, a.id`, most)
	return db.Collect(rows, err, scanFile)
}

// Season lists the analyzable files of a season's episodes, one per
// episode, by episode.
func (r *Repo) Season(seasonID uid.ID) ([]*File, error) {
	rows, err := r.d.Query(`WITH a AS (`+analyzable+`)
		SELECT id, path, file_modified_at, duration_ms, audio, item_id, kind, parent_id, episode FROM (
			SELECT a.*, row_number() OVER (PARTITION BY a.item_id ORDER BY a.id) AS k FROM a WHERE a.kind = 'episode' AND a.parent_id = ?)
		WHERE k = 1 ORDER BY episode, id`, seasonID)
	return db.Collect(rows, err, scanFile)
}

// gone reports whether the file was deleted, as with its title, so an
// analysis of it has nothing to record.
func (r *Repo) gone(fileID uid.ID) bool {
	var n int
	return r.d.QueryRow(`SELECT count(*) FROM media_file WHERE id = ?`, fileID).Scan(&n) == nil && n == 0
}
