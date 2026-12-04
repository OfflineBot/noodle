package extract

import (
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// An image keeps no text by itself; OCR only runs when it is asked for.
func TestImagesCarryNoTextUntilOCRIsAskedFor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "altklausur.png")
	writeBlankPNG(t, path)

	if _, err := Text(path, "image/png", "altklausur.png", ""); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("automatic extraction of an image must be refused, got %v", err)
	}
}

// TestOCRRunsOnRequest covers the path an old exam photo takes when the user
// asks for its text: the recognition itself is tesseract's job, the wiring ours.
func TestOCRRunsOnRequest(t *testing.T) {
	if _, err := exec.LookPath("tesseract"); err != nil {
		t.Skip("tesseract is not installed")
	}

	path := filepath.Join(t.TempDir(), "altklausur.png")
	writeBlankPNG(t, path)

	result, err := OCR(path)
	if err != nil {
		t.Fatal(err)
	}
	if result.Extractor != "ocr" {
		t.Fatalf("extractor = %q, want ocr", result.Extractor)
	}
	if strings.Contains(result.Text, "Error") {
		t.Fatalf("ocr text = %q", result.Text)
	}
}

func TestImageIsRecognisedByTypeAndExtension(t *testing.T) {
	for _, name := range []string{"scan.png", "foto.jpg", "page.tiff"} {
		if got := docType("", name); got != "image" {
			t.Errorf("docType(%q) = %q", name, got)
		}
	}
	if got := docType("image/jpeg", "upload"); got != "image" {
		t.Errorf("docType by mime = %q", got)
	}
}

func writeBlankPNG(t *testing.T, path string) {
	t.Helper()
	canvas := image.NewRGBA(image.Rect(0, 0, 600, 200))
	for x := 0; x < 600; x++ {
		for y := 0; y < 200; y++ {
			canvas.Set(x, y, color.White)
		}
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, canvas); err != nil {
		t.Fatal(err)
	}
}
