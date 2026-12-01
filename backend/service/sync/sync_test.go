package sync

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/OfflineBot/noodle/backend/service/areas"
	"github.com/OfflineBot/noodle/backend/service/filestore"
	"github.com/OfflineBot/noodle/backend/service/moodle"
	"github.com/OfflineBot/noodle/backend/store"
)

// fakeSource is a Moodle source the test can change between runs.
type fakeSource struct {
	files  []moodle.File
	bodies map[string]string
	active bool
}

func (f *fakeSource) Courses() ([]moodle.Course, error) {
	return []moodle.Course{{ID: 1, Name: "Datenbanken", Shortname: "DB",
		Semester: "WiSe 2026/2027", Active: f.active}}, nil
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
	service, _ := newService(t, src)

	stats, err := service.Run("manual")
	if err != nil {
		t.Fatal(err)
	}
	if stats.Added != 2 {
		t.Fatalf("added = %d, want 2", stats.Added)
	}

	// A second run must not duplicate anything.
	stats, err = service.Run("manual")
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

	// The extracted text is searchable.
	hits, err := store.Search(service.db, "Normalformen", 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Area != areas.Original {
		t.Fatalf("unexpected hits %+v", hits)
	}

	// Changed in Moodle: the old version is replaced, derived content dropped.
	files, err := store.ListFiles(service.db, module.ID, areas.Original)
	if err != nil {
		t.Fatal(err)
	}
	var skriptID int
	for _, f := range files {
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
	stats, err = service.Run("manual")
	if err != nil {
		t.Fatal(err)
	}
	if stats.Updated != 1 {
		t.Fatalf("updated = %d, want 1", stats.Updated)
	}
	if _, err := store.GetFile(service.db, derivedID); err == nil {
		t.Fatal("the file derived from the changed original must be gone")
	}
	text, err := store.GetExtraction(service.db, skriptID)
	if err != nil {
		t.Fatal(err)
	}
	if text != "Normalformen und Transaktionen" {
		t.Fatalf("extraction not refreshed: %q", text)
	}

	// Removed in Moodle: deleted locally, for good.
	src.files = src.files[:1]
	stats, err = service.Run("manual")
	if err != nil {
		t.Fatal(err)
	}
	if stats.Deleted != 1 {
		t.Fatalf("deleted = %d, want 1", stats.Deleted)
	}
	files, err = store.ListFiles(service.db, module.ID, areas.Original)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 {
		t.Fatalf("file count after delete = %d, want 1", len(files))
	}
	if hits, err := store.Search(service.db, "Aufgabe", 0, 10); err != nil || len(hits) != 0 {
		t.Fatalf("search index not cleaned: hits=%+v err=%v", hits, err)
	}
}

// A course Moodle has ended keeps its module, which is only marked as past.
func TestEndedCoursesAreMarkedPast(t *testing.T) {
	src := &fakeSource{bodies: map[string]string{}, active: true}
	service, _ := newService(t, src)
	if _, err := service.Run("manual"); err != nil {
		t.Fatal(err)
	}
	module, err := store.GetModule(service.db, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !module.Active {
		t.Fatal("a running course must be active")
	}

	src.active = false
	if _, err := service.Run("manual"); err != nil {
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
	if _, err := service.Run("manual"); err != nil {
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
	if _, err := service.Run("manual"); err != nil {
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

	stats, err := service.Run("manual")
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
	// A big file stays searchable and readable, it is only marked.
	hits, err := store.Search(service.db, "recording", 0, 10)
	if err != nil || len(hits) != 1 || !hits[0].Big {
		t.Fatalf("big file must be searchable and marked: %+v %v", hits, err)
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
	service, _ := newService(t, src)

	stats, err := service.Run("manual")
	if err != nil {
		t.Fatal(err)
	}
	if stats.Added != 2 {
		t.Fatalf("added = %d, want both files", stats.Added)
	}
	hits, err := store.Search(service.db, "Woche", 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 {
		t.Fatalf("both files must keep their own content: %+v", hits)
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
