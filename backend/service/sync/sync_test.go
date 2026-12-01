package sync

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/OfflineBot/noodle/backend/service/areas"
	"github.com/OfflineBot/noodle/backend/service/filestore"
	"github.com/OfflineBot/noodle/backend/service/moodle"
	"github.com/OfflineBot/noodle/backend/store"
)

// fakeSource is a Moodle source the test can change between runs.
type fakeSource struct {
	files  []moodle.File
	bodies map[string]string
	text   string // what the course page itself says
	second bool   // a second course, to catch what collides across them
	ended  bool   // a course Moodle has ended; zero means it still runs
}

func (f *fakeSource) CourseText(int) (string, error) { return f.text, nil }

func (f *fakeSource) Courses() ([]moodle.Course, error) {
	courses := []moodle.Course{{ID: 1, Name: "Datenbanken", Shortname: "DB",
		Semester: "WiSe 2026/2027", Active: !f.ended}}
	// A second course, because everything that is written once per course can
	// collide with the one before it.
	if f.second {
		courses = append(courses, moodle.Course{ID: 2, Name: "Analysis",
			Shortname: "AN", Semester: "WiSe 2026/2027", Active: !f.ended})
	}
	return courses, nil
}

func (f *fakeSource) Files(int) ([]moodle.File, error) { return f.files, nil }

func (f *fakeSource) Download(file moodle.File) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader([]byte(f.bodies[file.URL]))), nil
}

func newService(t *testing.T, src moodle.Source) (*Service, *filestore.Store) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	files, err := filestore.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	return New(db, src, files), files
}

func TestSyncAddsUpdatesAndDeletes(t *testing.T) {
	src := &fakeSource{
		files: []moodle.File{
			{Name: "skript.txt", URL: "https://m/1/skript.txt", Mime: "text/plain", Modified: 100},
			{Name: "uebung.txt", URL: "https://m/1/uebung.txt", Mime: "text/plain", Modified: 100},
		},
		bodies: map[string]string{
			"https://m/1/skript.txt": "Normalformen",
			"https://m/1/uebung.txt": "Aufgabe 1",
		},
	}
	service, files := newService(t, src)

	stats, err := service.Run("scheduler")
	if err != nil {
		t.Fatal(err)
	}
	if stats.Added != 2 {
		t.Fatalf("added = %d, want 2", stats.Added)
	}

	// A second run must not duplicate anything.
	stats, err = service.Run("scheduler")
	if err != nil {
		t.Fatal(err)
	}
	if stats != (Stats{}) {
		t.Fatalf("second run changed data: %+v", stats)
	}

	module, err := store.GetModule(service.db, 1)
	if err != nil {
		t.Fatal(err)
	}
	if module.FileCount != 2 {
		t.Fatalf("file count = %d, want 2", module.FileCount)
	}

	// A text file is text already, so its words are searchable at once; the
	// file itself is still exactly what Moodle handed over.
	hits, err := store.Search(service.db, "Normalformen", 0, 10)
	if err != nil || len(hits) != 1 || hits[0].Match != store.MatchText {
		t.Fatalf("a text original has to be searchable: %+v %v", hits, err)
	}

	// Changed in Moodle: the old version is replaced, derived content dropped.
	list, err := store.ListFiles(service.db, module.ID, areas.Original)
	if err != nil {
		t.Fatal(err)
	}
	var skriptID int
	for _, f := range list {
		if f.Filename == "skript.txt" {
			skriptID = f.ID
		}
	}
	derivedID, err := store.InsertFile(service.db, store.File{
		ModuleID: module.ID, Source: "own", Area: areas.AI, Filename: "zusammenfassung.md",
		RelPath: "derived/zusammenfassung.md", Mime: "text/markdown", DocType: "markdown",
		SHA256: "derived", Title: "Zusammenfassung", IsAI: true, GeneratedBy: "agent",
		SourceFiles: []int{skriptID},
	})
	if err != nil {
		t.Fatal(err)
	}

	src.files[0].Modified = 200
	src.bodies["https://m/1/skript.txt"] = "Normalformen und Transaktionen"
	stats, err = service.Run("scheduler")
	if err != nil {
		t.Fatal(err)
	}
	if stats.Updated != 1 {
		t.Fatalf("updated = %d, want 1", stats.Updated)
	}
	if _, err := store.GetFile(service.db, derivedID); err == nil {
		t.Fatal("the file derived from the changed original must be gone")
	}
	// The bytes on disk are the new ones.
	skript, err := store.GetFile(service.db, skriptID)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := files.Open(skript.RelPath)
	if err != nil {
		t.Fatal(err)
	}
	defer stored.Close()
	raw, err := io.ReadAll(stored)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "Normalformen und Transaktionen" {
		t.Fatalf("bytes not refreshed: %q", raw)
	}

	// Removed in Moodle: deleted locally, for good.
	src.files = src.files[:1]
	stats, err = service.Run("scheduler")
	if err != nil {
		t.Fatal(err)
	}
	if stats.Deleted != 1 {
		t.Fatalf("deleted = %d, want 1", stats.Deleted)
	}
	list, err = store.ListFiles(service.db, module.ID, areas.Original)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("file count after delete = %d, want 1", len(list))
	}
}

// An ended course is not pulled at all: no module, no downloads.
func TestEndedCoursesAreNotPulled(t *testing.T) {
	src := &fakeSource{
		files:  []moodle.File{{URL: "u1", Name: "a.pdf", Mime: "application/pdf", Modified: 1}},
		bodies: map[string]string{"u1": "x"},
		ended:  true,
	}
	service, _ := newService(t, src)
	if _, err := service.Run("scheduler"); err != nil {
		t.Fatal(err)
	}
	modules, err := store.ListModules(service.db)
	if err != nil {
		t.Fatal(err)
	}
	if len(modules) != 0 {
		t.Fatalf("an ended course must not become a module: %+v", modules)
	}
}

// A course Moodle has ended keeps its module, which is only marked as past.
func TestEndedCoursesAreMarkedPast(t *testing.T) {
	src := &fakeSource{bodies: map[string]string{}}
	service, _ := newService(t, src)
	if _, err := service.Run("scheduler"); err != nil {
		t.Fatal(err)
	}
	module, err := store.GetModule(service.db, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !module.Active {
		t.Fatal("a running course must be active")
	}

	src.ended = true
	if _, err := service.Run("scheduler"); err != nil {
		t.Fatal(err)
	}
	module, err = store.GetModule(service.db, 1)
	if err != nil {
		t.Fatal(err)
	}
	if module.Active {
		t.Fatalf("an ended course must be marked past: %+v", module)
	}
}

func TestOwnContentSurvivesSync(t *testing.T) {
	src := &fakeSource{bodies: map[string]string{}}
	service, _ := newService(t, src)
	if _, err := service.Run("scheduler"); err != nil {
		t.Fatal(err)
	}

	noteID, err := store.InsertFile(service.db, store.File{
		ModuleID: 1, Source: "own", Area: areas.Own, Kind: areas.KindNote,
		Filename: "notiz.md", RelPath: "1/own/notiz.md", Mime: "text/markdown",
		DocType: "markdown", SHA256: "note", Title: "Notiz", GeneratedBy: "user",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Run("scheduler"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetFile(service.db, noteID); err != nil {
		t.Fatalf("own files must survive a sync: %v", err)
	}
}

// Everything Moodle offers is pulled; a file above the limit is only marked.
func TestBigOriginalsArePulledAndMarked(t *testing.T) {
	big := "pretend this is a recording " + strings.Repeat("x", 2*1024*1024)
	src := &fakeSource{
		files: []moodle.File{
			{Name: "skript.txt", URL: "https://m/1/skript.txt", Mime: "text/plain", Modified: 100},
			{Name: "vorlesung.txt", URL: "https://m/1/vorlesung.txt", Mime: "text/plain",
				Modified: 100, Size: int64(len(big))},
		},
		bodies: map[string]string{
			"https://m/1/skript.txt":    "Normalformen",
			"https://m/1/vorlesung.txt": big,
		},
	}
	service, files := newService(t, src)
	if err := service.SetMaxFileMB(1); err != nil {
		t.Fatal(err)
	}

	stats, err := service.Run("scheduler")
	if err != nil {
		t.Fatal(err)
	}
	if stats.Added != 2 {
		t.Fatalf("stats = %+v, want both files", stats)
	}

	list, err := store.ListFiles(service.db, 1, areas.Original)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("both files must be listed: %+v", list)
	}
	for _, f := range list {
		if (f.Filename == "vorlesung.txt") != f.Big {
			t.Fatalf("wrong mark on %s: big=%v", f.Filename, f.Big)
		}
		if !f.Stored() {
			t.Fatalf("%s was not downloaded", f.Filename)
		}
		if _, err := files.Open(f.RelPath); err != nil {
			t.Fatalf("bytes missing for %s: %v", f.Filename, err)
		}
	}
}

func TestFilesOfTheSameNameDoNotCollide(t *testing.T) {
	src := &fakeSource{
		files: []moodle.File{
			{Name: "folien.txt", URL: "https://m/1/woche1/folien.txt", Mime: "text/plain", Modified: 1},
			{Name: "folien.txt", URL: "https://m/1/woche2/folien.txt", Mime: "text/plain", Modified: 1},
		},
		bodies: map[string]string{
			"https://m/1/woche1/folien.txt": "Woche 1",
			"https://m/1/woche2/folien.txt": "Woche 2",
		},
	}
	service, files := newService(t, src)

	stats, err := service.Run("scheduler")
	if err != nil {
		t.Fatal(err)
	}
	if stats.Added != 2 {
		t.Fatalf("added = %d, want both files", stats.Added)
	}

	list, err := store.ListFiles(service.db, 1, areas.Original)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("both files must exist: %+v", list)
	}
	bodies := map[string]bool{}
	for _, f := range list {
		handle, err := files.Open(f.RelPath)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(handle)
		handle.Close()
		if err != nil {
			t.Fatal(err)
		}
		bodies[string(raw)] = true
	}
	if !bodies["Woche 1"] || !bodies["Woche 2"] {
		t.Fatalf("both files must keep their own content: %v", bodies)
	}
}

func TestMaxFileMBDefaultsAndRejectsNegative(t *testing.T) {
	service, _ := newService(t, &fakeSource{bodies: map[string]string{}})
	if service.MaxFileMB() != defaultMaxFileMB {
		t.Fatalf("default = %d", service.MaxFileMB())
	}
	if err := service.SetMaxFileMB(-1); err == nil {
		t.Fatal("a negative limit must be refused")
	}
	if err := service.SetMaxFileMB(0); err != nil {
		t.Fatal(err)
	}
	if service.MaxFileMB() != 0 {
		t.Fatalf("0 must mean no limit, got %d", service.MaxFileMB())
	}
}

// Every module the sync touches carries the one file about its exam.
func TestSyncEnsuresExamInfo(t *testing.T) {
	src := &fakeSource{bodies: map[string]string{}}
	service, _ := newService(t, src)

	asked := map[int]int{}
	service.SetExamInfo(func(moduleID int) error {
		asked[moduleID]++
		return nil
	})
	if _, err := service.Run("scheduler"); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || asked[1] != 1 {
		t.Fatalf("asked %v, want once for module 1", asked)
	}

	// A course Moodle has ended keeps its module and still gets the file: its
	// old exams are exactly what one studies.
	src.ended = true
	if _, err := service.Run("scheduler"); err != nil {
		t.Fatal(err)
	}
	if asked[1] != 2 {
		t.Fatalf("asked %v, want the ended course covered too", asked)
	}
}

// The button is not for pressing twice: a manual run waits for the one before
// it, whoever reaches the API.
func TestManualSyncWaitsForTheLastRun(t *testing.T) {
	src := &fakeSource{bodies: map[string]string{}}
	service, _ := newService(t, src)

	if _, err := service.Run("manual"); err != nil {
		t.Fatal(err)
	}
	_, err := service.Run("manual")
	if !errors.Is(err, ErrTooSoon) {
		t.Fatalf("second manual run = %v, want ErrTooSoon", err)
	}
	if err := service.Start("manual"); !errors.Is(err, ErrTooSoon) {
		t.Fatalf("Start = %v, want ErrTooSoon", err)
	}

	// The schedule is not held back by it.
	if _, err := service.Run("scheduler"); err != nil {
		t.Fatalf("scheduler run = %v", err)
	}
}

// The schedule never runs more often than every MinInterval, whatever is set.
func TestIntervalFloor(t *testing.T) {
	service, _ := newService(t, &fakeSource{bodies: map[string]string{}})

	if err := service.SetInterval(5); err == nil {
		t.Fatal("5 minutes was accepted")
	}
	if err := service.SetInterval(30); err != nil {
		t.Fatal(err)
	}
	if got := service.Interval(time.Hour); got != 30*time.Minute {
		t.Fatalf("interval = %v", got)
	}
	// A value from an older database is lifted to the floor, not obeyed.
	if err := store.SetSetting(service.db, settingInterval, "1"); err != nil {
		t.Fatal(err)
	}
	if got := service.Interval(time.Hour); got != MinInterval {
		t.Fatalf("stored 1 minute gives %v, want the floor", got)
	}
}

// The text a professor writes straight onto the course page is not a file
// anywhere, so the sync keeps it as one - searchable at once, since it is text.
func TestCourseTextBecomesAFile(t *testing.T) {
	src := &fakeSource{bodies: map[string]string{}, second: true,
		text: "## Woche 1\n\nBSBS: Was ist ein Black Swan?"}
	service, _ := newService(t, src)
	db := service.db

	if _, err := service.Run("scheduler"); err != nil {
		t.Fatal(err)
	}
	files, err := store.FindFiles(db, store.FileFilter{Area: areas.Original})
	if err != nil {
		t.Fatal(err)
	}
	var text *store.File
	for i, f := range files {
		if f.Filename == CourseText {
			text = &files[i]
		}
	}
	if text == nil {
		t.Fatalf("no %s among %+v", CourseText, files)
	}
	// Both courses, not just the first: the file carries no Moodle url, and a
	// unique index over that column would let only one of them exist.
	if len(files) != 2 {
		t.Fatalf("one file per course expected, got %+v", files)
	}
	if text.DocType != "markdown" || !text.HasText {
		t.Fatalf("unexpected file %+v", *text)
	}
	hits, err := store.Search(db, "Black Swan", 0, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) == 0 {
		t.Fatal("the page text has to be searchable without extracting anything")
	}

	// Taken off the page again, the file goes with it.
	src.text = ""
	if _, err := service.Run("scheduler"); err != nil {
		t.Fatal(err)
	}
	files, err = store.ListFiles(db, 1, areas.Original)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f.Filename == CourseText {
			t.Fatal("the file stayed although the page has no text left")
		}
	}
}

// What is not text stays untouched until someone asks: a sync is not an hour of
// conversion, and a pdf says nothing until extract_text has run.
func TestOnlyTextIsIndexedOnArrival(t *testing.T) {
	src := &fakeSource{
		files: []moodle.File{
			{Name: "skript.pdf", URL: "https://m/1/skript.pdf", Mime: "application/pdf", Modified: 1},
			{Name: "notizen.txt", URL: "https://m/1/notizen.txt", Mime: "text/plain", Modified: 1},
		},
		bodies: map[string]string{
			"https://m/1/skript.pdf":  "%PDF-1.4 Deckungsbeitrag",
			"https://m/1/notizen.txt": "Deckungsbeitrag",
		},
	}
	service, _ := newService(t, src)
	if _, err := service.Run("scheduler"); err != nil {
		t.Fatal(err)
	}

	hits, err := store.Search(service.db, "Deckungsbeitrag", 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	var text []string
	for _, h := range hits {
		if h.Match == store.MatchText {
			text = append(text, h.Filename)
		}
	}
	if len(text) != 1 || text[0] != "notizen.txt" {
		t.Fatalf("indexed by text: %v, want only notizen.txt", text)
	}
}

// A file an older version stored under the wrong type is corrected without
// downloading it again, and its text lands in the index on that run.
func TestUnchangedFileGetsItsTypeAndText(t *testing.T) {
	src := &fakeSource{
		files:  []moodle.File{{Name: "ET01.txt", URL: "https://m/1/ET01.txt", Mime: "text/plain", Modified: 7}},
		bodies: map[string]string{"https://m/1/ET01.txt": "Geld einzahlen"},
	}
	service, _ := newService(t, src)
	if _, err := service.Run("scheduler"); err != nil {
		t.Fatal(err)
	}
	files, err := store.ListFiles(service.db, 1, areas.Original)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 {
		t.Fatalf("files = %+v", files)
	}

	// As an older sync left it: judged "other", never indexed.
	if err := store.UpdateFileType(service.db, files[0].ID, "other"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.db.Exec(`DELETE FROM extractions WHERE file_id = ?`, files[0].ID); err != nil {
		t.Fatal(err)
	}

	if _, err := service.Run("scheduler"); err != nil {
		t.Fatal(err)
	}
	fixed, err := store.GetFile(service.db, files[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if fixed.DocType != "text" || !fixed.HasText {
		t.Fatalf("not corrected: %+v", fixed)
	}
}

// A course Moodle has ended is never pulled again, so nothing would ever
// correct what an older version stored wrongly. The repair pass is local and
// runs for every module.
func TestRepairReachesEndedCourses(t *testing.T) {
	src := &fakeSource{
		files:  []moodle.File{{Name: "seite.html", URL: "https://m/1/seite.html", Mime: "", Modified: 3}},
		bodies: map[string]string{"https://m/1/seite.html": "<p>Normalformen</p>"},
	}
	service, _ := newService(t, src)
	if _, err := service.Run("scheduler"); err != nil {
		t.Fatal(err)
	}
	files, err := store.ListFiles(service.db, 1, areas.Original)
	if err != nil || len(files) != 1 {
		t.Fatalf("files = %+v %v", files, err)
	}

	// As an older version left it, and the course has ended since.
	if err := store.UpdateFileType(service.db, files[0].ID, "other"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.db.Exec(`DELETE FROM extractions WHERE file_id = ?`, files[0].ID); err != nil {
		t.Fatal(err)
	}
	src.ended = true

	if _, err := service.Run("scheduler"); err != nil {
		t.Fatal(err)
	}
	fixed, err := store.GetFile(service.db, files[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if fixed.DocType != "html" || !fixed.HasText {
		t.Fatalf("an ended course was left behind: %+v", fixed)
	}
}

// Moodle hands some files over with no type and no extension - a saved web page
// mostly. The first bytes say what it is.
func TestSniffsFilesWithoutTypeOrName(t *testing.T) {
	src := &fakeSource{
		files: []moodle.File{
			{Name: "Die Perversion agiler Metaphern", URL: "https://m/1/a", Modified: 1},
			{Name: "Notizen ohne Endung", URL: "https://m/1/b", Modified: 1},
			{Name: "Bild ohne Endung", URL: "https://m/1/c", Modified: 1},
		},
		bodies: map[string]string{
			"https://m/1/a": "<!DOCTYPE html>\n<html><head><title>x</title></head><body>Normalformen</body></html>",
			"https://m/1/b": "Deckungsbeitrag deckt die Fixkosten",
			"https://m/1/c": "\x89PNG\r\n\x1a\n\x00\x00binär\x00",
		},
	}
	service, _ := newService(t, src)
	if _, err := service.Run("scheduler"); err != nil {
		t.Fatal(err)
	}

	files, err := store.ListFiles(service.db, 1, areas.Original)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range files {
		got[f.Filename] = f.DocType
	}
	want := map[string]string{
		"Die Perversion agiler Metaphern": "html",
		"Notizen ohne Endung":             "text",
		"Bild ohne Endung":                "other",
	}
	for name, kind := range want {
		if got[name] != kind {
			t.Errorf("%s = %q, want %q", name, got[name], kind)
		}
	}

	// And what was sniffed as text is searchable, without an extraction step.
	if hits, err := store.Search(service.db, "Normalformen", 0, 5); err != nil || len(hits) == 0 {
		t.Fatalf("the page is not searchable: %+v %v", hits, err)
	}
}
