// Package extract turns an original file into searchable plain text.
// The original file itself is never modified.
package extract

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

// ErrUnsupported marks a file type we cannot read text from.
var ErrUnsupported = errors.New("no text extractor for this file type")

type Result struct {
	Text      string
	Extractor string
}

// Text extracts the text of the file at path, choosing the extractor by file type.
func Text(path, mime, filename string) (Result, error) {
	switch docType(mime, filename) {
	case "text":
		raw, err := os.ReadFile(path)
		if err != nil {
			return Result{}, fmt.Errorf("read %s: %w", filename, err)
		}
		return Result{Text: string(raw), Extractor: "text"}, nil
	case "html":
		raw, err := os.ReadFile(path)
		if err != nil {
			return Result{}, fmt.Errorf("read %s: %w", filename, err)
		}
		return Result{Text: stripXML(string(raw)), Extractor: "html"}, nil
	case "pdf":
		return pdfText(path)
	case "docx":
		return officeText(path, []string{"word/document.xml"}, "docx")
	case "pptx":
		return officeText(path, []string{"ppt/slides/slide"}, "pptx")
	case "image":
		return ocrText(path)
	default:
		return Result{}, ErrUnsupported
	}
}

func hasSuffix(name string, suffixes ...string) bool {
	for _, suffix := range suffixes {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	return false
}

func docType(mime, filename string) string {
	name := strings.ToLower(filename)
	switch {
	case strings.Contains(mime, "pdf") || strings.HasSuffix(name, ".pdf"):
		return "pdf"
	case strings.Contains(mime, "wordprocessingml") || strings.HasSuffix(name, ".docx"):
		return "docx"
	case strings.Contains(mime, "presentationml") || strings.HasSuffix(name, ".pptx"):
		return "pptx"
	case strings.Contains(mime, "html") || strings.HasSuffix(name, ".html") || strings.HasSuffix(name, ".htm"):
		return "html"
	case strings.HasPrefix(mime, "image/") || hasSuffix(name, ".png", ".jpg", ".jpeg", ".webp", ".tif", ".tiff"):
		return "image"
	case strings.HasPrefix(mime, "text/") || strings.HasSuffix(name, ".txt") || strings.HasSuffix(name, ".md"):
		return "text"
	default:
		return ""
	}
}
