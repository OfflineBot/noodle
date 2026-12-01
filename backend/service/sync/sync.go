// Package sync pulls courses and files from Moodle into the local store. The
// files are stored exactly as they came - a pdf stays a pdf, a recording stays a
// recording - and nothing is extracted from them here; that happens on request,
// in the ai area.
package sync

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/OfflineBot/noodle/backend/service/areas"
	"github.com/OfflineBot/noodle/backend/service/extract"
	"github.com/OfflineBot/noodle/backend/service/filestore"
	"github.com/OfflineBot/noodle/backend/service/moodle"
	"github.com/OfflineBot/noodle/backend/store"
)

// ErrAlreadyRunning is returned when a sync is requested while one is running.
var ErrAlreadyRunning = errors.New("a sync is already running")

// ManualCooldown is how long a manual sync waits for the one before it.
const ManualCooldown = 5 * time.Minute

// ErrTooSoon says a manual run came right after another one.
var ErrTooSoon = errors.New("a sync just ran")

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
	// examInfo makes sure a module has its exam information file; the content
	// service provides it.
	examInfo func(moduleID int) error

	mu      sync.Mutex
	running bool
	step    string
	nextRun time.Time
	wake    chan struct{}
}

type Stats struct {
	Added   int
	Updated int
	Deleted int
}

func New(db *sql.DB, src moodle.Source, files *filestore.Store) *Service {
	return &Service{db: db, src: src, files: files, wake: make(chan struct{}, 1)}
}

// SetExamInfo hands the sync the one file every module is expected to have.
func (s *Service) SetExamInfo(ensure func(moduleID int) error) { s.examInfo = ensure }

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
	if err := s.allowed(trigger); err != nil {
		return err
	}
	if !s.reserve() {
		return ErrAlreadyRunning
	}
	go func() {
		defer s.release()
		// run reports the failure itself, here it would only be logged twice.
		s.run(trigger)
	}()
	return nil
}

// Run performs one sync and waits for it; parallel runs are rejected.
func (s *Service) Run(trigger string) (Stats, error) {
	if err := s.allowed(trigger); err != nil {
		return Stats{}, err
	}
	if !s.reserve() {
		return Stats{}, ErrAlreadyRunning
	}
	defer s.release()
	return s.run(trigger)
}

// allowed holds a manual run back when one just ran: the schedule keeps the
// data current anyway, and the button is for not waiting for the next turn, not
// for pressing it again. Anyone who reaches the API can press it, so the limit
// belongs here and not in the interface.
func (s *Service) allowed(trigger string) error {
	if trigger != "manual" {
		return nil
	}
	wait, err := s.cooldown()
	if err != nil {
		return err
	}
	if wait > 0 {
		return fmt.Errorf("%w, wait %d min", ErrTooSoon, int(wait.Minutes())+1)
	}
	return nil
}

// cooldown reports what is left of the wait after the last run.
func (s *Service) cooldown() (time.Duration, error) {
	run, ok, err := s.LastRun()
	if err != nil || !ok {
		return 0, err
	}
	started, err := time.Parse(time.DateTime, run.StartedAt)
	if err != nil {
		return 0, nil
	}
	since := time.Since(started.UTC())
	if since < ManualCooldown {
		return ManualCooldown - since, nil
	}
	return 0, nil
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
		// Only running courses are pulled. An ended one gets no module and no
		// downloads; a module it already has keeps its files and is marked past.
		if !course.Active {
			if err := store.MarkCourseEnded(s.db, course.ID); err != nil {
				return stats, err
			}
			continue
		}
		s.setStep(fmt.Sprintf("course %d/%d: %s", i+1, len(courses), course.Name))
		moduleID, err := store.UpsertModule(s.db, course.ID, course.Name, course.Shortname,
			course.Semester, course.Active)
		if err != nil {
			return stats, err
		}
		if err := s.syncModule(moduleID, course, &stats); err != nil {
			return stats, err
		}
	}
	// Every module carries the file about its exam, the ended courses included:
	// those are the ones whose old exams one studies. They never reach the loop
	// above, which pulls only what Moodle still runs.
	if s.examInfo != nil {
		modules, err := store.ListModules(s.db)
		if err != nil {
			return stats, err
		}
		for _, module := range modules {
			if err := s.examInfo(module.ID); err != nil {
				return stats, err
			}
		}
	}

	// Last, the stored files are judged again, the ones that just arrived
	// included: an older version read a type off a MIME type alone and left
	// text out of the index, and an ended course never reaches the loop above,
	// so nothing else would ever correct it. None of this touches Moodle - the
	// files are already here.
	if err := s.repair(); err != nil {
		return stats, err
	}
	return stats, nil
}

// CourseText is the file the text of the course page is kept in. It is written
// by the sync like any original, and unlike a pdf it is text already, so it is
// searchable the moment it arrives.
const CourseText = "moodle_text.md"

// syncCourseText keeps that file in step with the page: written when there is
// text, removed when there is none left. It returns the id it wrote, because
// the file stands in no Moodle file list and the clean-up below would take it
// for one that is gone.
func (s *Service) syncCourseText(moduleID int, course moodle.Course) (int, error) {
	text, err := s.src.CourseText(course.ID)
	if err != nil {
		return 0, fmt.Errorf("text of course %d: %w", course.ID, err)
	}
	path := s.files.RelPath(moduleID, areas.Original, CourseText)
	existing, err := store.FindFileByPath(s.db, path)
	found := err == nil
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return 0, err
	}

	if strings.TrimSpace(text) == "" {
		if !found {
			return 0, nil
		}
		if err := s.files.Remove(existing.RelPath); err != nil {
			slog.Warn("course text not removed", "path", existing.RelPath, "err", err)
		}
		return 0, store.DeleteFile(s.db, existing.ID)
	}

	body := "# " + course.Name + "\n\n" + text + "\n"
	saved, err := s.files.Save(moduleID, areas.Original, CourseText, strings.NewReader(body))
	if err != nil {
		return 0, err
	}
	row := store.File{
		ModuleID: moduleID,
		Source:   "moodle",
		Area:     areas.Original,
		Filename: CourseText,
		Title:    "Text on the Moodle page",
		RelPath:  saved.RelPath,
		Mime:     "text/markdown",
		DocType:  "markdown",
		Size:     saved.Size,
		SHA256:   saved.SHA256,
	}
	fileID := 0
	if found {
		fileID = existing.ID
		if err := store.ReplaceFile(s.db, fileID, row); err != nil {
			return 0, err
		}
	} else if fileID, err = store.InsertFile(s.db, row); err != nil {
		return 0, err
	}
	return fileID, store.SetExtraction(s.db, fileID, body, "markdown")
}

// maxIndexed caps what is read straight into the search index. A text file is
// small; a saved web page can be large, and a book's worth of markup helps
// nobody find anything.
const maxIndexed = 2 << 20

// indexText keeps a file searchable the moment it arrives, for the types that
// are text already: a .txt, a markdown file, the html of a Moodle page. The
// file itself stays exactly as Moodle handed it over - this only reads it. A
// pdf, a recording or a slide deck is left alone until someone asks for it with
// extract_text, which is what keeps a sync from turning into an hour of
// conversion.
func (s *Service) indexText(file store.File) {
	switch file.DocType {
	case "text", "markdown", "html":
	default:
		return
	}
	if file.Size > maxIndexed {
		return
	}
	path, err := s.files.Path(file.RelPath)
	if err != nil {
		slog.Warn("text not indexed", "file", file.Filename, "err", err)
		return
	}
	// The extractor picks by MIME type, and the files that need this most are
	// the ones Moodle sent without one; what the type says is what counts here.
	mime := file.Mime
	switch file.DocType {
	case "html":
		mime = "text/html"
	case "markdown":
		mime = "text/markdown"
	case "text":
		mime = "text/plain"
	}
	extract.Store(s.db, file.ID, path, mime, file.Filename)
}

// repair goes over the files that are already stored and fixes what an earlier
// version of this decided: a document type read from a MIME type that Moodle
// did not send, and text that never reached the search index although the file
// is text.
func (s *Service) repair() error {
	files, err := store.FindFiles(s.db, store.FileFilter{Area: areas.Original})
	if err != nil {
		return err
	}
	for _, file := range files {
		kind := moodle.DocType(file.Mime, file.Filename)
		if kind == "other" {
			kind = s.sniff(file)
		}
		if kind != file.DocType {
			if err := store.UpdateFileType(s.db, file.ID, kind); err != nil {
				return err
			}
			file.DocType = kind
		}
		if !file.HasText {
			s.indexText(file)
		}
	}
	return nil
}

// sniff reads the first bytes of a file Moodle handed over without a type and
// without a usable name - a saved web page, mostly. A page one can read beats a
// download one cannot.
func (s *Service) sniff(file store.File) string {
	path, err := s.files.Path(file.RelPath)
	if err != nil {
		return "other"
	}
	handle, err := os.Open(path)
	if err != nil {
		return "other"
	}
	defer handle.Close()

	head := make([]byte, 512)
	n, _ := io.ReadFull(handle, head)
	start := strings.ToLower(strings.TrimSpace(string(head[:n])))
	switch {
	case strings.HasPrefix(start, "<!doctype html"), strings.HasPrefix(start, "<html"),
		strings.Contains(start, "<head>"), strings.Contains(start, "<meta "):
		return "html"
	case strings.HasPrefix(start, "%pdf"):
		return "pdf"
	case utf8.ValidString(start) && !strings.ContainsRune(start, 0):
		return "text"
	}
	return "other"
}

func (s *Service) syncModule(moduleID int, course moodle.Course, stats *Stats) error {
	textID, err := s.syncCourseText(moduleID, course)
	if err != nil {
		return err
	}
	remote, err := s.src.Files(course.ID)
	if err != nil {
		return fmt.Errorf("list files of course %d: %w", course.ID, err)
	}
	known, err := store.ListMoodleFiles(s.db, moduleID)
	if err != nil {
		return err
	}
	byURL := make(map[string]store.File, len(known))
	for _, f := range known {
		byURL[f.MoodleURL] = f
	}

	seen := make(map[int]bool, len(remote)+1)
	if textID != 0 {
		seen[textID] = true
	}
	for i, rf := range remote {
		s.setStep(fmt.Sprintf("%s: file %d/%d %s", course.Name, i+1, len(remote), rf.Name))
		existing, isKnown := byURL[rf.URL]
		if isKnown {
			seen[existing.ID] = true
			// Moodle does not always report a timestamp; without one the file is
			// downloaded again and compared by hash.
			if rf.Modified != 0 && existing.MoodleModified == rf.Modified && existing.Stored() {
				if err := store.TouchFile(s.db, existing.ID); err != nil {
					return err
				}
				// The content is unchanged, but the activity may have been
				// renamed - or carried no name here before.
				if rf.Title != "" && rf.Title != existing.Title {
					if err := store.UpdateFileMeta(s.db, existing.ID, rf.Title, existing.Kind); err != nil {
						return err
					}
				}
				// What an older version decided about this file is corrected
				// without downloading it again: its type, and whether its text
				// is in the index at all.
				if kind := moodle.DocType(rf.Mime, rf.Name); kind != existing.DocType {
					if err := store.UpdateFileType(s.db, existing.ID, kind); err != nil {
						return err
					}
					existing.DocType = kind
				}
				if !existing.HasText {
					s.indexText(existing)
				}
				continue
			}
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
			Title:          rf.Title,
			RelPath:        saved.RelPath,
			Mime:           rf.Mime,
			DocType:        moodle.DocType(rf.Mime, rf.Name),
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
			row.ID = id
			s.indexText(row)
			stats.Added++
		case existing.SHA256 == saved.SHA256 && existing.RelPath == saved.RelPath:
			// Only the Moodle timestamp moved; the content is unchanged.
			if err := store.ReplaceFile(s.db, existing.ID, row); err != nil {
				return err
			}
		default:
			if err := store.ReplaceFile(s.db, existing.ID, row); err != nil {
				return err
			}
			row.ID = existing.ID
			s.indexText(row)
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
