-- Moodle says whether a course is still running (no end date, or one in the
-- future). A course that has ended keeps its material but is marked as past.
ALTER TABLE modules ADD COLUMN active INTEGER NOT NULL DEFAULT 1;
