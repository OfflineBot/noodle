package moodle

import (
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	lib "github.com/OfflineBot/nicht-libs/moodle"
)

// CourseText collects what the course page itself says: the summary of each
// section and the text of each activity - the labels, the descriptions, the
// questions a professor writes straight onto the page. None of that is a file,
// so none of it was ever pulled, and a course whose exercises live on the page
// looked empty.
func (c *Client) CourseText(courseID int) (string, error) {
	var text string
	err := c.call(func(baseURL, token string) error {
		raw, err := lib.CallAPI(baseURL, token, "core_course_get_contents", url.Values{
			"courseid": {strconv.Itoa(courseID)},
		})
		if err != nil {
			return err
		}
		var sections []lib.Section
		if err := json.Unmarshal(raw, &sections); err != nil {
			return fmt.Errorf("parse contents of course %d: %w", courseID, err)
		}
		text = textOf(sections)
		return nil
	})
	return text, err
}

func textOf(sections []lib.Section) string {
	var out strings.Builder
	for _, section := range sections {
		body := plain(section.Summary)
		parts := activityText(section.Modules)
		if body == "" && len(parts) == 0 {
			continue
		}
		if name := strings.TrimSpace(section.Name); name != "" {
			fmt.Fprintf(&out, "## %s\n\n", name)
		}
		if body != "" {
			out.WriteString(body + "\n\n")
		}
		for _, part := range parts {
			out.WriteString(part)
		}
	}
	return strings.TrimSpace(out.String())
}

func activityText(activities []lib.Module) []string {
	var parts []string
	for _, activity := range activities {
		body := plain(activity.Description)
		// A page carries its own body inline; it is the same text the file of
		// that page holds, so one of them is enough and this one needs no
		// download.
		for _, f := range activity.Contents {
			if f.Type == "content" && f.Fileurl == "" {
				if inline := plain(f.Content); inline != "" {
					body = strings.TrimSpace(body + "\n\n" + inline)
				}
			}
		}
		if body == "" {
			continue
		}
		part := ""
		if name := strings.TrimSpace(activity.Name); name != "" {
			part = "### " + name + "\n\n"
		}
		parts = append(parts, part+body+"\n\n")
	}
	return parts
}

var (
	breaks  = regexp.MustCompile(`(?i)<(br|/p|/div|/h[1-6]|/li|/tr)\s*/?>`)
	bullets = regexp.MustCompile(`(?i)<li\s*[^>]*>`)
	tags    = regexp.MustCompile(`<[^>]*>`)
	blank   = regexp.MustCompile(`\n{3,}`)
	spaces  = regexp.MustCompile(`[ \t]+`)
)

// plain turns the HTML Moodle stores into something readable: the line breaks
// it carries become line breaks, list items become dashes, and the rest of the
// markup goes. It is deliberately not a converter - what matters is that the
// words are there and can be searched.
func plain(markup string) string {
	if strings.TrimSpace(markup) == "" {
		return ""
	}
	text := breaks.ReplaceAllString(markup, "\n")
	text = bullets.ReplaceAllString(text, "\n- ")
	text = tags.ReplaceAllString(text, "")
	text = html.UnescapeString(text)
	text = strings.ReplaceAll(text, " ", " ")

	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(spaces.ReplaceAllString(strings.TrimSpace(line), " "), " ")
	}
	return strings.TrimSpace(blank.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
}
