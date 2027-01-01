-- shown_credit held the id of every credit, or of none, to say whether the
-- metadata settings use remote data, which server_info says. A replica has
-- a view of its name instead (internal/replica), which no tombstone may
-- reach.
DELETE FROM sync_tombstone WHERE tbl = 'shown_credit';
DROP TABLE shown_credit;
