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

func TestParseRangesReadsTheSpec(t *testing.T) {
	for spec, want := range map[string][]Range{
		"7":         {{7, 7}},
		"12-18":     {{12, 18}},
		" 3, 7 ":    {{3, 3}, {7, 7}},
		"3,7,12-14": {{3, 3}, {7, 7}, {12, 14}},
		"18-12":     {{12, 18}},
		"90-99999":  {{90, 99999}},
	} {
		got, err := ParseRanges(spec)
		if err != nil {
			t.Fatalf("%q: %v", spec, err)
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("%q gave %v, want %v", spec, got, want)
		}
	}
	for _, spec := range []string{"", "   ", "0", "-4", "eins", "1-zwei"} {
		if _, err := ParseRanges(spec); err == nil {
			t.Fatalf("%q was accepted", spec)
		}
	}
}

// A document too long to read at once is worked through page by page, and every
// page says which one it is.
func TestPDFPagesComeBackNumbered(t *testing.T) {
	for _, binary := range []string{"pdftotext", "pdfinfo", "qpdf"} {
		if _, err := exec.LookPath(binary); err != nil {
			t.Skipf("%s is not installed", binary)
		}
	}
	dir := t.TempDir()
	lines := []string{"Einfuehrung", "Normalisierung", "Transaktionen"}
	pages := make([]string, 0, len(lines))
	for i, line := range lines {
		page := filepath.Join(dir, fmt.Sprintf("p%d.pdf", i))
		writeTextPDF(t, page, line)
		pages = append(pages, page)
	}
	skript := filepath.Join(dir, "skript.pdf")
	args := append([]string{"--empty", "--pages"}, pages...)
	if out, err := exec.Command("qpdf", append(args, "--", skript)...).CombinedOutput(); err != nil {
		t.Fatalf("qpdf: %v: %s", err, out)
	}

	ranges, err := ParseRanges("2")
	if err != nil {
		t.Fatal(err)
	}
	result, err := Pages(skript, "application/pdf", "skript.pdf", "", ranges)
	if err != nil {
		t.Fatal(err)
	}
	if result.Unit != "page" || result.Total != 3 {
		t.Fatalf("unit = %q, total = %d", result.Unit, result.Total)
	}
	if !strings.Contains(result.Text, "--- page 2 ---") {
		t.Fatalf("the page is not labelled: %q", result.Text)
	}
	if !strings.Contains(result.Text, "Normalisierung") {
		t.Fatalf("page 2 is missing: %q", result.Text)
	}
	if strings.Contains(result.Text, "Einfuehrung") || strings.Contains(result.Text, "Transaktionen") {
		t.Fatalf("other pages came along: %q", result.Text)
	}

	// A span that runs past the end stops there instead of failing.
	ranges, err = ParseRanges("3-99")
	if err != nil {
		t.Fatal(err)
	}
	result, err = Pages(skript, "application/pdf", "skript.pdf", "", ranges)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Text, "--- page 3 ---") || strings.Contains(result.Text, "--- page 4 ---") {
		t.Fatalf("the span was not cut down: %q", result.Text)
	}
}

// Slides are numbered, and ten comes after two - which sorting by name gets
// wrong.
func TestSlidesKeepTheirOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "folien.pptx")
	writePPTX(t, path, map[int]string{1: "Titel", 2: "Kardinalitaeten", 10: "Zusammenfassung"})

	ranges, err := ParseRanges("2,10")
	if err != nil {
		t.Fatal(err)
	}
	result, err := Pages(path, "", "folien.pptx", "", ranges)
	if err != nil {
		t.Fatal(err)
	}
	if result.Unit != "slide" || result.Total != 3 {
		t.Fatalf("unit = %q, total = %d", result.Unit, result.Total)
	}
	want := "--- slide 2 ---\n\nKardinalitaeten\n\n--- slide 10 ---\n\nZusammenfassung"
	if result.Text != want {
		t.Fatalf("got %q, want %q", result.Text, want)
	}

	// The whole deck follows the same order.
	whole, err := Text(path, "", "folien.pptx", "")
	if err != nil {
		t.Fatal(err)
	}
	if whole.Text != "Titel\nKardinalitaeten\nZusammenfassung" {
		t.Fatalf("the deck came out in the wrong order: %q", whole.Text)
	}
}

func TestPagesRefuseAFileWithoutThem(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notes.md")
	if err := os.WriteFile(path, []byte("# Notes"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Pages(path, "text/markdown", "notes.md", "", []Range{{1, 1}}); !errors.Is(err, ErrNoPages) {
		t.Fatalf("a markdown file has no pages, got %v", err)
	}
}

func writePPTX(t *testing.T, path string, slides map[int]string) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	archive := zip.NewWriter(file)
	for number, line := range slides {
		part, err := archive.Create(fmt.Sprintf("ppt/slides/slide%d.xml", number))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fmt.Fprintf(part, `<p:sld><a:t>%s</a:t></p:sld>`, line); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
}
