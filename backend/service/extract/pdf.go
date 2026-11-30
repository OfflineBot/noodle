package extract

import (
	"fmt"
	"strings"

	"github.com/ledongthuc/pdf"
)

func pdfText(path string) (Result, error) {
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
