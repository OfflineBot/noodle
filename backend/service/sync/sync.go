// Package sync pulls courses and files from Moodle into the local store.
package sync

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/OfflineBot/noodle/backend/service/areas"
	"github.com/OfflineBot/noodle/backend/service/extract"
	"github.com/OfflineBot/noodle/backend/service/filestore"
	"github.com/OfflineBot/noodle/backend/service/moodle"
	"github.com/OfflineBot/noodle/backend/store"
)

// ErrAlreadyRunning is returned when a sync is requested while one is running.
var ErrAlreadyRunning = errors.New("a sync is already running")

// readiness is implemented by sources that need to be set up first.
type readiness interface {
	Ready() error
}

// Ready reports whether a sync can run at all, so the scheduler does not record
// a failed run every interval while no Moodle connection exists.
func (s *Service) Ready() error {
	if source, ok := s.src.(readiness); ok {
		return source.Ready()
	}
	return nil
}

type Service struct {
	db    *sql.DB
	src   moodle.Source
	files *filestore.Store

	mu      sync.Mutex
	running bool
	step    string
	wake    chan struct{}
}

type Stats struct {
	Added    int
	Updated  int
	Deleted  int
	Archived int
}

func New(db *sql.DB, src moodle.Source, files *filestore.Store) *Service {
	return &Service{db: db, src: src, files: files, wake: make(chan struct{}, 1)}
}

func (s *Service) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// Step describes what the running sync is doing right now; Moodle takes its time
// and the frontend shows this while it waits.
func (s *Service) Step() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.step
}

func (s *Service) setStep(step string) {
	s.mu.Lock()
	s.step = step
	s.mu.Unlock()
}

// reserve makes this goroutine the one running sync, or reports that one runs.
func (s *Service) reserve() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return false
	}
	s.running = true
	s.step = "starting"
	return true
}

func (s *Service) release() {
	s.mu.Lock()
	s.running = false
	s.step = ""
	s.mu.Unlock()
}

// Start runs a sync in the background, so a long Moodle run does not block the
// request that triggered it.
func (s *Service) Start(trigger string) error {
	if !s.reserve() {
		return ErrAlreadyRunning
	}
	go func() {
		defer s.release()
		if _, err := s.run(trigger); err != nil {
			slog.Error("sync failed", "trigger", trigger, "err", err)
		}
	}()
	return nil
}

// Run performs one sync and waits for it; parallel runs are rejected.
func (s *Service) Run(trigger string) (Stats, error) {
	if !s.reserve() {
		return Stats{}, ErrAlreadyRunning
	}
	defer s.release()
	return s.run(trigger)
}

func (s *Service) run(trigger string) (Stats, error) {
	runID, err := store.StartSyncRun(s.db, trigger)
	if err != nil {
		return Stats{}, err
	}
	slog.Info("sync started", "run", runID, "trigger", trigger)

	stats, syncErr := s.sync()
	if err := store.FinishSyncRun(s.db, runID, stats.Added, stats.Updated, stats.Deleted, syncErr); err != nil {
		slog.Error("sync run not recorded", "run", runID, "err", err)
	}
	if syncErr != nil {
		slog.Error("sync failed", "run", runID, "err", syncErr)
		return stats, syncErr
	}
	slog.Info("sync finished", "run", runID, "added", stats.Added, "updated", stats.Updated, "deleted", stats.Deleted)
	return stats, nil
}

func (s *Service) sync() (Stats, error) {
	var stats Stats

	s.setStep("loading courses from Moodle")
	courses, err := s.src.Courses()
	if err != nil {
		return stats, fmt.Errorf("list courses: %w", err)
	}

	for i, course := range courses {
		s.setStep(fmt.Sprintf("course %d/%d: %s", i+1, len(courses), course.Name))
		moduleID, err := store.UpsertModule(s.db, course.ID, course.Name, course.Shortname, course.Semester)
		if err != nil {
			return stats, err
		}
		if err := s.syncModule(moduleID, course, &stats); err != nil {
			return stats, err
		}
	}
	return stats, nil
}

func (s *Service) syncModule(moduleID int, course moodle.Course, stats *Stats) error {
	remote, err := s.src.Files(course.ID)
	if err != nil {
		return fmt.Errorf("list files of course %d: %w", course.ID, err)
	}
	limit := int64(s.MaxFileMB()) * 1024 * 1024

	known, err := store.ListMoodleFiles(s.db, moduleID)
	if err != nil {
		return err
	}
	byURL := make(map[string]store.File, len(known))
	for _, f := range known {
		byURL[f.MoodleURL] = f
	}

	seen := make(map[int]bool, len(remote))
	for i, rf := range remote {
		s.setStep(fmt.Sprintf("%s: file %d/%d %s", course.Name, i+1, len(remote), rf.Name))
		existing, isKnown := byURL[rf.URL]
		if isKnown {
			seen[existing.ID] = true
			// An archived original is kept as a record and left alone until the
			// user activates it.
			if existing.Archived {
				if err := store.TouchFile(s.db, existing.ID); err != nil {
					return err
				}
				continue
			}
			// Moodle does not always report a timestamp; without one the file is
			// downloaded again and compared by hash.
			if rf.Modified != 0 && existing.MoodleModified == rf.Modified && existing.Stored() {
				if err := store.TouchFile(s.db, existing.ID); err != nil {
					return err
				}
				continue
			}
		}

		// A new original above the limit is recorded without being downloaded.
		if !isKnown && limit > 0 && rf.Size > limit {
			id, err := store.InsertFile(s.db, store.File{
				ModuleID:       moduleID,
				Source:         "moodle",
				Area:           areas.Original,
				Filename:       rf.Name,
				RelPath:        s.files.RelPath(moduleID, areas.Original, storedName(rf)),
				Mime:           rf.Mime,
				DocType:        moodle.DocType(rf.Mime),
				Size:           rf.Size,
				MoodleURL:      rf.URL,
				MoodleModified: rf.Modified,
				Archived:       true,
				ArchivedReason: fmt.Sprintf("larger than %d MB", s.MaxFileMB()),
			})
			if err != nil {
				return err
			}
			seen[id] = true
			stats.Archived++
			slog.Info("original archived", "module", moduleID, "file", rf.Name, "size", rf.Size)
			continue
		}

		saved, err := s.download(moduleID, rf)
		if err != nil {
			slog.Warn("file skipped", "module", moduleID, "file", rf.Name, "err", err)
			continue
		}

		row := store.File{
			ModuleID:       moduleID,
			Source:         "moodle",
			Area:           areas.Original,
			Filename:       rf.Name,
			RelPath:        saved.RelPath,
			Mime:           rf.Mime,
			DocType:        moodle.DocType(rf.Mime),
			Size:           saved.Size,
			SHA256:         saved.SHA256,
			MoodleURL:      rf.URL,
			MoodleModified: rf.Modified,
		}

		switch {
		case !isKnown:
			id, err := store.InsertFile(s.db, row)
			if err != nil {
				return err
			}
			seen[id] = true
			stats.Added++
			s.extract(id, saved.RelPath, rf.Mime, rf.Name)
		case existing.SHA256 == saved.SHA256 && existing.RelPath == saved.RelPath:
			// Only the Moodle timestamp moved; the content is unchanged.
			if err := store.ReplaceFile(s.db, existing.ID, row); err != nil {
				return err
			}
		default:
			if err := store.ReplaceFile(s.db, existing.ID, row); err != nil {
				return err
			}
			// An older version may sit under a different name.
			if existing.RelPath != "" && existing.RelPath != saved.RelPath {
				if err := s.files.Remove(existing.RelPath); err != nil {
					slog.Warn("old version not removed", "path", existing.RelPath, "err", err)
				}
			}
			if err := s.dropDerived(existing.ID); err != nil {
				return err
			}
			stats.Updated++
			s.extract(existing.ID, saved.RelPath, rf.Mime, rf.Name)
		}
	}

	for _, f := range known {
		if seen[f.ID] {
			continue
		}
		if err := s.dropDerived(f.ID); err != nil {
			return err
		}
		if err := s.files.Remove(f.RelPath); err != nil {
			slog.Warn("file not removed from disk", "path", f.RelPath, "err", err)
		}
		if err := store.DeleteFile(s.db, f.ID); err != nil {
			return err
		}
		stats.Deleted++
		slog.Info("original deleted", "module", moduleID, "file", f.Filename)
	}
	return nil
}

// dropDerived deletes the files that were prepared from an original, on disk and
// in the database, because the original they describe is gone or has changed.
func (s *Service) dropDerived(fileID int) error {
	paths, err := store.DeleteDerivedFiles(s.db, fileID)
	if err != nil {
		return err
	}
	for _, path := range paths {
		if err := s.files.Remove(path); err != nil {
			slog.Warn("derived file not removed from disk", "path", path, "err", err)
		}
	}
	return nil
}

func (s *Service) download(moduleID int, rf moodle.File) (filestore.Saved, error) {
	body, err := s.src.Download(rf)
	if err != nil {
		return filestore.Saved{}, fmt.Errorf("download %s: %w", rf.Name, err)
	}
	defer body.Close()
	return s.files.Save(moduleID, areas.Original, storedName(rf), body)
}

// storedName keeps two Moodle files of the same name apart on disk; the name the
// user sees stays the one from Moodle.
func storedName(rf moodle.File) string {
	sum := sha256.Sum256([]byte(rf.URL))
	return fmt.Sprintf("%x-%s", sum[:4], rf.Name)
}

// FetchFile downloads an original that was archived without its bytes, so an
// activated file is usable at once.
func (s *Service) FetchFile(fileID int) error {
	file, err := store.GetFile(s.db, fileID)
	if err != nil {
		return err
	}
	if file.Source != "moodle" || file.MoodleURL == "" {
		return fmt.Errorf("file %d has no Moodle origin to fetch from", fileID)
	}
	remote := moodle.File{Name: file.Filename, URL: file.MoodleURL, Mime: file.Mime, Size: file.Size}

	saved, err := s.download(file.ModuleID, remote)
	if err != nil {
		return err
	}
	if err := store.SetFileBytes(s.db, fileID, saved.RelPath, saved.SHA256, saved.Size); err != nil {
		return err
	}
	s.extract(fileID, saved.RelPath, file.Mime, file.Filename)
	slog.Info("original fetched on demand", "file", file.Filename, "size", saved.Size)
	return nil
}

// extract stores the searchable text of a file; unsupported types are skipped.
func (s *Service) extract(fileID int, relPath, mime, filename string) {
	path, err := s.files.Path(relPath)
	if err != nil {
		slog.Warn("extraction skipped", "file", filename, "err", err)
		return
	}
	extract.Store(s.db, fileID, path, mime, filename)
}
