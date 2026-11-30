-- Every area holds files; markdown files take the place of the separate
-- content rows, so the contents tables and their index triggers go away.
DROP TRIGGER contents_index_insert;
DROP TRIGGER contents_index_update;
DROP TRIGGER contents_index_delete;
DELETE FROM search_index WHERE ref_kind = 'content';
DROP TABLE content_sources;
DROP TABLE contents;

ALTER TABLE files ADD COLUMN title TEXT NOT NULL DEFAULT '';
ALTER TABLE files ADD COLUMN version INTEGER NOT NULL DEFAULT 1;
ALTER TABLE files ADD COLUMN is_ai INTEGER NOT NULL DEFAULT 0;
ALTER TABLE files ADD COLUMN generated_by TEXT NOT NULL DEFAULT '';

-- Which originals a prepared file was derived from.
CREATE TABLE file_sources (
    file_id        INTEGER NOT NULL REFERENCES files(id) ON DELETE CASCADE,
    source_file_id INTEGER NOT NULL REFERENCES files(id) ON DELETE CASCADE,
    PRIMARY KEY (file_id, source_file_id)
);
