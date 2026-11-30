package store

import (
	"database/sql"
	"errors"
	"fmt"
)

type File struct {
	ID             int    `json:"id"`
	ModuleID       int    `json:"module_id"`
	Source         string `json:"source"`
	Area           string `json:"area"`
	Kind           string `json:"kind"`
	Filename       string `json:"filename"`
	RelPath        string `json:"-"`
	Mime           string `json:"mime"`
	DocType        string `json:"doc_type"`
	Size           int64  `json:"size"`
	SHA256         string `json:"sha256"`
	MoodleURL      string `json:"moodle_url"`
	MoodleModified int64  `json:"moodle_modified"`
	HasText        bool   `json:"has_text"`
}

const fileColumns = `f.id, f.module_id, f.source, f.area, f.kind, f.filename, f.rel_path, f.mime,
	f.doc_type, f.size, f.sha256, f.moodle_url, f.moodle_modified,
	EXISTS (SELECT 1 FROM extractions e WHERE e.file_id = f.id)`

func scanFile(row interface{ Scan(...any) error }) (File, error) {
	var f File
	err := row.Scan(&f.ID, &f.ModuleID, &f.Source, &f.Area, &f.Kind, &f.Filename, &f.RelPath,
		&f.Mime, &f.DocType, &f.Size, &f.SHA256, &f.MoodleURL, &f.MoodleModified, &f.HasText)
	return f, err
}

func queryFiles(db *sql.DB, where string, args ...any) ([]File, error) {
	rows, err := db.Query(`SELECT `+fileColumns+` FROM files f WHERE `+where+` ORDER BY f.filename`, args...)
	if err != nil {
		return nil, fmt.Errorf("query files: %w", err)
	}
	defer rows.Close()

	var files []File
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return nil, fmt.Errorf("scan file: %w", err)
		}
		files = append(files, f)
	}
	return files, rows.Err()
}

func ListFiles(db *sql.DB, moduleID int, area string) ([]File, error) {
	if area == "" {
		return queryFiles(db, `f.module_id = ?`, moduleID)
	}
	return queryFiles(db, `f.module_id = ? AND f.area = ?`, moduleID, area)
}

func ListMoodleFiles(db *sql.DB, moduleID int) ([]File, error) {
	return queryFiles(db, `f.module_id = ? AND f.source = 'moodle'`, moduleID)
}

func GetFile(db *sql.DB, id int) (File, error) {
	f, err := scanFile(db.QueryRow(`SELECT `+fileColumns+` FROM files f WHERE f.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return f, ErrNotFound
	}
	if err != nil {
		return f, fmt.Errorf("get file %d: %w", id, err)
	}
	return f, nil
}

func InsertFile(db *sql.DB, f File) (int, error) {
	res, err := db.Exec(`INSERT INTO files
		(module_id, source, area, kind, filename, rel_path, mime, doc_type, size, sha256, moodle_url, moodle_modified)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		f.ModuleID, f.Source, f.Area, f.Kind, f.Filename, f.RelPath, f.Mime, f.DocType,
		f.Size, f.SHA256, f.MoodleURL, f.MoodleModified)
	if err != nil {
		return 0, fmt.Errorf("insert file %q: %w", f.Filename, err)
	}
	id, err := res.LastInsertId()
	return int(id), err
}

// ReplaceFile updates a changed original in place; the old version is not kept.
func ReplaceFile(db *sql.DB, id int, f File) error {
	_, err := db.Exec(`UPDATE files SET filename = ?, rel_path = ?, mime = ?, doc_type = ?,
		size = ?, sha256 = ?, moodle_modified = ?, updated_at = datetime('now'), last_seen_at = datetime('now')
		WHERE id = ?`,
		f.Filename, f.RelPath, f.Mime, f.DocType, f.Size, f.SHA256, f.MoodleModified, id)
	if err != nil {
		return fmt.Errorf("replace file %d: %w", id, err)
	}
	return nil
}

func TouchFile(db *sql.DB, id int) error {
	_, err := db.Exec(`UPDATE files SET last_seen_at = datetime('now') WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("touch file %d: %w", id, err)
	}
	return nil
}

func DeleteFile(db *sql.DB, id int) error {
	_, err := db.Exec(`DELETE FROM files WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete file %d: %w", id, err)
	}
	return nil
}

func SetExtraction(db *sql.DB, fileID int, text, extractor string) error {
	_, err := db.Exec(`INSERT INTO extractions (file_id, text, extractor)
		VALUES (?, ?, ?)
		ON CONFLICT (file_id) DO UPDATE SET
			text = excluded.text,
			extractor = excluded.extractor,
			extracted_at = datetime('now')`,
		fileID, text, extractor)
	if err != nil {
		return fmt.Errorf("store extraction for file %d: %w", fileID, err)
	}
	return nil
}

func GetExtraction(db *sql.DB, fileID int) (string, error) {
	var text string
	err := db.QueryRow(`SELECT text FROM extractions WHERE file_id = ?`, fileID).Scan(&text)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("get extraction for file %d: %w", fileID, err)
	}
	return text, nil
}
