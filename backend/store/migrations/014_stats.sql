-- A little bookkeeping, so one can see what is being used: how often each MCP
-- tool was called, and how many people looked at the site on a day.
CREATE TABLE tool_calls (
    tool    TEXT PRIMARY KEY,
    calls   INTEGER NOT NULL DEFAULT 0,
    last_at TEXT NOT NULL DEFAULT (datetime('now'))
);

-- visitor is a hash of the address with the token as its salt, never the
-- address itself: enough to tell two visitors apart, not enough to name one.
CREATE TABLE visits (
    day     TEXT NOT NULL,
    visitor TEXT NOT NULL,
    hits    INTEGER NOT NULL DEFAULT 0,
    last_at TEXT NOT NULL DEFAULT (datetime('now')),
    PRIMARY KEY (day, visitor)
);
