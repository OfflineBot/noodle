-- What the application logged, so the settings page can show what happened
-- without access to the container logs.
CREATE TABLE logs (
    id      INTEGER PRIMARY KEY AUTOINCREMENT,
    at      TEXT NOT NULL DEFAULT (datetime('now')),
    level   TEXT NOT NULL,
    message TEXT NOT NULL,
    detail  TEXT NOT NULL DEFAULT ''
);
