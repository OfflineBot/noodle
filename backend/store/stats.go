package store

import (
	"database/sql"
	"fmt"
	"time"
)

type ToolCall struct {
	Tool   string `json:"tool"`
	Calls  int    `json:"calls"`
	LastAt string `json:"last_at"`
}

type VisitDay struct {
	Day      string `json:"day"`
	Visitors int    `json:"visitors"`
	Hits     int    `json:"hits"`
}

// CountToolCall notes that an MCP tool was called. A failed write must stay
// silent: this is bookkeeping, not the request.
func CountToolCall(db *sql.DB, tool string) {
	db.Exec(`INSERT INTO tool_calls (tool, calls) VALUES (?, 1)
		ON CONFLICT (tool) DO UPDATE SET
			calls = calls + 1,
			last_at = datetime('now')`, tool)
}

func ToolCalls(db *sql.DB) ([]ToolCall, error) {
	rows, err := db.Query(`SELECT tool, calls, last_at FROM tool_calls ORDER BY calls DESC, tool`)
	if err != nil {
		return nil, fmt.Errorf("tool calls: %w", err)
	}
	defer rows.Close()

	var out []ToolCall
	for rows.Next() {
		var t ToolCall
		if err := rows.Scan(&t.Tool, &t.Calls, &t.LastAt); err != nil {
			return nil, fmt.Errorf("scan tool call: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// CountVisit notes one request of one visitor on one day.
func CountVisit(db *sql.DB, visitor string) {
	db.Exec(`INSERT INTO visits (day, visitor, hits) VALUES (date('now'), ?, 1)
		ON CONFLICT (day, visitor) DO UPDATE SET
			hits = hits + 1,
			last_at = datetime('now')`, visitor)
}

// VisitDays reports the last days, newest first.
func VisitDays(db *sql.DB, days int) ([]VisitDay, error) {
	if days <= 0 || days > 90 {
		days = 14
	}
	rows, err := db.Query(`SELECT day, count(*), sum(hits) FROM visits
		GROUP BY day ORDER BY day DESC LIMIT ?`, days)
	if err != nil {
		return nil, fmt.Errorf("visits: %w", err)
	}
	defer rows.Close()

	var out []VisitDay
	for rows.Next() {
		var d VisitDay
		if err := rows.Scan(&d.Day, &d.Visitors, &d.Hits); err != nil {
			return nil, fmt.Errorf("scan visit day: %w", err)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// Visitors counts everyone who ever came and every request they made. The
// visitor is a hash of the address, so the same person on the same day counts
// once; across days they count again, which is why "visitors" is days-with-a-
// visitor, not people.
func Visitors(db *sql.DB) (visitors, hits int, err error) {
	row := db.QueryRow(`SELECT count(DISTINCT visitor), coalesce(sum(hits), 0) FROM visits`)
	if err := row.Scan(&visitors, &hits); err != nil {
		return 0, 0, fmt.Errorf("visitors: %w", err)
	}
	return visitors, hits, nil
}

// StatsSince is the first day anything was counted, so a number has a period.
func StatsSince(db *sql.DB) string {
	var day sql.NullString
	db.QueryRow(`SELECT min(day) FROM visits`).Scan(&day)
	if day.Valid && day.String != "" {
		return day.String + " 00:00:00"
	}
	return time.Now().UTC().Format(time.DateTime)
}
