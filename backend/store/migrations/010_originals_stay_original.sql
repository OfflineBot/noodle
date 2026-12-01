-- Originals are kept as they came from Moodle and are not extracted any more:
-- the text an agent needs is pulled on request and lands in the ai area.
DELETE FROM extractions WHERE file_id IN (SELECT id FROM files WHERE area = 'original');
