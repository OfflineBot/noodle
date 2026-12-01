package store

import (
	"database/sql"
	"fmt"
	"strings"
)

type SearchHit struct {
	ModuleID int    `json:"module_id"`
	Area     string `json:"area"`
	FileID   int    `json:"file_id"`
	Filename string `json:"filename"`
	Snippet  string `json:"snippet"`
	Big      bool   `json:"big,omitempty"`
}

// Search runs a full text search over the text of all files, originals and
// prepared ones alike. moduleID 0 searches all modules.
func Search(db *sql.DB, query string, moduleID, limit int) ([]SearchHit, error) {
	match := ftsQuery(query)
	if match == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 25
	}

	// The join also keeps rows of deleted files out of the result.
	sqlText := `SELECT i.module_id, i.area, i.ref_id, i.title,
			snippet(search_index, 1, '', '', ' … ', 12),
			(` + bigFile + ` > 0 AND f.size > ` + bigFile + `)
		FROM search_index i JOIN files f ON f.id = i.ref_id
		WHERE search_index MATCH ?`
	args := []any{match}
	if moduleID != 0 {
		sqlText += ` AND i.module_id = ?`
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
		if err := rows.Scan(&h.ModuleID, &h.Area, &h.FileID, &h.Filename, &h.Snippet, &h.Big); err != nil {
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
