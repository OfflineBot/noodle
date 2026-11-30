package content

import (
	"strings"
	"testing"

	"github.com/OfflineBot/noodle/backend/service/areas"
	"github.com/OfflineBot/noodle/backend/service/filestore"
	"github.com/OfflineBot/noodle/backend/store"
)

func testService(t *testing.T) *Service {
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
	if _, err := store.UpsertModule(db, 1, "Datenbanken", "DB", "WiSe 2026/2027"); err != nil {
		t.Fatal(err)
	}
	return New(db, files)
}

func TestWriteMarkdownCreatesAFileAndSearchableText(t *testing.T) {
	service := testService(t)

	fileID, err := service.WriteMarkdown(Markdown{
		ModuleID: 1, Area: areas.AI, Title: "Topic overview",
		BodyMD: "## Normal forms", GeneratedBy: "agent", IsAI: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	file, err := store.GetFile(service.db, fileID)
	if err != nil {
		t.Fatal(err)
	}
	if file.Filename != "topic-overview.md" || file.DocType != "markdown" || file.Version != 1 {
		t.Fatalf("unexpected file %+v", file)
	}
	if !file.IsAI || file.GeneratedBy != "agent" {
		t.Fatalf("provenance lost: %+v", file)
	}

	body, err := service.Body(fileID)
	if err != nil {
		t.Fatal(err)
	}
	if body != "## Normal forms" {
		t.Fatalf("body = %q", body)
	}
	hits, err := store.Search(service.db, "forms", 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].FileID != fileID {
		t.Fatalf("markdown not searchable: %+v", hits)
	}
}

func TestWriteMarkdownOverwritesSameTitle(t *testing.T) {
	service := testService(t)
	first, err := service.WriteMarkdown(Markdown{ModuleID: 1, Area: areas.Exercises, Title: "Sheet 1", BodyMD: "a"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.WriteMarkdown(Markdown{ModuleID: 1, Area: areas.Exercises, Title: "Sheet 1", BodyMD: "b"})
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("a second write created another file: %d vs %d", first, second)
	}
	file, err := store.GetFile(service.db, second)
	if err != nil {
		t.Fatal(err)
	}
	if file.Version != 2 {
		t.Fatalf("version = %d, want 2", file.Version)
	}
	body, err := service.Body(second)
	if err != nil {
		t.Fatal(err)
	}
	if body != "b" {
		t.Fatalf("body = %q", body)
	}
}

func TestOriginalAreaRefusesWrites(t *testing.T) {
	service := testService(t)
	if _, err := service.WriteMarkdown(Markdown{ModuleID: 1, Area: areas.Original, Title: "x", BodyMD: "y"}); err == nil {
		t.Fatal("the original area must not be writable")
	}
	if _, err := service.Upload(1, areas.Original, "", "f.txt", "text/plain", strings.NewReader("x")); err == nil {
		t.Fatal("uploads into the original area must fail")
	}
}

func TestOwnAreaKindIsChecked(t *testing.T) {
	service := testService(t)
	if _, err := service.WriteMarkdown(Markdown{ModuleID: 1, Area: areas.Own, Kind: "invented",
		Title: "x", BodyMD: "y"}); err == nil {
		t.Fatal("an unlisted kind must be refused")
	}
	if _, err := service.WriteMarkdown(Markdown{ModuleID: 1, Area: areas.Own, Kind: areas.KindNote,
		Title: "Note", BodyMD: "y"}); err != nil {
		t.Fatalf("note kind must be accepted: %v", err)
	}
}

func TestUploadExtractsTextAndDeleteRemovesTheFile(t *testing.T) {
	service := testService(t)
	fileID, err := service.Upload(1, areas.Own, areas.KindOldExam, "klausur 2024.txt", "text/plain",
		strings.NewReader("Aufgabe 1: Normalisiere"))
	if err != nil {
		t.Fatal(err)
	}
	text, err := store.GetExtraction(service.db, fileID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "Normalisiere") {
		t.Fatalf("text = %q", text)
	}

	file, err := store.GetFile(service.db, fileID)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Delete(fileID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetFile(service.db, fileID); err == nil {
		t.Fatal("the row must be gone")
	}
	if _, err := service.files.Open(file.RelPath); err == nil {
		t.Fatal("the file on disk must be gone")
	}
}

func TestSlug(t *testing.T) {
	cases := map[string]string{
		"Topic overview":     "topic-overview",
		"  Sheet 1 / 2  ":    "sheet-1-2",
		"***":                "untitled",
		"Prof hints: week 3": "prof-hints-week-3",
	}
	for input, want := range cases {
		if got := slug(input); got != want {
			t.Errorf("slug(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestManualModuleCreateAndDelete(t *testing.T) {
	service := testService(t)

	moduleID, err := service.CreateModule("Mathematik 2", "M2", "SoSe 2027")
	if err != nil {
		t.Fatal(err)
	}
	module, err := store.GetModule(service.db, moduleID)
	if err != nil {
		t.Fatal(err)
	}
	if module.Source != "manual" || module.Name != "Mathematik 2" {
		t.Fatalf("unexpected module %+v", module)
	}
	if module.CourseID >= 0 {
		t.Fatalf("a manual module must not claim a Moodle course id: %d", module.CourseID)
	}

	fileID, err := service.WriteMarkdown(Markdown{ModuleID: moduleID, Area: areas.Own,
		Kind: areas.KindNote, Title: "Note", BodyMD: "x"})
	if err != nil {
		t.Fatal(err)
	}
	file, err := store.GetFile(service.db, fileID)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := service.CreateModule("  ", "", ""); err == nil {
		t.Fatal("a module without a name must be refused")
	}
	// Module 1 comes from the Moodle sync and must stay.
	if err := service.DeleteModule(1); err == nil {
		t.Fatal("a Moodle module must not be deletable")
	}

	if err := service.DeleteModule(moduleID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetModule(service.db, moduleID); err == nil {
		t.Fatal("the module must be gone")
	}
	if _, err := service.files.Open(file.RelPath); err == nil {
		t.Fatal("its files must be gone from disk")
	}
}

func TestArchivingTakesAFileOutOfTheSearch(t *testing.T) {
	service := testService(t)

	fileID, err := service.WriteMarkdown(Markdown{ModuleID: 1, Area: areas.AI,
		Title: "Summary", BodyMD: "Transaktionen und Sperren"})
	if err != nil {
		t.Fatal(err)
	}
	if hits, err := store.Search(service.db, "Sperren", 0, 10); err != nil || len(hits) != 1 {
		t.Fatalf("precondition: %+v %v", hits, err)
	}

	if err := service.SetArchived(fileID, true, ""); err != nil {
		t.Fatal(err)
	}
	file, err := store.GetFile(service.db, fileID)
	if err != nil {
		t.Fatal(err)
	}
	if !file.Archived || file.ArchivedReason != "marked by hand" {
		t.Fatalf("unexpected file %+v", file)
	}
	if hits, err := store.Search(service.db, "Sperren", 0, 10); err != nil || len(hits) != 0 {
		t.Fatalf("an archived file must not be searchable: %+v %v", hits, err)
	}
	if files, err := store.ListFiles(service.db, 1, areas.AI); err != nil || len(files) != 0 {
		t.Fatalf("an archived file must not be listed: %+v %v", files, err)
	}

	// Bringing it back restores its text, the bytes are still on disk.
	if err := service.SetArchived(fileID, false, ""); err != nil {
		t.Fatal(err)
	}
	if hits, err := store.Search(service.db, "Sperren", 0, 10); err != nil || len(hits) != 1 {
		t.Fatalf("an active file must be searchable again: %+v %v", hits, err)
	}
}

func TestActivatingAFileWithoutBytesUsesTheFetcher(t *testing.T) {
	service := testService(t)

	fileID, err := store.InsertFile(service.db, store.File{
		ModuleID: 1, Source: "moodle", Area: areas.Original, Filename: "vorlesung.mp4",
		RelPath: "1/original/vorlesung.mp4", Mime: "video/mp4", DocType: "other",
		Size: 900 << 20, MoodleURL: "https://m/1/vorlesung.mp4",
		Archived: true, ArchivedReason: "larger than 50 MB",
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := service.SetArchived(fileID, false, ""); err == nil {
		t.Fatal("without a fetcher there is nothing to activate")
	}

	fetched := 0
	service.SetFetcher(func(int) error {
		fetched++
		return nil
	})
	if err := service.SetArchived(fileID, false, ""); err != nil {
		t.Fatal(err)
	}
	if fetched != 1 {
		t.Fatalf("fetcher calls = %d, want 1", fetched)
	}
}

func TestUpdateMetaChangesTitleAndKind(t *testing.T) {
	service := testService(t)
	fileID, err := service.WriteMarkdown(Markdown{ModuleID: 1, Area: areas.Own,
		Kind: areas.KindNote, Title: "Note", BodyMD: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.UpdateMeta(fileID, "Lernplan", areas.KindProfHints); err != nil {
		t.Fatal(err)
	}
	file, err := store.GetFile(service.db, fileID)
	if err != nil {
		t.Fatal(err)
	}
	if file.Title != "Lernplan" || file.Kind != areas.KindProfHints {
		t.Fatalf("unexpected file %+v", file)
	}
	if err := service.UpdateMeta(fileID, "x", "invented"); err == nil {
		t.Fatal("an unlisted kind must be refused")
	}
}
