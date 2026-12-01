package transfer

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"strings"
	"testing"

	"github.com/OfflineBot/noodle/backend/service/areas"
	"github.com/OfflineBot/noodle/backend/service/content"
	"github.com/OfflineBot/noodle/backend/service/filestore"
	"github.com/OfflineBot/noodle/backend/store"
)

func newInstance(t *testing.T) (*sql.DB, *filestore.Store, *content.Service) {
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
	return db, files, content.New(db, files)
}

// A course on both sides carries the same Moodle id, so the work made on one
// lands in the right course on the other - and the originals, which both pull
// from Moodle themselves, stay out of the archive.
func TestExportAndImportBetweenTwoInstances(t *testing.T) {
	fromDB, fromFiles, fromContent := newInstance(t)
	moduleID, err := store.UpsertModule(fromDB, 42, "Kostenrechnung", "KR", "WiSe", true)
	if err != nil {
		t.Fatal(err)
	}
	original, err := store.InsertFile(fromDB, store.File{
		ModuleID: moduleID, Source: "moodle", Area: areas.Original,
		Filename: "skript.pdf", RelPath: "x/original/skript.pdf", SHA256: "a",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fromContent.WriteMarkdown(content.Markdown{
		ModuleID: moduleID, Area: areas.Exercises, Kind: "task", Title: "Aufgabe 1",
		BodyMD: "# Aufgabe 1\n\nDeckungsbeitrag berechnen.", SourceFiles: []int{original},
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetGeneralInfo(fromDB, "# Prüfungsphase\n\nAb 20.01."); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetUser(fromDB, "Ofen", "# Ofen\n\n3. Semester"); err != nil {
		t.Fatal(err)
	}

	var archive bytes.Buffer
	if err := Export(fromDB, fromFiles, &archive); err != nil {
		t.Fatal(err)
	}

	// The same course exists on the other side, pulled from the same Moodle.
	toDB, _, toContent := newInstance(t)
	otherModule, err := store.UpsertModule(toDB, 42, "Kostenrechnung", "KR", "WiSe", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.InsertFile(toDB, store.File{
		ModuleID: otherModule, Source: "moodle", Area: areas.Original,
		Filename: "skript.pdf", RelPath: "y/original/skript.pdf", SHA256: "a",
	}); err != nil {
		t.Fatal(err)
	}

	reader, err := zip.NewReader(bytes.NewReader(archive.Bytes()), int64(archive.Len()))
	if err != nil {
		t.Fatal(err)
	}
	counts, err := Import(toDB, toContent, reader)
	if err != nil {
		t.Fatal(err)
	}
	if counts.Added != 1 || counts.Users != 1 || counts.General != 1 {
		t.Fatalf("counts = %+v", counts)
	}

	arrived, err := store.FindFiles(toDB, store.FileFilter{ModuleID: otherModule, Area: areas.Exercises})
	if err != nil || len(arrived) != 1 {
		t.Fatalf("files = %+v %v", arrived, err)
	}
	body, err := toContent.Body(arrived[0].ID)
	if err != nil || !strings.Contains(body, "Deckungsbeitrag") {
		t.Fatalf("body = %q %v", body, err)
	}
	// The source was carried over by name and resolved to this side's id.
	sources, err := store.FileSources(toDB, arrived[0].ID)
	if err != nil || len(sources) != 1 {
		t.Fatalf("sources = %+v %v", sources, err)
	}
	source, err := store.GetFile(toDB, sources[0])
	if err != nil || source.Filename != "skript.pdf" {
		t.Fatalf("source = %+v %v", source, err)
	}
	if person, err := store.GetUser(toDB, "ofen"); err != nil || !strings.Contains(person.Markdown, "3. Semester") {
		t.Fatalf("user = %+v %v", person, err)
	}
	if general, err := store.GeneralInfo(toDB); err != nil || !strings.Contains(general, "20.01.") {
		t.Fatalf("general = %q %v", general, err)
	}

	// The originals are not in the archive: both sides pull them from Moodle.
	for _, entry := range reader.File {
		if strings.Contains(entry.Name, "/original/") {
			t.Fatalf("an original travelled: %s", entry.Name)
		}
	}

	// Importing the same archive twice changes nothing.
	again, err := Import(toDB, toContent, reader)
	if err != nil {
		t.Fatal(err)
	}
	if again.Added != 0 || again.Updated != 0 {
		t.Fatalf("second import = %+v", again)
	}
}

// A course the other side does not have is reported, not invented: a module
// without a Moodle course cannot be synced here.
func TestUnknownCourseIsSkipped(t *testing.T) {
	fromDB, fromFiles, fromContent := newInstance(t)
	moduleID, err := store.UpsertModule(fromDB, 99, "Statistik", "ST", "WiSe", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fromContent.WriteMarkdown(content.Markdown{
		ModuleID: moduleID, Area: areas.Exercises, Kind: "task",
		Title: "Aufgabe", BodyMD: "x",
	}); err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	if err := Export(fromDB, fromFiles, &archive); err != nil {
		t.Fatal(err)
	}

	toDB, _, toContent := newInstance(t)
	reader, err := zip.NewReader(bytes.NewReader(archive.Bytes()), int64(archive.Len()))
	if err != nil {
		t.Fatal(err)
	}
	counts, err := Import(toDB, toContent, reader)
	if err != nil {
		t.Fatal(err)
	}
	if counts.Added != 0 || counts.Skipped != 1 || counts.Modules != 0 {
		t.Fatalf("counts = %+v", counts)
	}
}
