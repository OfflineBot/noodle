// Package content writes the files of the writable module areas: markdown files
// the user or an agent creates, and uploads. The original area is written by the
// sync only.
package content

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/OfflineBot/noodle/backend/service/areas"
	"github.com/OfflineBot/noodle/backend/service/extract"
	"github.com/OfflineBot/noodle/backend/service/filestore"
	"github.com/OfflineBot/noodle/backend/store"
)

type Service struct {
	db    *sql.DB
	files *filestore.Store
	// fetch downloads an original whose bytes are not on disk yet; the sync
	// service provides it.
	fetch func(fileID int) error
}

func New(db *sql.DB, files *filestore.Store) *Service {
	return &Service{db: db, files: files}
}

func (s *Service) SetFetcher(fetch func(fileID int) error) { s.fetch = fetch }

type Markdown struct {
	ModuleID    int
	Area        string
	Kind        string
	Title       string
	BodyMD      string
	GeneratedBy string
	IsAI        bool
	SourceFiles []int
}

// WriteMarkdown stores a markdown file in an area. A file of the same title is
// overwritten and its version counts up.
func (s *Service) WriteMarkdown(in Markdown) (int, error) {
	area, err := s.check(in.ModuleID, in.Area, in.Kind)
	if err != nil {
		return 0, err
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return 0, fmt.Errorf("title must not be empty")
	}

	name := slug(title) + ".md"
	saved, err := s.files.Save(in.ModuleID, area.Key(), name, strings.NewReader(in.BodyMD))
	if err != nil {
		return 0, err
	}

	row := store.File{
		ModuleID:    in.ModuleID,
		Source:      "own",
		Area:        area.Key(),
		Kind:        in.Kind,
		Filename:    name,
		RelPath:     saved.RelPath,
		Mime:        "text/markdown",
		DocType:     "markdown",
		Size:        saved.Size,
		SHA256:      saved.SHA256,
		Title:       title,
		IsAI:        in.IsAI,
		GeneratedBy: in.GeneratedBy,
		SourceFiles: in.SourceFiles,
	}

	fileID := 0
	existing, err := store.FindFileByPath(s.db, saved.RelPath)
	switch {
	case err == nil:
		fileID = existing.ID
		if err := store.UpdateAreaFile(s.db, fileID, row); err != nil {
			return 0, err
		}
	case errors.Is(err, store.ErrNotFound):
		fileID, err = store.InsertFile(s.db, row)
		if err != nil {
			return 0, err
		}
	default:
		return 0, err
	}

	if err := store.SetExtraction(s.db, fileID, in.BodyMD, "markdown"); err != nil {
		return 0, err
	}
	return fileID, nil
}

// Upload stores a file in a writable area and extracts its text.
func (s *Service) Upload(moduleID int, areaKey, kind, filename, mime string, r io.Reader) (int, error) {
	area, err := s.check(moduleID, areaKey, kind)
	if err != nil {
		return 0, err
	}
	if !area.AllowsFiles() {
		return 0, fmt.Errorf("area %q does not take uploads", area.Key())
	}

	saved, err := s.files.Save(moduleID, area.Key(), filename, r)
	if err != nil {
		return 0, err
	}
	row := store.File{
		ModuleID:    moduleID,
		Source:      "own",
		Area:        area.Key(),
		Kind:        kind,
		Filename:    filename,
		RelPath:     saved.RelPath,
		Mime:        mime,
		DocType:     docType(mime, filename),
		Size:        saved.Size,
		SHA256:      saved.SHA256,
		Title:       filename,
		GeneratedBy: "user",
	}

	fileID := 0
	existing, err := store.FindFileByPath(s.db, saved.RelPath)
	switch {
	case err == nil:
		fileID = existing.ID
		if err := store.UpdateAreaFile(s.db, fileID, row); err != nil {
			return 0, err
		}
	case errors.Is(err, store.ErrNotFound):
		fileID, err = store.InsertFile(s.db, row)
		if err != nil {
			s.files.Remove(saved.RelPath)
			return 0, err
		}
	default:
		return 0, err
	}

	if path, err := s.files.Path(saved.RelPath); err == nil {
		extract.Store(s.db, fileID, path, mime, filename)
	}
	return fileID, nil
}

// Delete removes a file of a writable area; originals belong to the sync.
func (s *Service) Delete(fileID int) error {
	file, err := store.GetFile(s.db, fileID)
	if err != nil {
		return err
	}
	if _, err := areas.Writable(file.Area); err != nil {
		return err
	}
	if err := s.files.Remove(file.RelPath); err != nil {
		return err
	}
	return store.DeleteFile(s.db, fileID)
}

// SetArchived marks a file as not worth spending agent context on, or brings it
// back. The file keeps its content and its text, so the user can still open and
// search it on purpose; it only drops out of the listings, the plain search and
// everything MCP hands an agent by itself.
func (s *Service) SetArchived(fileID int, archived bool, reason string) error {
	file, err := store.GetFile(s.db, fileID)
	if err != nil {
		return err
	}
	if archived {
		if reason == "" {
			reason = "marked by hand"
		}
		return store.SetArchived(s.db, fileID, true, reason)
	}

	if err := store.SetArchived(s.db, fileID, false, ""); err != nil {
		return err
	}
	// Originals of an earlier release were archived without being downloaded.
	if !file.Stored() {
		if s.fetch == nil {
			return fmt.Errorf("file %d has no content yet and cannot be fetched", fileID)
		}
		return s.fetch(fileID)
	}
	if !file.HasText {
		if path, err := s.files.Path(file.RelPath); err == nil {
			extract.Store(s.db, fileID, path, file.Mime, file.Filename)
		}
	}
	return nil
}

// UpdateMeta changes the title and kind of a file of a writable area.
func (s *Service) UpdateMeta(fileID int, title, kind string) error {
	file, err := store.GetFile(s.db, fileID)
	if err != nil {
		return err
	}
	area, err := areas.Writable(file.Area)
	if err != nil {
		return err
	}
	if kind == "" {
		kind = file.Kind
	}
	if err := areas.ValidKind(area, kind); err != nil {
		return err
	}
	if strings.TrimSpace(title) == "" {
		title = file.Title
	}
	return store.UpdateFileMeta(s.db, fileID, title, kind)
}

// CreateModule adds a module by hand, for a subject without a Moodle course.
func (s *Service) CreateModule(name, shortname, semester string) (int, error) {
	if strings.TrimSpace(name) == "" {
		return 0, fmt.Errorf("name must not be empty")
	}
	return store.CreateManualModule(s.db, name, shortname, semester)
}

// DeleteModule removes a module with all its files. A Moodle course that still
// exists comes back with the next sync, which is how a module left over from a
// course one is no longer enrolled in gets cleared out.
func (s *Service) DeleteModule(moduleID int) error {
	if _, err := store.GetModule(s.db, moduleID); err != nil {
		return err
	}
	if err := store.DeleteModule(s.db, moduleID); err != nil {
		return err
	}
	return s.files.RemoveModule(moduleID)
}

// Body returns the text of a file, for the markdown editor.
func (s *Service) Body(fileID int) (string, error) {
	file, err := store.GetFile(s.db, fileID)
	if err != nil {
		return "", err
	}
	handle, err := s.files.Open(file.RelPath)
	if err != nil {
		return "", err
	}
	defer handle.Close()

	raw, err := io.ReadAll(handle)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", file.Filename, err)
	}
	return string(raw), nil
}

func (s *Service) check(moduleID int, areaKey, kind string) (areas.Area, error) {
	area, err := areas.Writable(areaKey)
	if err != nil {
		return nil, err
	}
	if err := areas.ValidKind(area, kind); err != nil {
		return nil, err
	}
	if _, err := store.GetModule(s.db, moduleID); err != nil {
		return nil, err
	}
	return area, nil
}

// slug turns a title into a file name that survives any file system.
func slug(title string) string {
	lowered := strings.ToLower(strings.TrimSpace(title))
	mapped := strings.Map(func(r rune) rune {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			return r
		case r == '-' || r == '_':
			return r
		default:
			return '-'
		}
	}, lowered)
	trimmed := strings.Trim(collapse(mapped), "-")
	if trimmed == "" {
		return "untitled"
	}
	return trimmed
}

func collapse(value string) string {
	for strings.Contains(value, "--") {
		value = strings.ReplaceAll(value, "--", "-")
	}
	return value
}

func docType(mime, filename string) string {
	name := strings.ToLower(filepath.Ext(filename))
	switch {
	case strings.Contains(mime, "pdf") || name == ".pdf":
		return "pdf"
	case strings.HasPrefix(mime, "image/"):
		return "image"
	case name == ".md" || mime == "text/markdown":
		return "markdown"
	case strings.HasPrefix(mime, "text/"):
		return "text"
	default:
		return "other"
	}
}
