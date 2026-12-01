-- The unique index over moodle_url exists to keep one downloaded file per URL.
-- The text of a course page is not downloaded - it stands on the page - so it
-- has no URL, and every course's would collide with every other's.
DROP INDEX files_moodle_url;
CREATE UNIQUE INDEX files_moodle_url ON files(moodle_url)
    WHERE source = 'moodle' AND moodle_url != '';
