package extract

import (
	"archive/zip"
	"encoding/xml"
	"fmt"
	"io"
	"sort"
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
	sort.Strings(names)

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
