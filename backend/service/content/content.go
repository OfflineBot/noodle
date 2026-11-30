// Package content writes the prepared and the user's own areas of a module.
// The original area is written by the sync only.
package content

import (
	"database/sql"
	"fmt"
	"io"
	"strings"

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

type Input struct {
	ModuleID    int
	Area        string
	Kind        string
	Title       string
	BodyMD      string
	GeneratedBy string
	IsAI        bool
	SourceFiles []int
}

func (s *Service) Create(in Input) (int, error) {
	area, err := s.check(in.ModuleID, in.Area, in.Kind)
	if err != nil {
		return 0, err
	}
	if strings.TrimSpace(in.Title) == "" {
		return 0, fmt.Errorf("title must not be empty")
	}
	return store.CreateContent(s.db, store.Content{
		ModuleID:    in.ModuleID,
		Area:        area.Key(),
		Kind:        in.Kind,
		Title:       in.Title,
		BodyMD:      in.BodyMD,
		IsAI:        in.IsAI,
		GeneratedBy: in.GeneratedBy,
		SourceFiles: in.SourceFiles,
	})
}

func (s *Service) Update(id int, title, bodyMD, generatedBy string, sourceFiles []int) error {
	existing, err := store.GetContent(s.db, id)
	if err != nil {
		return err
	}
	if _, err := areas.Writable(existing.Area); err != nil {
		return err
	}
	if strings.TrimSpace(title) == "" {
		title = existing.Title
	}
	return store.UpdateContent(s.db, id, title, bodyMD, generatedBy, sourceFiles)
}

func (s *Service) Delete(id int) error {
	existing, err := store.GetContent(s.db, id)
	if err != nil {
		return err
	}
	if _, err := areas.Writable(existing.Area); err != nil {
		return err
	}
	return store.DeleteContent(s.db, id)
}

// Upload stores a file of the user's own areas and extracts its text.
func (s *Service) Upload(moduleID int, areaKey, kind, filename, mime string, r io.Reader) (int, error) {
	area, err := s.check(moduleID, areaKey, kind)
	if err != nil {
		return 0, err
	}
	if !area.AllowsFiles() {
		return 0, fmt.Errorf("area %q does not take files", area.Key())
	}

	saved, err := s.files.Save(moduleID, area.Key(), filename, r)
	if err != nil {
		return 0, err
	}
	fileID, err := store.InsertFile(s.db, store.File{
		ModuleID: moduleID,
		Source:   "own",
		Area:     area.Key(),
		Kind:     kind,
		Filename: filename,
		RelPath:  saved.RelPath,
		Mime:     mime,
		DocType:  docType(mime),
		Size:     saved.Size,
		SHA256:   saved.SHA256,
	})
	if err != nil {
		s.files.Remove(saved.RelPath)
		return 0, err
	}

	path, err := s.files.Path(saved.RelPath)
	if err == nil {
		extract.Store(s.db, fileID, path, mime, filename)
	}
	return fileID, nil
}

// DeleteFile removes an uploaded file of the user's own areas.
func (s *Service) DeleteFile(id int) error {
	file, err := store.GetFile(s.db, id)
	if err != nil {
		return err
	}
	if file.Source != "own" {
		return fmt.Errorf("file %d belongs to the sync", id)
	}
	if err := s.files.Remove(file.RelPath); err != nil {
		return err
	}
	return store.DeleteFile(s.db, id)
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

func docType(mime string) string {
	switch {
	case strings.Contains(mime, "pdf"):
		return "pdf"
	case strings.HasPrefix(mime, "image/"):
		return "image"
	case strings.HasPrefix(mime, "text/"):
		return "text"
	default:
		return "other"
	}
}
