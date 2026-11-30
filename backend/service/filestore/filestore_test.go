package filestore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveHashesAndKeepsPathInsideRoot(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	saved, err := store.Save(7, "original", "../../escape me.txt", strings.NewReader("hallo"))
	if err != nil {
		t.Fatal(err)
	}
	if saved.Size != 5 {
		t.Fatalf("size = %d, want 5", saved.Size)
	}
	// sha256 of "hallo"
	if saved.SHA256 != "d3751d33f9cd5049c4af2b462735457e4d3baf130bcbb87f389e349fbaeb20b9" {
		t.Fatalf("unexpected hash %s", saved.SHA256)
	}
	if filepath.Base(saved.RelPath) != "escape_me.txt" {
		t.Fatalf("unexpected name %s", saved.RelPath)
	}

	path, err := store.Path(saved.RelPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("file not written: %v", err)
	}
}

func TestPathRejectsTraversal(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path, err := store.Path("../../etc/passwd")
	if err != nil {
		return // refused outright
	}
	if !strings.HasPrefix(path, store.root) {
		t.Fatalf("path %q escaped the root %q", path, store.root)
	}
}

func TestRemoveMissingFileIsNoError(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Remove("1/original/gone.txt"); err != nil {
		t.Fatalf("removing a missing file must not fail: %v", err)
	}
}
