package store

import (
	"database/sql"
	"testing"
)

func testDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func seedFile(t *testing.T, db *sql.DB, text string) int {
	t.Helper()
	moduleID, err := UpsertModule(db, 1, "Databases", "DB", "WiSe", true)
	if err != nil {
		t.Fatalf("upsert module: %v", err)
	}
	fileID, err := InsertFile(db, File{
		ModuleID: moduleID,
		Source:   "moodle",
		Area:     "original",
		Filename: "script.txt",
		RelPath:  "1/original/script.txt",
		SHA256:   "abc",
	})
	if err != nil {
		t.Fatalf("insert file: %v", err)
	}
	if err := SetExtraction(db, fileID, text, "text"); err != nil {
		t.Fatalf("set extraction: %v", err)
	}
	return fileID
}

// A deleted file must not stay findable: the index rows of its extraction are
// removed by a trigger that a cascaded delete does not fire.
func TestDeletedFileLeavesNoSearchRows(t *testing.T) {
	db := testDB(t)
	fileID := seedFile(t, db, "normalform")

	if err := DeleteFile(db, fileID); err != nil {
		t.Fatalf("delete file: %v", err)
	}
	hits, err := Search(db, "normalform", 0, 10)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(hits) != 0 {
		t.Fatalf("deleted file still found: %+v", hits)
	}
}

func TestDeletedModuleLeavesNoSearchRows(t *testing.T) {
	db := testDB(t)
	fileID := seedFile(t, db, "normalform")
	file, err := GetFile(db, fileID)
	if err != nil {
		t.Fatalf("get file: %v", err)
	}

	if err := DeleteModule(db, file.ModuleID); err != nil {
		t.Fatalf("delete module: %v", err)
	}
	hits, err := Search(db, "normalform", 0, 10)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(hits) != 0 {
		t.Fatalf("deleted module still found: %+v", hits)
	}
}

// A file above the limit is only marked, so whoever reads it knows its size.
func TestBigFilesAreMarked(t *testing.T) {
	db := testDB(t)
	fileID := seedFile(t, db, "normalform")
	if _, err := db.Exec(`UPDATE files SET size = ? WHERE id = ?`, 80<<20, fileID); err != nil {
		t.Fatal(err)
	}

	file, err := GetFile(db, fileID)
	if err != nil {
		t.Fatal(err)
	}
	if !file.Big {
		t.Fatalf("80 MB must count as big: %+v", file)
	}
	hits, err := Search(db, "normalform", 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || !hits[0].Big {
		t.Fatalf("a search hit must carry the mark: %+v", hits)
	}

	// The limit is a setting, so raising it unmarks the file at once.
	if err := SetSetting(db, "max_file_mb", "100"); err != nil {
		t.Fatal(err)
	}
	if file, err = GetFile(db, fileID); err != nil || file.Big {
		t.Fatalf("file still marked after raising the limit: %+v %v", file, err)
	}
	if err := SetSetting(db, "max_file_mb", "0"); err != nil {
		t.Fatal(err)
	}
	if file, err = GetFile(db, fileID); err != nil || file.Big {
		t.Fatalf("limit 0 turns the mark off: %+v %v", file, err)
	}
}

// Someone searching usually remembers a name, and most originals carry no text
// at all, so a name has to count as a hit.
func TestSearchFindsNamesAndText(t *testing.T) {
	db := testDB(t)
	moduleID, err := UpsertModule(db, 7, "Kostenrechnung", "KR", "WiSe", true)
	if err != nil {
		t.Fatal(err)
	}
	original, err := InsertFile(db, File{
		ModuleID: moduleID, Source: "moodle", Area: "original",
		Filename: "alt_klausur_2025.pdf", RelPath: "7/original/alt_klausur_2025.pdf", SHA256: "a",
	})
	if err != nil {
		t.Fatal(err)
	}
	withText, err := InsertFile(db, File{
		ModuleID: moduleID, Source: "own", Area: "ai", Filename: "zusammenfassung.md",
		Title: "Deckungsbeitrag", RelPath: "7/ai/zusammenfassung.md", SHA256: "b",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := SetExtraction(db, withText, "Der Deckungsbeitrag deckt die Fixkosten", "markdown"); err != nil {
		t.Fatal(err)
	}

	// A file name, although nothing was ever extracted from that file.
	hits, err := Search(db, "klausur", 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].FileID != original || hits[0].Match != MatchName {
		t.Fatalf("name search = %+v", hits)
	}
	if hits[0].Module != "Kostenrechnung" {
		t.Fatalf("a hit says which course it is in: %+v", hits[0])
	}

	// The course name counts too, so one can pull up everything of a subject.
	if hits, err = Search(db, "kostenrechnung", 0, 10); err != nil || len(hits) != 2 {
		t.Fatalf("course search = %+v %v", hits, err)
	}

	// Two terms have to appear together.
	if hits, err = Search(db, "klausur zusammenfassung", 0, 10); err != nil || len(hits) != 0 {
		t.Fatalf("both terms = %+v %v", hits, err)
	}

	// Text still counts, and a name hit comes first.
	if hits, err = Search(db, "Fixkosten", 0, 10); err != nil || len(hits) != 1 ||
		hits[0].Match != MatchText || hits[0].Snippet == "" {
		t.Fatalf("text search = %+v %v", hits, err)
	}
	if hits, err = Search(db, "Deckungsbeitrag", 0, 10); err != nil || len(hits) != 1 ||
		hits[0].Match != MatchName {
		t.Fatalf("a title is a name: %+v %v", hits, err)
	}

	// A typed wildcard is a character, not a wildcard.
	if hits, err = Search(db, "%", 0, 10); err != nil || len(hits) != 0 {
		t.Fatalf("percent = %+v %v", hits, err)
	}
}

// The same file of every course is one question, not one per course.
func TestFindFilesAcrossModules(t *testing.T) {
	db := testDB(t)
	for _, course := range []struct {
		moodleID int
		name     string
	}{{1, "Analysis"}, {2, "Datenbanken"}} {
		moduleID, err := UpsertModule(db, course.moodleID, course.name, "", "WiSe", true)
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range []struct{ area, kind, name string }{
			{"own", "prof_hints", "exam_information.md"},
			{"own", "note", "mitschrift.md"},
			{"original", "", "skript.pdf"},
		} {
			if _, err := InsertFile(db, File{
				ModuleID: moduleID, Source: "own", Area: file.area, Kind: file.kind,
				Filename: file.name, RelPath: course.name + "/" + file.area + "/" + file.name,
				SHA256: course.name + file.name,
			}); err != nil {
				t.Fatal(err)
			}
		}
	}

	cases := []struct {
		filter FileFilter
		want   int
	}{
		{FileFilter{}, 6},
		{FileFilter{Area: "own", Kind: "prof_hints"}, 2},
		{FileFilter{Kind: "note"}, 2},
		{FileFilter{Area: "original"}, 2},
		{FileFilter{ModuleID: 1, Area: "own"}, 2},
		{FileFilter{ModuleID: 1, Area: "own", Kind: "prof_hints"}, 1},
	}
	for _, c := range cases {
		files, err := FindFiles(db, c.filter)
		if err != nil {
			t.Fatalf("%+v: %v", c.filter, err)
		}
		if len(files) != c.want {
			t.Errorf("%+v = %d files, want %d", c.filter, len(files), c.want)
		}
	}
}
