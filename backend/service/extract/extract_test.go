package extract

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTextFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(path, []byte("Automaten und Sprachen"), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := Text(path, "text/plain", "notes.txt")
	if err != nil {
		t.Fatal(err)
	}
	if result.Text != "Automaten und Sprachen" || result.Extractor != "text" {
		t.Fatalf("unexpected result %+v", result)
	}
}

func TestUnsupportedType(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clip.mp4")
	if err := os.WriteFile(path, []byte{0, 1, 2}, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Text(path, "video/mp4", "clip.mp4"); err != ErrUnsupported {
		t.Fatalf("want ErrUnsupported, got %v", err)
	}
}

func TestStripXMLDropsScripts(t *testing.T) {
	got := stripXML(`<html><body><script>var x = 1;</script><p>Hallo &amp; tsch&uuml;ss</p></body></html>`)
	if strings.Contains(got, "var x") {
		t.Fatalf("script content kept: %q", got)
	}
	if !strings.Contains(got, "Hallo & tschüss") {
		t.Fatalf("text lost: %q", got)
	}
}

func TestDocxExtraction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "doc.docx")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	part, err := archive.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte(`<w:document><w:p><w:r><w:t>Klausur</w:t></w:r><w:r><w:t>Themen</w:t></w:r></w:p></w:document>`)); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	file.Close()

	result, err := Text(path, "", "doc.docx")
	if err != nil {
		t.Fatal(err)
	}
	if result.Text != "Klausur Themen" {
		t.Fatalf("unexpected text %q", result.Text)
	}
}
