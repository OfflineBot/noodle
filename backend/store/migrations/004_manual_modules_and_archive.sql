-- Modules can be created by hand for a subject that has no Moodle course.
-- Manual modules carry a negative placeholder course id: course_id is unique and
-- not null, and Moodle never hands out negative ids.
ALTER TABLE modules ADD COLUMN source TEXT NOT NULL DEFAULT 'moodle';

-- Archived files are kept as a record but not used: no text extraction, so they
-- stay out of the search index and out of what agents read.
ALTER TABLE files ADD COLUMN archived INTEGER NOT NULL DEFAULT 0;
ALTER TABLE files ADD COLUMN archived_reason TEXT NOT NULL DEFAULT '';

CREATE INDEX files_archived ON files(module_id, archived);
