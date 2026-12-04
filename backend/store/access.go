package store

import (
	"database/sql"
	"errors"
	"time"
)

// accessKey holds when the MCP access runs out. An agent has to unlock the
// instance with the website password before any tool answers, and the time it
// was opened until lives in the settings: a restart does not forget it, and the
// website can show it and close it again.
const accessKey = "mcp_open_until"

// MCPOpenUntil is when the unlock runs out. A zero time means locked.
func MCPOpenUntil(db *sql.DB) (time.Time, error) {
	value, err := GetSetting(db, accessKey)
	if errors.Is(err, ErrNotFound) || value == "" {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	until, err := time.Parse(time.RFC3339, value)
	if err != nil {
		// A value nobody can read is as good as locked.
		return time.Time{}, nil
	}
	return until, nil
}

// SetMCPOpenUntil opens the access until the given time; the zero time locks it.
func SetMCPOpenUntil(db *sql.DB, until time.Time) error {
	if until.IsZero() {
		return SetSetting(db, accessKey, "")
	}
	return SetSetting(db, accessKey, until.UTC().Format(time.RFC3339))
}
