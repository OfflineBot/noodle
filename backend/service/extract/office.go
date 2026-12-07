package extract

import (
	"archive/zip"
	"encoding/xml"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
)

// officeText reads the XML parts of an OOXML file whose names start with one of
// the given prefixes and returns their character data.
func officeText(path string, partPrefixes []string, extractor string) (Result, error) {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return Result{}, fmt.Errorf("open %s container: %w", extractor, err)
	}
	defer archive.Close()

	names := make([]string, 0, len(archive.File))
	for _, f := range archive.File {
		for _, prefix := range partPrefixes {
			if strings.HasPrefix(f.Name, prefix) && strings.HasSuffix(f.Name, ".xml") {
				names = append(names, f.Name)
				break
			}
		}
	}
	sort.Slice(names, func(i, j int) bool {
		left, right := trailingNumber(names[i]), trailingNumber(names[j])
		if left != right && left != 0 && right != 0 {
			return left < right
		}
		return names[i] < names[j]
	})

	var out strings.Builder
	for _, name := range names {
		file, err := archive.Open(name)
		if err != nil {
			return Result{}, fmt.Errorf("open part %s: %w", name, err)
		}
		raw, err := io.ReadAll(file)
		file.Close()
		if err != nil {
			return Result{}, fmt.Errorf("read part %s: %w", name, err)
		}
		out.WriteString(stripXML(string(raw)))
		out.WriteString("\n")
	}
	return Result{Text: strings.TrimSpace(out.String()), Extractor: extractor}, nil
}

// trailingNumber reads the number an OOXML part name ends on, the 12 of
// ppt/slides/slide12.xml, and 0 when it has none. Slides have to be ordered by
// it: by name, slide10 comes before slide2.
func trailingNumber(name string) int {
	digits, found := strings.CutSuffix(name, ".xml")
	if !found {
		return 0
	}
	start := len(digits)
	for start > 0 && digits[start-1] >= '0' && digits[start-1] <= '9' {
		start--
	}
	number, err := strconv.Atoi(digits[start:])
	if err != nil || number < 1 {
		return 0
	}
	return number
}

func partNumber(name, prefix string) int {
	if !strings.HasPrefix(name, prefix) {
		return 0
	}
	return trailingNumber(name)
}

// stripXML keeps only the character data of an XML or HTML document.
func stripXML(raw string) string {
	decoder := xml.NewDecoder(strings.NewReader(raw))
	decoder.Strict = false
	decoder.AutoClose = xml.HTMLAutoClose
	decoder.Entity = xml.HTMLEntity

	var out strings.Builder
	skip := 0
	for {
		token, err := decoder.Token()
		if err != nil {
			break
		}
		switch t := token.(type) {
		case xml.StartElement:
			switch strings.ToLower(t.Name.Local) {
			case "script", "style":
				skip++
			}
		case xml.EndElement:
			switch strings.ToLower(t.Name.Local) {
			case "script", "style":
				if skip > 0 {
					skip--
				}
			}
		case xml.CharData:
			if skip > 0 {
				continue
			}
			text := strings.TrimSpace(string(t))
			if text != "" {
				out.WriteString(text)
				out.WriteString(" ")
			}
		}
	}
	return strings.Join(strings.Fields(out.String()), " ")
}
