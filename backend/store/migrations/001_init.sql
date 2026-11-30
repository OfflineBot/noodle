CREATE TABLE modules (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    course_id      INTEGER NOT NULL UNIQUE,
    name           TEXT    NOT NULL,
    shortname      TEXT    NOT NULL DEFAULT '',
    semester       TEXT    NOT NULL DEFAULT '',
    description_md TEXT    NOT NULL DEFAULT '',
    created_at     TEXT    NOT NULL DEFAULT (datetime('now')),
    updated_at     TEXT    NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE files (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    module_id       INTEGER NOT NULL REFERENCES modules(id) ON DELETE CASCADE,
    source          TEXT    NOT NULL CHECK (source IN ('moodle', 'own')),
    area            TEXT    NOT NULL,
    kind            TEXT    NOT NULL DEFAULT '',
    filename        TEXT    NOT NULL,
    rel_path        TEXT    NOT NULL UNIQUE,
    mime            TEXT    NOT NULL DEFAULT '',
    doc_type        TEXT    NOT NULL DEFAULT '',
    size            INTEGER NOT NULL DEFAULT 0,
    sha256          TEXT    NOT NULL,
    moodle_url      TEXT    NOT NULL DEFAULT '',
    moodle_modified INTEGER NOT NULL DEFAULT 0,
    created_at      TEXT    NOT NULL DEFAULT (datetime('now')),
    updated_at      TEXT    NOT NULL DEFAULT (datetime('now')),
    last_seen_at    TEXT    NOT NULL DEFAULT (datetime('now'))
);

CREATE INDEX files_module_area ON files(module_id, area);
CREATE UNIQUE INDEX files_moodle_url ON files(moodle_url) WHERE source = 'moodle';

-- Text pulled out of a file during preparation; the file itself stays untouched.
CREATE TABLE extractions (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    file_id      INTEGER NOT NULL UNIQUE REFERENCES files(id) ON DELETE CASCADE,
    text         TEXT    NOT NULL,
    extractor    TEXT    NOT NULL DEFAULT '',
    extracted_at TEXT    NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE contents (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    module_id    INTEGER NOT NULL REFERENCES modules(id) ON DELETE CASCADE,
    area         TEXT    NOT NULL,
    kind         TEXT    NOT NULL DEFAULT '',
    title        TEXT    NOT NULL,
    body_md      TEXT    NOT NULL DEFAULT '',
    version      INTEGER NOT NULL DEFAULT 1,
    is_ai        INTEGER NOT NULL DEFAULT 0,
    generated_by TEXT    NOT NULL DEFAULT '',
    file_id      INTEGER REFERENCES files(id) ON DELETE CASCADE,
    created_at   TEXT    NOT NULL DEFAULT (datetime('now')),
    updated_at   TEXT    NOT NULL DEFAULT (datetime('now'))
);

CREATE INDEX contents_module_area ON contents(module_id, area);

-- Which originals a prepared content was derived from.
CREATE TABLE content_sources (
    content_id INTEGER NOT NULL REFERENCES contents(id) ON DELETE CASCADE,
    file_id    INTEGER NOT NULL REFERENCES files(id) ON DELETE CASCADE,
    PRIMARY KEY (content_id, file_id)
);

CREATE TABLE sync_runs (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    trigger     TEXT    NOT NULL CHECK (trigger IN ('manual', 'scheduler')),
    status      TEXT    NOT NULL CHECK (status IN ('running', 'ok', 'error')),
    started_at  TEXT    NOT NULL DEFAULT (datetime('now')),
    finished_at TEXT,
    added       INTEGER NOT NULL DEFAULT 0,
    updated     INTEGER NOT NULL DEFAULT 0,
    deleted     INTEGER NOT NULL DEFAULT 0,
    message     TEXT    NOT NULL DEFAULT ''
);

CREATE TABLE settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

-- ref_kind is 'file' (extracted text) or 'content'; ref_id points into that table.
CREATE VIRTUAL TABLE search_index USING fts5(
    title,
    body,
    module_id UNINDEXED,
    area      UNINDEXED,
    ref_kind  UNINDEXED,
    ref_id    UNINDEXED,
    tokenize = 'unicode61'
);

-- The index is kept by triggers so cascaded deletes cannot leave stale rows.
CREATE TRIGGER contents_index_insert AFTER INSERT ON contents BEGIN
    INSERT INTO search_index (title, body, module_id, area, ref_kind, ref_id)
    VALUES (new.title, new.body_md, new.module_id, new.area, 'content', new.id);
END;

CREATE TRIGGER contents_index_update AFTER UPDATE ON contents BEGIN
    DELETE FROM search_index WHERE ref_kind = 'content' AND ref_id = old.id;
    INSERT INTO search_index (title, body, module_id, area, ref_kind, ref_id)
    VALUES (new.title, new.body_md, new.module_id, new.area, 'content', new.id);
END;

CREATE TRIGGER contents_index_delete AFTER DELETE ON contents BEGIN
    DELETE FROM search_index WHERE ref_kind = 'content' AND ref_id = old.id;
END;

CREATE TRIGGER extractions_index_insert AFTER INSERT ON extractions BEGIN
    INSERT INTO search_index (title, body, module_id, area, ref_kind, ref_id)
    SELECT f.filename, new.text, f.module_id, f.area, 'file', new.file_id
    FROM files f WHERE f.id = new.file_id;
END;

CREATE TRIGGER extractions_index_update AFTER UPDATE ON extractions BEGIN
    DELETE FROM search_index WHERE ref_kind = 'file' AND ref_id = old.file_id;
    INSERT INTO search_index (title, body, module_id, area, ref_kind, ref_id)
    SELECT f.filename, new.text, f.module_id, f.area, 'file', new.file_id
    FROM files f WHERE f.id = new.file_id;
END;

CREATE TRIGGER extractions_index_delete AFTER DELETE ON extractions BEGIN
    DELETE FROM search_index WHERE ref_kind = 'file' AND ref_id = old.file_id;
END;
