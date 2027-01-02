-- A profile's run of a show: the episode it is at, and that episode's index
-- seq in the show's play order, to continue from once the episode is gone;
-- started_at begins the run. Unlike a playlist's or a collection's, the row
-- is moved on when the episode is played to the end, so a replica reads
-- where the run is from it alone. A complete run has no episode and a seq
-- past every order, so no episode added later reopens it.
CREATE TABLE show_progress (
  account_id BLOB NOT NULL REFERENCES account(id) ON DELETE CASCADE,
  show_id BLOB NOT NULL REFERENCES item(id) ON DELETE CASCADE,
  item_id BLOB REFERENCES item(id) ON DELETE SET NULL,
  seq INTEGER NOT NULL CHECK (seq >= 0),
  started_at INTEGER NOT NULL,
  changed_at INTEGER NOT NULL,
  sync_version INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (account_id, show_id)
);
CREATE INDEX show_progress_show ON show_progress(show_id);
CREATE INDEX show_progress_item ON show_progress(item_id);
CREATE INDEX show_progress_sync ON show_progress(sync_version);
