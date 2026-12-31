package item

import (
	"github.com/rabbitears-media/server/server/internal/db"
	"github.com/rabbitears-media/server/server/internal/uid"
)

// SetKeywords replaces a movie's or show's TMDB keyword ids. Keywords
// already stored are left untouched, so replicas fetch nothing.
func (r *Repo) SetKeywords(itemID uid.ID, ids []int64) error {
	return db.InTx(r.d, func(tx db.DBTX) error {
		rows, err := tx.Query(`SELECT keyword_id FROM item_keyword WHERE item_id = ?`, itemID)
		stored, err := db.Collect(rows, err, db.Column[int64])
		if err != nil {
			return err
		}
		have, want, changed := map[int64]bool{}, map[int64]bool{}, false
		for _, id := range stored {
			have[id] = true
		}
		for _, id := range ids {
			want[id] = true
			if have[id] {
				continue
			}
			have[id], changed = true, true
			if _, err := tx.Exec(`INSERT INTO item_keyword (item_id, keyword_id) VALUES (?, ?)`, itemID, id); err != nil {
				return db.Wrap(err)
			}
		}
		for _, id := range stored {
			if want[id] {
				continue
			}
			changed = true
			if _, err := tx.Exec(`DELETE FROM item_keyword WHERE item_id = ? AND keyword_id = ?`, itemID, id); err != nil {
				return db.Wrap(err)
			}
		}
		if !changed {
			return nil
		}
		return RefreshShown(tx, itemID)
	})
}

// OccasionMembersOf selects the ids of the members of the occasion bound
// at p: movies and shows carrying any of its keywords while the metadata
// settings use remote data, or added by hand, less those removed by hand.
func OccasionMembersOf(p string) string {
	return `SELECT om.id FROM item om WHERE om.kind IN ('movie','show')
		AND om.id NOT IN (SELECT ox.item_id FROM occasion_exclusion ox WHERE ox.occasion_id = ` + p + `)
		AND (om.id IN (SELECT oa.item_id FROM occasion_item oa WHERE oa.occasion_id = ` + p + `)
			OR om.id IN (SELECT ik.item_id FROM shown_keyword ik JOIN occasion_keyword ok ON ok.keyword_id = ik.keyword_id
				WHERE ok.occasion_id = ` + p + `))`
}
