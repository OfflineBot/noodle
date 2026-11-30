package store

import (
	"database/sql"
	"errors"
	"fmt"
)

type Content struct {
	ID          int    `json:"id"`
	ModuleID    int    `json:"module_id"`
	Area        string `json:"area"`
	Kind        string `json:"kind"`
	Title       string `json:"title"`
	BodyMD      string `json:"body_md"`
	Version     int    `json:"version"`
	IsAI        bool   `json:"is_ai"`
	GeneratedBy string `json:"generated_by"`
	FileID      *int   `json:"file_id"`
	SourceFiles []int  `json:"source_files"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

const contentColumns = `c.id, c.module_id, c.area, c.kind, c.title, c.body_md, c.version,
	c.is_ai, c.generated_by, c.file_id, c.created_at, c.updated_at`

func scanContent(row interface{ Scan(...any) error }) (Content, error) {
	var c Content
	err := row.Scan(&c.ID, &c.ModuleID, &c.Area, &c.Kind, &c.Title, &c.BodyMD, &c.Version,
		&c.IsAI, &c.GeneratedBy, &c.FileID, &c.CreatedAt, &c.UpdatedAt)
	return c, err
}

func ListContents(db *sql.DB, moduleID int, area string) ([]Content, error) {
	where, args := `c.module_id = ?`, []any{moduleID}
	if area != "" {
		where += ` AND c.area = ?`
		args = append(args, area)
	}
	rows, err := db.Query(`SELECT `+contentColumns+` FROM contents c WHERE `+where+
		` ORDER BY c.kind, c.updated_at DESC`, args...)
	if err != nil {
		return nil, fmt.Errorf("list contents: %w", err)
	}
	defer rows.Close()

	var contents []Content
	for rows.Next() {
		c, err := scanContent(rows)
		if err != nil {
			return nil, fmt.Errorf("scan content: %w", err)
		}
		contents = append(contents, c)
	}
	return contents, rows.Err()
}

func GetContent(db *sql.DB, id int) (Content, error) {
	c, err := scanContent(db.QueryRow(`SELECT `+contentColumns+` FROM contents c WHERE c.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	if err != nil {
		return c, fmt.Errorf("get content %d: %w", id, err)
	}
	c.SourceFiles, err = contentSources(db, id)
	return c, err
}

func contentSources(db *sql.DB, contentID int) ([]int, error) {
	rows, err := db.Query(`SELECT file_id FROM content_sources WHERE content_id = ? ORDER BY file_id`, contentID)
	if err != nil {
		return nil, fmt.Errorf("list content sources: %w", err)
	}
	defer rows.Close()

	var ids []int
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan content source: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func CreateContent(db *sql.DB, c Content) (int, error) {
	res, err := db.Exec(`INSERT INTO contents
		(module_id, area, kind, title, body_md, is_ai, generated_by, file_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ModuleID, c.Area, c.Kind, c.Title, c.BodyMD, c.IsAI, c.GeneratedBy, c.FileID)
	if err != nil {
		return 0, fmt.Errorf("create content %q: %w", c.Title, err)
	}
	id64, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	id := int(id64)
	if err := setContentSources(db, id, c.SourceFiles); err != nil {
		return 0, err
	}
	return id, nil
}

// UpdateContent overwrites a prepared content and counts up its version.
func UpdateContent(db *sql.DB, id int, title, bodyMD, generatedBy string, sourceFiles []int) error {
	res, err := db.Exec(`UPDATE contents SET title = ?, body_md = ?, generated_by = ?,
		version = version + 1, updated_at = datetime('now') WHERE id = ?`,
		title, bodyMD, generatedBy, id)
	if err != nil {
		return fmt.Errorf("update content %d: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if sourceFiles == nil {
		return nil
	}
	return setContentSources(db, id, sourceFiles)
}

func setContentSources(db *sql.DB, contentID int, fileIDs []int) error {
	if _, err := db.Exec(`DELETE FROM content_sources WHERE content_id = ?`, contentID); err != nil {
		return fmt.Errorf("clear content sources %d: %w", contentID, err)
	}
	for _, fileID := range fileIDs {
		if _, err := db.Exec(`INSERT OR IGNORE INTO content_sources (content_id, file_id) VALUES (?, ?)`,
			contentID, fileID); err != nil {
			return fmt.Errorf("link content %d to file %d: %w", contentID, fileID, err)
		}
	}
	return nil
}

func DeleteContent(db *sql.DB, id int) error {
	res, err := db.Exec(`DELETE FROM contents WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete content %d: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteGeneratedContents drops the contents derived from a file, used when an
// original disappears from Moodle or is prepared again.
func DeleteGeneratedContents(db *sql.DB, fileID int) error {
	_, err := db.Exec(`DELETE FROM contents WHERE id IN
		(SELECT content_id FROM content_sources WHERE file_id = ?)`, fileID)
	if err != nil {
		return fmt.Errorf("delete contents of file %d: %w", fileID, err)
	}
	return nil
}
