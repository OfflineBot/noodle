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
}

func New(db *sql.DB, files *filestore.Store) *Service {
	return &Service{db: db, files: files}
}

type Markdown struct {
	ModuleID int
	Area     string
	Kind     string
	Title    string
	// Filename overrides the name derived from the title, for the one file that
	// is expected under a fixed name.
	Filename    string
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

	name := in.Filename
	if name == "" {
		name = slug(title) + ".md"
	}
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

// SaveMarkdown overwrites the body of a markdown file and may rename it; a new
// title means a new file name, so the file under the old name is removed.
func (s *Service) SaveMarkdown(fileID int, title, body string) (int, error) {
	file, err := store.GetFile(s.db, fileID)
	if err != nil {
		return 0, err
	}
	if strings.TrimSpace(title) == "" {
		title = file.Title
	}
	// The file keeps the name it has. A new title renames what a reader sees,
	// not the file: renaming it would leave the old one behind, and the one
	// file every module is expected to have would lose its name on the first
	// edit.
	return s.WriteMarkdown(Markdown{
		ModuleID:    file.ModuleID,
		Area:        file.Area,
		Kind:        file.Kind,
		Title:       title,
		Filename:    file.Filename,
		BodyMD:      body,
		GeneratedBy: file.GeneratedBy,
		IsAI:        file.IsAI,
		SourceFiles: file.SourceFiles,
	})
}

// ExamInfo is the one file every module has: what is known about its exam.
// Agents read it first and keep it current, so it has to exist even when nobody
// has written a word in it yet.
const ExamInfo = "exam_information.md"

const examInfoTemplate = `# Exam information

- Format:
- Date:
- Allowed material:
- What the professor stressed:
`

// EnsureExamInfo writes that file for a module unless it is already there.
func (s *Service) EnsureExamInfo(moduleID int) error {
	path := s.files.RelPath(moduleID, areas.Own, ExamInfo)
	if _, err := store.FindFileByPath(s.db, path); err == nil {
		return nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	_, err := s.WriteMarkdown(Markdown{
		ModuleID:    moduleID,
		Area:        areas.Own,
		Kind:        areas.KindProfHints,
		Title:       "Exam information",
		Filename:    ExamInfo,
		BodyMD:      examInfoTemplate,
		GeneratedBy: "noodle",
	})
	return err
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

// FilePages is the text of single pages or slides of a stored file.
type FilePages struct {
	FileID   int
	Filename string
	Unit     string
	Total    int
	Text     string
}

// Pages reads the given pages or slides out of a file and keeps nothing: it is
// how a document too long to read in one piece is worked through, and the only
// way into one that is over the size limit.
func (s *Service) Pages(fileID int, spec, password string) (FilePages, error) {
	ranges, err := extract.ParseRanges(spec)
	if err != nil {
		return FilePages{}, err
	}
	file, err := store.GetFile(s.db, fileID)
	if err != nil {
		return FilePages{}, err
	}
	path, err := s.files.Path(file.RelPath)
	if err != nil {
		return FilePages{}, err
	}
	pages, err := extract.Pages(path, file.Mime, file.Filename, password, ranges)
	if err != nil {
		return FilePages{}, fmt.Errorf("%s: %w", file.Filename, err)
	}
	if pages.Text == "" {
		return FilePages{}, fmt.Errorf("%s has %d %ss, and %s is not among them",
			file.Filename, pages.Total, pages.Unit, spec)
	}
	return FilePages{FileID: file.ID, Filename: file.Filename, Unit: pages.Unit,
		Total: pages.Total, Text: pages.Text}, nil
}

// ExtractText pulls the text out of a file on request and keeps it as a
// markdown file in the ai area, derived from that file: originals stay
// untouched, and the text becomes part of the structure instead of a hidden
// row. Pictures go through OCR, everything else through its extractor. The
// password opens an encrypted pdf and is empty for every other file; it is
// never stored, only handed to the extractor.
func (s *Service) ExtractText(fileID int, generatedBy, password string) (int, string, error) {
	file, err := store.GetFile(s.db, fileID)
	if err != nil {
		return 0, "", err
	}
	path, err := s.files.Path(file.RelPath)
	if err != nil {
		return 0, "", err
	}

	var result extract.Result
	if extract.IsImage(file.Mime, file.Filename) {
		result, err = extract.OCR(path)
	} else {
		result, err = extract.Text(path, file.Mime, file.Filename, password)
	}
	if err != nil {
		return 0, "", fmt.Errorf("extract %s: %w", file.Filename, err)
	}
	if strings.TrimSpace(result.Text) == "" {
		return 0, "", fmt.Errorf("no text found in %s", file.Filename)
	}
	if generatedBy == "" {
		generatedBy = "user"
	}

	title := file.Title
	if title == "" {
		title = file.Filename
	}
	newID, err := s.WriteMarkdown(Markdown{
		ModuleID:    file.ModuleID,
		Area:        areas.AI,
		Kind:        "extract",
		Title:       title + " (text)",
		BodyMD:      result.Text,
		GeneratedBy: generatedBy,
		IsAI:        true,
		SourceFiles: []int{fileID},
	})
	if err != nil {
		return 0, "", err
	}
	return newID, result.Text, nil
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
	moduleID, err := store.CreateManualModule(s.db, name, shortname, semester)
	if err != nil {
		return 0, err
	}
	return moduleID, s.EnsureExamInfo(moduleID)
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
