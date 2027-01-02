-- external_path is the subtitle file beside the video that the track is,
-- NULL for a stream of the video.
ALTER TABLE track ADD COLUMN external_path TEXT;
