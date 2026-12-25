-- Intros and credits players may skip (media_segment), which the Skip
-- segments task finds while the server's skip_segments setting is on, and
-- each profile's choice of what its players do in them.

ALTER TABLE server_info ADD COLUMN skip_segments INTEGER NOT NULL DEFAULT 0 CHECK (skip_segments IN (0, 1));
ALTER TABLE account ADD COLUMN intro_skip TEXT NOT NULL DEFAULT 'button' CHECK (intro_skip IN ('button', 'auto', 'off'));
ALTER TABLE account ADD COLUMN credits_skip TEXT NOT NULL DEFAULT 'button' CHECK (credits_skip IN ('button', 'auto', 'off'));

CREATE TABLE media_segment (
  id BLOB NOT NULL PRIMARY KEY,
  media_file_id BLOB NOT NULL REFERENCES media_file(id) ON DELETE CASCADE,
  kind TEXT NOT NULL CHECK (kind IN ('intro', 'credits')),
  start_ms INTEGER NOT NULL CHECK (start_ms >= 0),
  end_ms INTEGER NOT NULL CHECK (end_ms > start_ms),
  source TEXT NOT NULL CHECK (source IN ('audio', 'chapter')),
  created_at INTEGER NOT NULL,
  modified_at INTEGER NOT NULL,
  sync_version INTEGER NOT NULL DEFAULT 0,
  UNIQUE (media_file_id, kind)
);
CREATE INDEX media_segment_sync ON media_segment(sync_version);

-- A file the task analyzed as it was at its modification time
-- source_modified_at, against compared other episodes of its season. A
-- failed analysis has its row, failed set, and no segments. Analyzing
-- again replaces both.
CREATE TABLE segment_analysis (
  media_file_id BLOB NOT NULL PRIMARY KEY REFERENCES media_file(id) ON DELETE CASCADE,
  source_modified_at INTEGER NOT NULL,
  compared INTEGER NOT NULL CHECK (compared >= 0),
  failed INTEGER NOT NULL CHECK (failed IN (0, 1)),
  analyzed_at INTEGER NOT NULL
);
