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
	Title          string `json:"title"`
	Version        int    `json:"version"`
	IsAI           bool   `json:"is_ai"`
	GeneratedBy    string `json:"generated_by"`
	HasText        bool   `json:"has_text"`
	Archived       bool   `json:"archived"`
	ArchivedReason string `json:"archived_reason,omitempty"`
	SourceFiles    []int  `json:"source_files,omitempty"`
}

// Stored reports whether the bytes of this file are on disk; an archived
// original that was never downloaded has a reserved path and no file.
func (f File) Stored() bool { return f.RelPath != "" && f.SHA256 != "" }

const fileColumns = `f.id, f.module_id, f.source, f.area, f.kind, f.filename, f.rel_path, f.mime,
	f.doc_type, f.size, f.sha256, f.moodle_url, f.moodle_modified,
	f.title, f.version, f.is_ai, f.generated_by,
	EXISTS (SELECT 1 FROM extractions e WHERE e.file_id = f.id), f.archived, f.archived_reason`

func scanFile(row interface{ Scan(...any) error }) (File, error) {
	var f File
	err := row.Scan(&f.ID, &f.ModuleID, &f.Source, &f.Area, &f.Kind, &f.Filename, &f.RelPath,
		&f.Mime, &f.DocType, &f.Size, &f.SHA256, &f.MoodleURL, &f.MoodleModified,
		&f.Title, &f.Version, &f.IsAI, &f.GeneratedBy, &f.HasText, &f.Archived, &f.ArchivedReason)
	return f, err
}

func queryFiles(db *sql.DB, where string, args ...any) ([]File, error) {
	rows, err := db.Query(`SELECT `+fileColumns+` FROM files f WHERE `+where+
		` ORDER BY f.area, f.kind, f.filename`, args...)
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

// ListFiles returns the active files of a module, or of one area.
func ListFiles(db *sql.DB, moduleID int, area string) ([]File, error) {
	if area == "" {
		return queryFiles(db, `f.module_id = ? AND f.archived = 0`, moduleID)
	}
	return queryFiles(db, `f.module_id = ? AND f.area = ? AND f.archived = 0`, moduleID, area)
}

// ListArchivedFiles returns the files that are kept but not used.
func ListArchivedFiles(db *sql.DB, moduleID int, area string) ([]File, error) {
	if area == "" {
		return queryFiles(db, `f.module_id = ? AND f.archived = 1`, moduleID)
	}
	return queryFiles(db, `f.module_id = ? AND f.area = ? AND f.archived = 1`, moduleID, area)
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
	f.SourceFiles, err = FileSources(db, id)
	return f, err
}

func InsertFile(db *sql.DB, f File) (int, error) {
	res, err := db.Exec(`INSERT INTO files
		(module_id, source, area, kind, filename, rel_path, mime, doc_type, size, sha256,
		 moodle_url, moodle_modified, title, is_ai, generated_by, archived, archived_reason)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		f.ModuleID, f.Source, f.Area, f.Kind, f.Filename, f.RelPath, f.Mime, f.DocType,
		f.Size, f.SHA256, f.MoodleURL, f.MoodleModified, f.Title, f.IsAI, f.GeneratedBy,
		f.Archived, f.ArchivedReason)
	if err != nil {
		return 0, fmt.Errorf("insert file %q: %w", f.Filename, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if err := SetFileSources(db, int(id), f.SourceFiles); err != nil {
		return 0, err
	}
	return int(id), nil
}

// FindFileByPath looks a file up by its stored path, which is unique.
func FindFileByPath(db *sql.DB, relPath string) (File, error) {
	f, err := scanFile(db.QueryRow(`SELECT `+fileColumns+` FROM files f WHERE f.rel_path = ?`, relPath))
	if errors.Is(err, sql.ErrNoRows) {
		return f, ErrNotFound
	}
	if err != nil {
		return f, fmt.Errorf("find file %q: %w", relPath, err)
	}
	return f, nil
}

// UpdateAreaFile overwrites a file of a writable area and counts up its version.
func UpdateAreaFile(db *sql.DB, id int, f File) error {
	_, err := db.Exec(`UPDATE files SET filename = ?, mime = ?, doc_type = ?, size = ?, sha256 = ?,
		title = ?, kind = ?, is_ai = ?, generated_by = ?, version = version + 1,
		updated_at = datetime('now'), last_seen_at = datetime('now') WHERE id = ?`,
		f.Filename, f.Mime, f.DocType, f.Size, f.SHA256, f.Title, f.Kind, f.IsAI, f.GeneratedBy, id)
	if err != nil {
		return fmt.Errorf("update file %d: %w", id, err)
	}
	return SetFileSources(db, id, f.SourceFiles)
}

func SetFileSources(db *sql.DB, fileID int, sourceIDs []int) error {
	if sourceIDs == nil {
		return nil
	}
	if _, err := db.Exec(`DELETE FROM file_sources WHERE file_id = ?`, fileID); err != nil {
		return fmt.Errorf("clear sources of file %d: %w", fileID, err)
	}
	for _, sourceID := range sourceIDs {
		if _, err := db.Exec(`INSERT OR IGNORE INTO file_sources (file_id, source_file_id) VALUES (?, ?)`,
			fileID, sourceID); err != nil {
			return fmt.Errorf("link file %d to source %d: %w", fileID, sourceID, err)
		}
	}
	return nil
}

func FileSources(db *sql.DB, fileID int) ([]int, error) {
	rows, err := db.Query(`SELECT source_file_id FROM file_sources WHERE file_id = ? ORDER BY source_file_id`, fileID)
	if err != nil {
		return nil, fmt.Errorf("list sources of file %d: %w", fileID, err)
	}
	defer rows.Close()

	var ids []int
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan file source: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// DeleteDerivedFiles drops the files derived from an original, used when that
// original changes or disappears.
func DeleteDerivedFiles(db *sql.DB, sourceFileID int) ([]string, error) {
	rows, err := db.Query(`SELECT f.rel_path FROM files f
		JOIN file_sources s ON s.file_id = f.id
		WHERE s.source_file_id = ? AND f.id != ?`, sourceFileID, sourceFileID)
	if err != nil {
		return nil, fmt.Errorf("list derived files of %d: %w", sourceFileID, err)
	}
	defer rows.Close()

	var paths []string
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return nil, fmt.Errorf("scan derived file: %w", err)
		}
		paths = append(paths, path)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if _, err := db.Exec(`DELETE FROM files WHERE id IN
		(SELECT file_id FROM file_sources WHERE source_file_id = ?) AND id != ?`,
		sourceFileID, sourceFileID); err != nil {
		return nil, fmt.Errorf("delete derived files of %d: %w", sourceFileID, err)
	}
	return paths, nil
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

// SetArchived marks a file as not used, or brings it back.
func SetArchived(db *sql.DB, id int, archived bool, reason string) error {
	if !archived {
		reason = ""
	}
	res, err := db.Exec(`UPDATE files SET archived = ?, archived_reason = ?,
		updated_at = datetime('now') WHERE id = ?`, archived, reason, id)
	if err != nil {
		return fmt.Errorf("archive file %d: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetFileBytes records the file after it was downloaded on demand.
func SetFileBytes(db *sql.DB, id int, relPath, sha string, size int64) error {
	_, err := db.Exec(`UPDATE files SET rel_path = ?, sha256 = ?, size = ?,
		updated_at = datetime('now') WHERE id = ?`, relPath, sha, size, id)
	if err != nil {
		return fmt.Errorf("store bytes of file %d: %w", id, err)
	}
	return nil
}

// UpdateFileMeta changes what the user or an agent may edit on a file.
func UpdateFileMeta(db *sql.DB, id int, title, kind string) error {
	res, err := db.Exec(`UPDATE files SET title = ?, kind = ?, updated_at = datetime('now')
		WHERE id = ?`, title, kind, id)
	if err != nil {
		return fmt.Errorf("update file %d: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func DeleteExtraction(db *sql.DB, fileID int) error {
	if _, err := db.Exec(`DELETE FROM extractions WHERE file_id = ?`, fileID); err != nil {
		return fmt.Errorf("delete extraction of file %d: %w", fileID, err)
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
