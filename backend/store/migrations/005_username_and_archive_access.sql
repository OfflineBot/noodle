-- Moodle logs in with a username, not an email address.
ALTER TABLE moodle_account RENAME COLUMN email TO username;

-- The example data of the removed mock source: its files carry a URL no real
-- Moodle hands out, so the modules it created can be identified exactly.
DELETE FROM extractions WHERE file_id IN
    (SELECT id FROM files WHERE moodle_url LIKE 'https://moodle.example/mock/%');
DELETE FROM modules WHERE id IN
    (SELECT module_id FROM files WHERE moodle_url LIKE 'https://moodle.example/mock/%');

-- Cascaded deletes do not fire the index triggers, so rows of long gone files
-- can still sit in the index.
DELETE FROM search_index WHERE ref_id NOT IN (SELECT file_id FROM extractions);
