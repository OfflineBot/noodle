package extract

import (
	"archive/zip"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTextFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(path, []byte("Automaten und Sprachen"), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := Text(path, "text/plain", "notes.txt", "")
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
	if _, err := Text(path, "video/mp4", "clip.mp4", ""); err != ErrUnsupported {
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

	result, err := Text(path, "", "doc.docx", "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Text != "Klausur Themen" {
		t.Fatalf("unexpected text %q", result.Text)
	}
}

// A pdf has to come out with its spaces, otherwise nothing in it is findable.
func TestPDFKeepsWordsApart(t *testing.T) {
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("pdftotext is not installed")
	}
	path := filepath.Join(t.TempDir(), "folien.pdf")
	writeTextPDF(t, path, "Theoretische Informatik und Automaten")

	result, err := Text(path, "application/pdf", "folien.pdf", "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Extractor != "pdftotext" {
		t.Fatalf("extractor = %q", result.Extractor)
	}
	if !strings.Contains(result.Text, "Theoretische Informatik") {
		t.Fatalf("words ran together: %q", result.Text)
	}
}

// A locked pdf is the course skript behind the password the professor puts on
// the Moodle page: without it the error has to say so, with it the text comes
// out like any other.
func TestLockedPDFNeedsItsPassword(t *testing.T) {
	for _, binary := range []string{"pdftotext", "qpdf"} {
		if _, err := exec.LookPath(binary); err != nil {
			t.Skipf("%s is not installed", binary)
		}
	}
	dir := t.TempDir()
	plain := filepath.Join(dir, "plain.pdf")
	writeTextPDF(t, plain, "Normalisierung und Schluesselkandidaten")
	locked := filepath.Join(dir, "skript.pdf")
	if out, err := exec.Command("qpdf", "--encrypt", "chen", "chen", "256", "--", plain, locked).CombinedOutput(); err != nil {
		t.Fatalf("qpdf: %v: %s", err, out)
	}

	if _, err := Text(locked, "application/pdf", "skript.pdf", ""); !errors.Is(err, ErrPDFPassword) {
		t.Fatalf("a locked pdf must ask for its password, got %v", err)
	}
	result, err := Text(locked, "application/pdf", "skript.pdf", "chen")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Text, "Normalisierung") {
		t.Fatalf("the password did not open it: %q", result.Text)
	}
}

// writeTextPDF builds the smallest possible pdf that carries one line of text.
func writeTextPDF(t *testing.T, path, line string) {
	t.Helper()
	body := "BT /F1 24 Tf 40 700 Td (" + line + ") Tj ET"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Contents 4 0 R " +
			"/Resources << /Font << /F1 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(body), body),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}

	var out strings.Builder
	out.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for i, object := range objects {
		offsets[i] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, object)
	}
	start := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n",
		len(objects)+1, start)

	if err := os.WriteFile(path, []byte(out.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}
