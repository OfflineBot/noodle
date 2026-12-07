package extract

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/ledongthuc/pdf"
)

// ErrNoPages marks a file that has nothing to page through: a text, a markdown
// file or a docx is read whole, only a pdf and a slide deck are numbered.
var ErrNoPages = errors.New("this file has no pages or slides to pick from; read it with get_file_text")

// Range is a span of pages or slides, counted from 1 with both ends included.
type Range struct {
	First int
	Last  int
}

// PageText is the text of the pages that were asked for, labelled page by page.
type PageText struct {
	Text  string
	Unit  string
	Total int
}

// ParseRanges reads a spec like "7", "12-18" or "3,7,12-14". A span whose end
// lies past the document is cut down to it later, so "90-999" means "to the end".
func ParseRanges(spec string) ([]Range, error) {
	var out []Range
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		first, last, span := strings.Cut(part, "-")
		from, err := pageNumber(first)
		if err != nil {
			return nil, err
		}
		to := from
		if span {
			if to, err = pageNumber(last); err != nil {
				return nil, err
			}
		}
		if to < from {
			from, to = to, from
		}
		out = append(out, Range{First: from, Last: to})
	}
	if len(out) == 0 {
		return nil, errors.New(`no pages given: ask for one like "7", a span like "12-18" or a list like "3,7,12-14"`)
	}
	return out, nil
}

func pageNumber(raw string) (int, error) {
	number, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || number < 1 {
		return 0, fmt.Errorf("%q is not a page number", strings.TrimSpace(raw))
	}
	return number, nil
}

// Pages reads single pages or slides out of a document and writes nothing. It
// is how a file too long to read at once is worked through, and how a file over
// the size limit is read at all.
func Pages(path, mime, filename, password string, ranges []Range) (PageText, error) {
	switch docType(mime, filename) {
	case "pdf":
		return pdfPages(path, password, ranges)
	case "pptx":
		return pptxSlides(path, ranges)
	default:
		return PageText{}, ErrNoPages
	}
}

func pdfPages(path, password string, ranges []Range) (PageText, error) {
	total, err := pdfPageCount(path, password)
	if err != nil {
		return PageText{}, err
	}
	out := PageText{Unit: "page", Total: total}
	var text strings.Builder
	for _, r := range clamp(ranges, total) {
		raw, err := pdfRangeText(path, password, r)
		if err != nil {
			return PageText{}, err
		}
		// pdftotext separates its pages with a form feed and ends on one.
		for i, page := range strings.Split(raw, "\f") {
			if r.First+i > r.Last {
				break
			}
			writePage(&text, out.Unit, r.First+i, page)
		}
	}
	out.Text = strings.TrimSpace(text.String())
	return out, nil
}

func pdfRangeText(path, password string, r Range) (string, error) {
	binary, err := exec.LookPath("pdftotext")
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	args := []string{"-layout", "-enc", "UTF-8", "-f", strconv.Itoa(r.First), "-l", strconv.Itoa(r.Last)}
	if password != "" {
		args = append(args, "-upw", password, "-opw", password)
	}
	out, err := exec.CommandContext(ctx, binary, append(args, path, "-")...).Output()
	if err != nil {
		if locked(err) {
			return "", ErrPDFPassword
		}
		return "", fmt.Errorf("pdftotext: %w", err)
	}
	return string(out), nil
}

// pdfPageCount asks pdfinfo, which also reads an encrypted file with its
// password; the library is the fallback and cannot open one.
func pdfPageCount(path, password string) (int, error) {
	if binary, err := exec.LookPath("pdfinfo"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()

		args := []string{}
		if password != "" {
			args = append(args, "-upw", password, "-opw", password)
		}
		out, err := exec.CommandContext(ctx, binary, append(args, path)...).Output()
		if locked(err) {
			return 0, ErrPDFPassword
		}
		if err == nil {
			for _, line := range strings.Split(string(out), "\n") {
				if rest, found := strings.CutPrefix(line, "Pages:"); found {
					if count, err := strconv.Atoi(strings.TrimSpace(rest)); err == nil {
						return count, nil
					}
				}
			}
		}
	}
	file, reader, err := pdf.Open(path)
	if err != nil {
		return 0, fmt.Errorf("open pdf: %w", err)
	}
	defer file.Close()
	return reader.NumPage(), nil
}

func pptxSlides(path string, ranges []Range) (PageText, error) {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return PageText{}, fmt.Errorf("open pptx container: %w", err)
	}
	defer archive.Close()

	slides := map[int]*zip.File{}
	highest := 0
	for _, f := range archive.File {
		number := partNumber(f.Name, "ppt/slides/slide")
		if number == 0 {
			continue
		}
		slides[number] = f
		if number > highest {
			highest = number
		}
	}
	out := PageText{Unit: "slide", Total: len(slides)}
	var text strings.Builder
	for _, r := range clamp(ranges, highest) {
		for number := r.First; number <= r.Last; number++ {
			slide, found := slides[number]
			if !found {
				continue
			}
			raw, err := readPart(slide)
			if err != nil {
				return PageText{}, err
			}
			writePage(&text, out.Unit, number, stripXML(raw))
		}
	}
	out.Text = strings.TrimSpace(text.String())
	return out, nil
}

func readPart(f *zip.File) (string, error) {
	file, err := f.Open()
	if err != nil {
		return "", fmt.Errorf("open part %s: %w", f.Name, err)
	}
	defer file.Close()
	raw, err := io.ReadAll(file)
	if err != nil {
		return "", fmt.Errorf("read part %s: %w", f.Name, err)
	}
	return string(raw), nil
}

// writePage labels every page, so a summary can say which slide it came from. A
// page that holds only a picture says so instead of coming back as a gap.
func writePage(out *strings.Builder, unit string, number int, text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		text = "(no text on this " + unit + ": a picture or a diagram)"
	}
	fmt.Fprintf(out, "--- %s %d ---\n\n%s\n\n", unit, number, text)
}

// clamp cuts the spans down to what the document holds, so "90-999" ends at the
// last page instead of failing.
func clamp(ranges []Range, total int) []Range {
	out := make([]Range, 0, len(ranges))
	for _, r := range ranges {
		if r.First > total {
			continue
		}
		if r.Last > total {
			r.Last = total
		}
		out = append(out, r)
	}
	return out
}

func locked(err error) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && strings.Contains(strings.ToLower(string(exit.Stderr)), "password")
}
