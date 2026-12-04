package extract

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/ledongthuc/pdf"
)

// ErrPDFPassword marks a pdf that is locked. The message is the hint the caller
// gets handed, so it says what to do next: the password is often written on the
// course page, which the sync keeps as moodle_text.md.
var ErrPDFPassword = errors.New("this pdf is password protected: call extract_text again with " +
	"the password - a course often notes it on its Moodle page, see moodle_text.md in the " +
	"original area")

// pdfText prefers pdftotext, which keeps the words apart. The Go library drops
// the spaces between them on many documents, and a text without spaces is
// neither searchable nor readable; it stays as the fallback for an image the
// tool is not installed with.
func pdfText(path, password string) (Result, error) {
	text, err := pdftotext(path, password)
	if err == nil && strings.TrimSpace(text) != "" {
		return Result{Text: strings.TrimSpace(text), Extractor: "pdftotext"}, nil
	}
	if errors.Is(err, ErrPDFPassword) {
		// The fallback cannot open an encrypted file either, and its error says
		// nothing about a password.
		return Result{}, err
	}
	return pdfLibraryText(path)
}

func pdftotext(path, password string) (string, error) {
	binary, err := exec.LookPath("pdftotext")
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	// -layout keeps columns and tables readable, "-" writes to stdout.
	args := []string{"-layout", "-enc", "UTF-8"}
	if password != "" {
		args = append(args, "-upw", password, "-opw", password)
	}
	out, err := exec.CommandContext(ctx, binary, append(args, path, "-")...).Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && bytes.Contains(bytes.ToLower(exit.Stderr), []byte("password")) {
			return "", ErrPDFPassword
		}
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
