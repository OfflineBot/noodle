-- The user can move a module out of the way into the collapsed area under the
-- course tiles; it stays complete and keeps syncing.
ALTER TABLE modules ADD COLUMN archived INTEGER NOT NULL DEFAULT 0;
