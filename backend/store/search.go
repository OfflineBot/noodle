package store

import (
	"database/sql"
	"fmt"
	"strings"
)

type SearchHit struct {
	ModuleID int    `json:"module_id"`
	Area     string `json:"area"`
	RefKind  string `json:"ref_kind"` // "file" or "content"
	RefID    int    `json:"ref_id"`
	Title    string `json:"title"`
	Snippet  string `json:"snippet"`
}

// Search runs a full text search over extracted file text and prepared contents.
// moduleID 0 searches all modules.
func Search(db *sql.DB, query string, moduleID, limit int) ([]SearchHit, error) {
	match := ftsQuery(query)
	if match == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 25
	}

	sqlText := `SELECT module_id, area, ref_kind, ref_id, title,
			snippet(search_index, 1, '', '', ' … ', 12)
		FROM search_index WHERE search_index MATCH ?`
	args := []any{match}
	if moduleID != 0 {
		sqlText += ` AND module_id = ?`
		args = append(args, moduleID)
	}
	sqlText += ` ORDER BY rank LIMIT ?`
	args = append(args, limit)

	rows, err := db.Query(sqlText, args...)
	if err != nil {
		return nil, fmt.Errorf("search %q: %w", query, err)
	}
	defer rows.Close()

	var hits []SearchHit
	for rows.Next() {
		var h SearchHit
		if err := rows.Scan(&h.ModuleID, &h.Area, &h.RefKind, &h.RefID, &h.Title, &h.Snippet); err != nil {
			return nil, fmt.Errorf("scan search hit: %w", err)
		}
		hits = append(hits, h)
	}
	return hits, rows.Err()
}

// ftsQuery quotes every term so user input cannot break the FTS5 syntax.
func ftsQuery(query string) string {
	fields := strings.Fields(query)
	terms := make([]string, 0, len(fields))
	for _, f := range fields {
		f = strings.ReplaceAll(f, `"`, "")
		if f != "" {
			terms = append(terms, `"`+f+`"`)
		}
	}
	return strings.Join(terms, " ")
}
