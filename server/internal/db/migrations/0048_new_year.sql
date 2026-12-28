-- New Year's Day and New Year's Eve become one default occasion, New Year,
-- in season from December 26 to January 2: New Year's Day's row, with New
-- Year's Eve's colors, the keywords of both and 25 of their phrases. Items
-- added to or removed from either by hand carry over, and one added to
-- either stays added.
--
-- Only a server holding both defaults as it was given them is changed: one
-- whose admin edited, renamed or deleted either, or named an occasion New
-- Year, keeps what it has.

CREATE TEMP TABLE new_year AS SELECT 1 AS merging
  WHERE (SELECT COUNT(*) FROM occasion WHERE created_at = 0 AND modified_at = 0
      AND ((id = x'00000000000070009000000000000005' AND name = 'New Year''s Day')
        OR (id = x'00000000000070009000000000000010' AND name = 'New Year''s Eve'))) = 2
    AND NOT EXISTS (SELECT 1 FROM occasion WHERE name = 'New Year');

-- In the order the occasion's row shows them.
CREATE TEMP TABLE new_year_phrase (phrase TEXT NOT NULL);
INSERT INTO new_year_phrase VALUES
  ('Happy New Year'),
  ('Ring in the New Year'),
  ('Cheers to a New Year'),
  ('Out With the Old'),
  ('Confetti and Credits'),
  ('New Year, New Movies'),
  ('Bubbles and Blockbusters'),
  ('Here''s to the Year Ahead'),
  ('Party Hats and Popcorn'),
  ('Auld Lang Syne In'),
  ('Pop the Corn, Pop the Cork'),
  ('A Brand New Year'),
  ('Streamers and Screens'),
  ('New Year, Cozy Couch'),
  ('Raise a Glass to Movies'),
  ('Resolution: More Movies'),
  ('Fizz and Features'),
  ('Cue the New Year'),
  ('Stay In and Celebrate'),
  ('New Year Watchlist'),
  ('Party in Your Pajamas'),
  ('A Toast to Tomorrow'),
  ('Clink and Click Play'),
  ('Fresh Starts and Popcorn'),
  ('Sparkle and Shine');

UPDATE occasion SET name = 'New Year', days_before = 6, days_after = 1, color1 = '#141B3C', color2 = '#E6CF96', color3 = '#C0C6CF'
  WHERE id = x'00000000000070009000000000000005' AND EXISTS (SELECT 1 FROM new_year);

INSERT OR IGNORE INTO occasion_keyword (occasion_id, keyword_id)
  SELECT x'00000000000070009000000000000005', keyword_id FROM occasion_keyword
  WHERE occasion_id = x'00000000000070009000000000000010' AND EXISTS (SELECT 1 FROM new_year);
INSERT OR IGNORE INTO occasion_item (occasion_id, item_id)
  SELECT x'00000000000070009000000000000005', item_id FROM occasion_item
  WHERE occasion_id = x'00000000000070009000000000000010' AND EXISTS (SELECT 1 FROM new_year);
INSERT OR IGNORE INTO occasion_exclusion (occasion_id, item_id)
  SELECT x'00000000000070009000000000000005', item_id FROM occasion_exclusion
  WHERE occasion_id = x'00000000000070009000000000000010' AND EXISTS (SELECT 1 FROM new_year);
DELETE FROM occasion_exclusion
  WHERE occasion_id = x'00000000000070009000000000000005' AND EXISTS (SELECT 1 FROM new_year)
    AND item_id IN (SELECT item_id FROM occasion_item WHERE occasion_id = x'00000000000070009000000000000005');

DELETE FROM occasion_phrase WHERE occasion_id = x'00000000000070009000000000000005' AND EXISTS (SELECT 1 FROM new_year);
INSERT INTO occasion_phrase (occasion_id, phrase)
  SELECT x'00000000000070009000000000000005', phrase FROM new_year_phrase WHERE EXISTS (SELECT 1 FROM new_year) ORDER BY rowid;

DELETE FROM occasion WHERE id = x'00000000000070009000000000000010' AND EXISTS (SELECT 1 FROM new_year);

DROP TABLE new_year_phrase;
DROP TABLE new_year;
