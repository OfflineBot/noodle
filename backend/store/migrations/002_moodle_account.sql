-- One row holds the Moodle connection. The password is stored encrypted and is
-- never read back out of the application; only the email is readable.
CREATE TABLE moodle_account (
    id           INTEGER PRIMARY KEY CHECK (id = 1),
    base_url     TEXT NOT NULL,
    email        TEXT NOT NULL,
    password_enc TEXT NOT NULL,
    token        TEXT NOT NULL DEFAULT '',
    last_error   TEXT NOT NULL DEFAULT '',
    updated_at   TEXT NOT NULL DEFAULT (datetime('now'))
);
