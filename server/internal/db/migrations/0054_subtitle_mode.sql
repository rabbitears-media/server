-- When each profile's players show subtitles: always, only for speech in
-- another language than the viewer's, or never.

ALTER TABLE account ADD COLUMN subtitle_mode TEXT NOT NULL DEFAULT 'foreign' CHECK (subtitle_mode IN ('always', 'foreign', 'never'));
