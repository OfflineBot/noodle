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

// OCR reads a photographed or scanned page on request.
func OCR(path string) (Result, error) { return ocrText(path) }

// IsImage reports whether this file is shown and read as a picture.
func IsImage(mime, filename string) bool { return docType(mime, filename) == "image" }

// Text extracts the text of the file at path, choosing the extractor by file type.
// The password is only used by an encrypted pdf and is empty for everything else.
func Text(path, mime, filename, password string) (Result, error) {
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
		return pdfText(path, password)
	case "docx":
		return officeText(path, []string{"word/document.xml"}, "docx")
	case "pptx":
		return officeText(path, []string{"ppt/slides/slide"}, "pptx")
	case "image":
		// An image is kept as an image: OCR on a lecture photo reads worse than
		// a model looking at the picture, so it only runs when asked for.
		return Result{}, ErrUnsupported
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
