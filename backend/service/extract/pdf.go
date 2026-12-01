package extract

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/ledongthuc/pdf"
)

// pdfText prefers pdftotext, which keeps the words apart. The Go library drops
// the spaces between them on many documents, and a text without spaces is
// neither searchable nor readable; it stays as the fallback for an image the
// tool is not installed with.
func pdfText(path string) (Result, error) {
	if text, err := pdftotext(path); err == nil && strings.TrimSpace(text) != "" {
		return Result{Text: strings.TrimSpace(text), Extractor: "pdftotext"}, nil
	}
	return pdfLibraryText(path)
}

func pdftotext(path string) (string, error) {
	binary, err := exec.LookPath("pdftotext")
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	// -layout keeps columns and tables readable, "-" writes to stdout.
	out, err := exec.CommandContext(ctx, binary, "-layout", "-enc", "UTF-8", path, "-").Output()
	if err != nil {
		return "", fmt.Errorf("pdftotext: %w", err)
	}
	return string(out), nil
}

func pdfLibraryText(path string) (Result, error) {
	file, reader, err := pdf.Open(path)
	if err != nil {
		return Result{}, fmt.Errorf("open pdf: %w", err)
	}
	defer file.Close()

	var out strings.Builder
	for i := 1; i <= reader.NumPage(); i++ {
		page := reader.Page(i)
		if page.V.IsNull() {
			continue
		}
		text, err := page.GetPlainText(nil)
		if err != nil {
			continue // a single unreadable page should not lose the whole document
		}
		out.WriteString(text)
		out.WriteString("\n")
	}
	return Result{Text: strings.TrimSpace(out.String()), Extractor: "pdf"}, nil
}
