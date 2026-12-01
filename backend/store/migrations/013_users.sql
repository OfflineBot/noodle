-- A handful of people share one instance: each has a username and one markdown
-- document of their own, for what counts for them and not for everyone. No
-- password - the token and the website password guard writing, as everywhere.
CREATE TABLE users (
    username   TEXT PRIMARY KEY COLLATE NOCASE,
    markdown   TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    updated_at TEXT NOT NULL DEFAULT (datetime('now'))
);
