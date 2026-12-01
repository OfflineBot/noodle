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
	hits, err := Search(db, "normalform", 0, 10, true)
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
	hits, err := Search(db, "normalform", 0, 10, true)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(hits) != 0 {
		t.Fatalf("deleted module still found: %+v", hits)
	}
}

// Archived files keep their text, so the user can still read and search them on
// purpose, but they stay out of an ordinary search.
func TestArchivedFilesAreFoundOnlyOnRequest(t *testing.T) {
	db := testDB(t)
	fileID := seedFile(t, db, "normalform")
	if err := SetArchived(db, fileID, true, "larger than 50 MB"); err != nil {
		t.Fatalf("archive: %v", err)
	}

	hits, err := Search(db, "normalform", 0, 10, false)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(hits) != 0 {
		t.Fatalf("archived file found in a plain search: %+v", hits)
	}

	hits, err = Search(db, "normalform", 0, 10, true)
	if err != nil {
		t.Fatalf("search including archive: %v", err)
	}
	if len(hits) != 1 || !hits[0].Archived {
		t.Fatalf("archived file not found on request: %+v", hits)
	}
}
