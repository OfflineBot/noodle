package extract

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// ocrText reads the text of a photographed or scanned page, which is how own
// old exams usually arrive. Without tesseract installed the file simply has no
// text; everything else keeps working.
func ocrText(path string) (Result, error) {
	binary, err := exec.LookPath("tesseract")
	if err != nil {
		return Result{}, ErrUnsupported
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	output, err := exec.CommandContext(ctx, binary, path, "stdout", "-l", "deu+eng").Output()
	if err != nil {
		// A missing language pack is the common case; fall back to the default.
		output, err = exec.CommandContext(ctx, binary, path, "stdout").Output()
		if err != nil {
			return Result{}, fmt.Errorf("ocr failed: %w", err)
		}
	}
	return Result{Text: strings.TrimSpace(string(output)), Extractor: "ocr"}, nil
}
