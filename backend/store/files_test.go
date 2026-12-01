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
