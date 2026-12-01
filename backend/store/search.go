package store

import (
	"database/sql"
	"fmt"
	"strings"
)

// Match says why a hit is a hit, because the two reasons are worth telling
// apart: a name is what someone types when looking for a file they know, text
// is what they type when looking for something they half remember.
const (
	MatchName = "name"
	MatchText = "text"
)

type SearchHit struct {
	ModuleID int    `json:"module_id"`
	Module   string `json:"module"`
	Area     string `json:"area"`
	FileID   int    `json:"file_id"`
	Filename string `json:"filename"`
	Title    string `json:"title,omitempty"`
	Match    string `json:"match"`
	Snippet  string `json:"snippet,omitempty"`
	Big      bool   `json:"big"`
}

// Search looks for what was typed in the names of the files, their titles and
// the name of their course, and in the text of everything that has text. Names
// come first: a file nobody has extracted yet has no text, and a name is what
// one usually remembers. moduleID 0 searches all modules.
func Search(db *sql.DB, query string, moduleID, limit int) ([]SearchHit, error) {
	terms := strings.Fields(query)
	if len(terms) == 0 {
		return nil, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 25
	}

	hits, err := byName(db, terms, moduleID, limit)
	if err != nil {
		return nil, err
	}
	seen := make(map[int]bool, len(hits))
	for _, h := range hits {
		seen[h.FileID] = true
	}
	if len(hits) >= limit {
		return hits, nil
	}

	text, err := byText(db, query, moduleID, limit)
	if err != nil {
		return nil, err
	}
	for _, h := range text {
		if seen[h.FileID] || len(hits) >= limit {
			continue
		}
		hits = append(hits, h)
	}
	return hits, nil
}

// byName matches every term against the file name, its title or the course,
// so "kosten klausur" finds what carries both somewhere in those three.
func byName(db *sql.DB, terms []string, moduleID, limit int) ([]SearchHit, error) {
	where := []string{}
	args := []any{}
	for _, term := range terms {
		where = append(where, `(f.filename LIKE ? ESCAPE '\' OR f.title LIKE ? ESCAPE '\'
			OR m.name LIKE ? ESCAPE '\')`)
		like := "%" + escapeLike(term) + "%"
		args = append(args, like, like, like)
	}
	if moduleID != 0 {
		where = append(where, `f.module_id = ?`)
		args = append(args, moduleID)
	}
	args = append(args, limit)

	rows, err := db.Query(`SELECT f.module_id, m.name, f.area, f.id, f.filename, f.title,
			(`+bigFile+` > 0 AND f.size > `+bigFile+`)
		FROM files f JOIN modules m ON m.id = f.module_id
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY m.active DESC, length(f.filename), f.filename LIMIT ?`, args...)
	if err != nil {
		return nil, fmt.Errorf("search names: %w", err)
	}
	defer rows.Close()

	var hits []SearchHit
	for rows.Next() {
		h := SearchHit{Match: MatchName}
		if err := rows.Scan(&h.ModuleID, &h.Module, &h.Area, &h.FileID, &h.Filename,
			&h.Title, &h.Big); err != nil {
			return nil, fmt.Errorf("scan name hit: %w", err)
		}
		hits = append(hits, h)
	}
	return hits, rows.Err()
}

// byText is the full text search over what has text at all.
func byText(db *sql.DB, query string, moduleID, limit int) ([]SearchHit, error) {
	match := ftsQuery(query)
	if match == "" {
		return nil, nil
	}

	// The join also keeps rows of deleted files out of the result.
	sqlText := `SELECT i.module_id, m.name, i.area, i.ref_id, f.filename, f.title,
			snippet(search_index, 1, '', '', ' … ', 12),
			(` + bigFile + ` > 0 AND f.size > ` + bigFile + `)
		FROM search_index i
		JOIN files f ON f.id = i.ref_id
		JOIN modules m ON m.id = f.module_id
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
		h := SearchHit{Match: MatchText}
		if err := rows.Scan(&h.ModuleID, &h.Module, &h.Area, &h.FileID, &h.Filename,
			&h.Title, &h.Snippet, &h.Big); err != nil {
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

// escapeLike keeps a typed % or _ from matching everything.
func escapeLike(term string) string {
	term = strings.ReplaceAll(term, `\`, `\\`)
	term = strings.ReplaceAll(term, "%", `\%`)
	return strings.ReplaceAll(term, "_", `\_`)
}
