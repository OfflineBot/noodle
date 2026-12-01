-- Archiving is gone: Moodle pulls everything and a file is only marked as big,
-- so an agent knows what it is about to read.
DROP INDEX files_archived;
ALTER TABLE files DROP COLUMN archived;
ALTER TABLE files DROP COLUMN archived_reason;

-- The limit lives in the settings table, where the file queries read it from.
INSERT OR IGNORE INTO settings (key, value) VALUES ('max_file_mb', '50');
