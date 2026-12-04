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
	if _, err := store.UpsertModule(db, 1, "Datenbanken", "DB", "WiSe 2026/2027", true); err != nil {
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
	// A Moodle module can go too; the next sync brings it back if the course is
	// still there, which is how a stale module gets cleared out.
	if err := service.DeleteModule(1); err != nil {
		t.Fatalf("a Moodle module must be deletable: %v", err)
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

// An original is opened up on request: the text lands in the ai area as a file
// derived from it, and the original itself is not touched.
func TestExtractTextKeepsTheTextInTheAIArea(t *testing.T) {
	service := testService(t)
	saved, err := service.files.Save(1, areas.Original, "skript.txt",
		strings.NewReader("Normalformen und Transaktionen"))
	if err != nil {
		t.Fatal(err)
	}
	originalID, err := store.InsertFile(service.db, store.File{
		ModuleID: 1, Source: "moodle", Area: areas.Original, Filename: "skript.txt",
		RelPath: saved.RelPath, Mime: "text/plain", DocType: "text", Size: saved.Size,
		SHA256: saved.SHA256,
	})
	if err != nil {
		t.Fatal(err)
	}

	newID, text, err := service.ExtractText(originalID, "agent", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "Transaktionen") {
		t.Fatalf("text = %q", text)
	}
	extracted, err := store.GetFile(service.db, newID)
	if err != nil {
		t.Fatal(err)
	}
	if extracted.Area != areas.AI || !extracted.IsAI || extracted.GeneratedBy != "agent" {
		t.Fatalf("unexpected file %+v", extracted)
	}
	if len(extracted.SourceFiles) != 1 || extracted.SourceFiles[0] != originalID {
		t.Fatalf("the text must point at its original: %+v", extracted.SourceFiles)
	}
	// The original keeps no text of its own.
	original, err := store.GetFile(service.db, originalID)
	if err != nil {
		t.Fatal(err)
	}
	if original.HasText {
		t.Fatal("an original must stay untouched")
	}

	// A second run refreshes the same file instead of adding another one.
	againID, _, err := service.ExtractText(originalID, "agent", "")
	if err != nil || againID != newID {
		t.Fatalf("second extraction = %d %v, want %d", againID, err, newID)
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

// Every module has the one file about its exam, written once and never twice.
func TestEnsureExamInfo(t *testing.T) {
	service := testService(t)

	if err := service.EnsureExamInfo(1); err != nil {
		t.Fatal(err)
	}
	files, err := store.ListFiles(service.db, 1, areas.Own)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 {
		t.Fatalf("files = %+v", files)
	}
	file := files[0]
	if file.Filename != ExamInfo || file.Title != "Exam information" || file.Kind != areas.KindProfHints {
		t.Fatalf("unexpected file %+v", file)
	}
	if !file.HasText {
		t.Fatal("the template has to be searchable like any note")
	}

	// What the user writes into it stays: a second call leaves it alone.
	if _, err := service.SaveMarkdown(file.ID, "Exam information", "# Exam information\n\n90 minutes"); err != nil {
		t.Fatal(err)
	}
	if err := service.EnsureExamInfo(1); err != nil {
		t.Fatal(err)
	}
	files, err = store.ListFiles(service.db, 1, areas.Own)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 {
		t.Fatalf("a second call must not add a file: %+v", files)
	}
	body, err := service.Body(files[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "90 minutes") {
		t.Fatalf("the written text was replaced: %q", body)
	}
}

// A module created by hand gets it right away.
func TestManualModuleGetsExamInfo(t *testing.T) {
	service := testService(t)
	moduleID, err := service.CreateModule("Statistik", "ST", "WiSe")
	if err != nil {
		t.Fatal(err)
	}
	files, err := store.ListFiles(service.db, moduleID, areas.Own)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Filename != ExamInfo {
		t.Fatalf("files = %+v", files)
	}
}
