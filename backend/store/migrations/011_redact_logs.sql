-- The Moodle library names the account it logs in with, and the log is readable
-- over the API and over MCP; entries written before it was redacted go blank.
UPDATE logs SET detail = '' WHERE detail LIKE '%user=%' OR detail LIKE '%username=%'
    OR detail LIKE '%email=%' OR detail LIKE '%token=%';
