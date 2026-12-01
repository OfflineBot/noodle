package store

import (
	"database/sql"
	"fmt"
)

// keepLogs is how many entries are kept; older ones are dropped on write.
const keepLogs = 500

type LogEntry struct {
	ID      int    `json:"id"`
	At      string `json:"at"`
	Level   string `json:"level"`
	Message string `json:"message"`
	Detail  string `json:"detail,omitempty"`
}

// AddLog stores one entry. Callers must not log an error from here, which would
// run in circles.
func AddLog(db *sql.DB, level, message, detail string) error {
	res, err := db.Exec(`INSERT INTO logs (level, message, detail) VALUES (?, ?, ?)`,
		level, message, detail)
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err != nil || id%50 != 0 {
		return nil
	}
	_, err = db.Exec(`DELETE FROM logs WHERE id <= ?`, id-keepLogs)
	return err
}

// ListLogs returns the newest entries first.
func ListLogs(db *sql.DB, limit int) ([]LogEntry, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := db.Query(`SELECT id, at, level, message, detail FROM logs
		ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("list logs: %w", err)
	}
	defer rows.Close()

	var entries []LogEntry
	for rows.Next() {
		var e LogEntry
		if err := rows.Scan(&e.ID, &e.At, &e.Level, &e.Message, &e.Detail); err != nil {
			return nil, fmt.Errorf("scan log: %w", err)
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}
