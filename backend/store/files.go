package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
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
	// Big marks a file above the size limit, as a warning for whoever is about
	// to read it; it follows the setting, nothing is stored on the row.
	Big         bool  `json:"big"`
	SourceFiles []int `json:"source_files,omitempty"`
}

// Stored reports whether the bytes of this file are on disk.
func (f File) Stored() bool { return f.RelPath != "" && f.SHA256 != "" }

// bigFile is the size limit from the settings table, in bytes; 0 turns the mark
// off and a missing row means the default of 50 MB.
const bigFile = `(COALESCE((SELECT CAST(value AS INTEGER) FROM settings WHERE key = 'max_file_mb'), 50) * 1048576)`

const fileColumns = `f.id, f.module_id, f.source, f.area, f.kind, f.filename, f.rel_path, f.mime,
	f.doc_type, f.size, f.sha256, f.moodle_url, f.moodle_modified,
	f.title, f.version, f.is_ai, f.generated_by,
	EXISTS (SELECT 1 FROM extractions e WHERE e.file_id = f.id),
	(` + bigFile + ` > 0 AND f.size > ` + bigFile + `)`

func scanFile(row interface{ Scan(...any) error }) (File, error) {
	var f File
	err := row.Scan(&f.ID, &f.ModuleID, &f.Source, &f.Area, &f.Kind, &f.Filename, &f.RelPath,
		&f.Mime, &f.DocType, &f.Size, &f.SHA256, &f.MoodleURL, &f.MoodleModified,
		&f.Title, &f.Version, &f.IsAI, &f.GeneratedBy, &f.HasText, &f.Big)
	return f, err
}

func queryFiles(db *sql.DB, where string, args ...any) ([]File, error) {
	rows, err := db.Query(`SELECT `+fileColumns+` FROM files f WHERE `+where+
		` ORDER BY f.module_id, f.area, f.kind, f.filename`, args...)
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

// ListFiles returns the files of a module, or of one area.
// FileFilter narrows a listing. A zero field means every value of it, so the
// zero filter lists every file there is.
type FileFilter struct {
	ModuleID int
	Area     string
	Kind     string
}

// FindFiles lists the files a filter describes, across modules when it names
// none: "every exam information" or "every old exam" is one question, not one
// per course.
func FindFiles(db *sql.DB, f FileFilter) ([]File, error) {
	where := []string{"1 = 1"}
	args := []any{}
	if f.ModuleID != 0 {
		where = append(where, "f.module_id = ?")
		args = append(args, f.ModuleID)
	}
	if f.Area != "" {
		where = append(where, "f.area = ?")
		args = append(args, f.Area)
	}
	if f.Kind != "" {
		where = append(where, "f.kind = ?")
		args = append(args, f.Kind)
	}
	return queryFiles(db, strings.Join(where, " AND "), args...)
}

func ListFiles(db *sql.DB, moduleID int, area string) ([]File, error) {
	return FindFiles(db, FileFilter{ModuleID: moduleID, Area: area})
}

func ListMoodleFiles(db *sql.DB, moduleID int) ([]File, error) {
	return queryFiles(db, `f.module_id = ? AND f.source = 'moodle'`, moduleID)
}

// UpdateFileType corrects the document type of a file whose content is
// unchanged, for the ones an older version of the sync judged by a MIME type
// alone.
func UpdateFileType(db *sql.DB, id int, docType string) error {
	_, err := db.Exec(`UPDATE files SET doc_type = ? WHERE id = ?`, docType, id)
	if err != nil {
		return fmt.Errorf("update doc type of file %d: %w", id, err)
	}
	return nil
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
		 moodle_url, moodle_modified, title, is_ai, generated_by)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		f.ModuleID, f.Source, f.Area, f.Kind, f.Filename, f.RelPath, f.Mime, f.DocType,
		f.Size, f.SHA256, f.MoodleURL, f.MoodleModified, f.Title, f.IsAI, f.GeneratedBy)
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
	_, err := db.Exec(`UPDATE files SET filename = ?, title = ?, rel_path = ?, mime = ?,
		doc_type = ?, size = ?, sha256 = ?, moodle_modified = ?,
		updated_at = datetime('now'), last_seen_at = datetime('now')
		WHERE id = ?`,
		f.Filename, f.Title, f.RelPath, f.Mime, f.DocType, f.Size, f.SHA256, f.MoodleModified, id)
	if err != nil {
		return fmt.Errorf("replace file %d: %w", id, err)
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
