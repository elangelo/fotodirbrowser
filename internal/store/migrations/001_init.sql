CREATE TABLE folders (
  id         INTEGER PRIMARY KEY,
  parent_id  INTEGER REFERENCES folders(id),
  path       TEXT NOT NULL UNIQUE,          -- '/', '/2020', '/2020/2020-01-01'
  name       TEXT NOT NULL,
  mtime      INTEGER NOT NULL,              -- directory mtime at last reconcile
  hidden     INTEGER NOT NULL DEFAULT 0,
  missing_since INTEGER                     -- directory gone from disk; removed by the next full reconcile
);

CREATE TABLE media (
  id            INTEGER PRIMARY KEY,
  folder_id     INTEGER NOT NULL REFERENCES folders(id),
  name          TEXT NOT NULL,
  kind          TEXT NOT NULL CHECK (kind IN ('image','video')),
  size          INTEGER NOT NULL,
  mtime         INTEGER NOT NULL,
  fingerprint   TEXT NOT NULL,              -- sha256(first 64 KiB ‖ last 64 KiB), matched together with size
  width         INTEGER,                    -- display size, orientation applied
  height        INTEGER,
  orientation   INTEGER,                    -- EXIF 1–8
  taken_at      INTEGER,                    -- wall-clock seconds; DateTimeOriginal / creation_time, else mtime
  duration      REAL,                       -- video only
  camera        TEXT,                       -- "Make Model"
  meta          TEXT,                       -- JSON: remaining EXIF / ffprobe fields for the info panel
  favorite      INTEGER NOT NULL DEFAULT 0,
  hidden        INTEGER NOT NULL DEFAULT 0, -- soft delete
  missing_since INTEGER,                    -- file gone from disk, not yet resolved
  UNIQUE (folder_id, name)
);
CREATE INDEX media_taken ON media(taken_at);
CREATE INDEX media_fav   ON media(taken_at) WHERE favorite = 1;
CREATE INDEX media_fp    ON media(size, fingerprint);

CREATE TABLE tags        (id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE COLLATE NOCASE);
CREATE TABLE media_tags  (media_id  INTEGER REFERENCES media(id)   ON DELETE CASCADE,
                          tag_id    INTEGER REFERENCES tags(id)    ON DELETE CASCADE,
                          PRIMARY KEY (media_id, tag_id));
CREATE TABLE folder_tags (folder_id INTEGER REFERENCES folders(id) ON DELETE CASCADE,
                          tag_id    INTEGER REFERENCES tags(id)    ON DELETE CASCADE,
                          PRIMARY KEY (folder_id, tag_id));

-- audit log (legacy `logs` collection)
CREATE TABLE events (id INTEGER PRIMARY KEY, at INTEGER NOT NULL, op TEXT NOT NULL,
                     path TEXT NOT NULL, detail TEXT);

CREATE VIRTUAL TABLE search USING fts5(
  kind UNINDEXED, ref UNINDEXED,            -- 'folder' | 'media', row id
  name, path, tags, camera,
  tokenize = 'unicode61 remove_diacritics 2'
);

INSERT INTO folders (path, name, mtime) VALUES ('/', '', 0);