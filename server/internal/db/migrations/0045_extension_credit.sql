-- The third-party works an extension credits in its manifest, in order.
CREATE TABLE extension_credit (
  extension_id BLOB NOT NULL REFERENCES extension(id) ON DELETE CASCADE,
  position INTEGER NOT NULL,
  name TEXT NOT NULL,
  url TEXT NOT NULL,
  license TEXT NOT NULL,
  notice TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (extension_id, position)
);
