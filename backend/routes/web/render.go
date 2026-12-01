package web

import (
	"bytes"
	"fmt"
	"html/template"
	"strings"
	"time"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

// markdown keeps raw HTML escaped, so agent generated content cannot inject scripts.
var markdown = goldmark.New(goldmark.WithExtensions(extension.GFM))

// Markdown is also registered as the template function "md".
func Markdown(source string) template.HTML { return renderMarkdown(source) }

// Size formats a file size for the frontend.
func Size(bytes int64) string {
	switch {
	case bytes >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(bytes)/(1<<20))
	case bytes >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(bytes)/(1<<10))
	default:
		return fmt.Sprintf("%d B", bytes)
	}
}

// Mark escapes a search snippet and wraps the searched terms in <mark>,
// registered as the template function "mark".
func Mark(snippet, query string) template.HTML {
	escaped := template.HTMLEscapeString(snippet)
	for _, term := range strings.Fields(query) {
		term = template.HTMLEscapeString(term)
		if len(term) < 2 {
			continue
		}
		escaped = wrapFolded(escaped, term)
	}
	return template.HTML(escaped)
}

// wrapFolded wraps every case insensitive occurrence of term, keeping the text
// as it was written.
func wrapFolded(text, term string) string {
	var out strings.Builder
	lowerText, lowerTerm := strings.ToLower(text), strings.ToLower(term)
	for {
		at := strings.Index(lowerText, lowerTerm)
		if at < 0 {
			out.WriteString(text)
			return out.String()
		}
		out.WriteString(text[:at])
		out.WriteString("<mark>")
		out.WriteString(text[at : at+len(term)])
		out.WriteString("</mark>")
		text, lowerText = text[at+len(term):], lowerText[at+len(term):]
	}
}

// When formats one of the stored UTC timestamps in local time, registered as the
// template function "when": today's times as a clock, older ones with the date.
func When(stored string) string {
	at, err := time.Parse(time.DateTime, stored)
	if err != nil {
		return stored
	}
	local := at.UTC().In(time.Local)
	if local.YearDay() == time.Now().YearDay() && local.Year() == time.Now().Year() {
		return local.Format("15:04")
	}
	return local.Format("02.01. 15:04")
}

func renderMarkdown(source string) template.HTML {
	var out bytes.Buffer
	if err := markdown.Convert([]byte(source), &out); err != nil {
		return template.HTML(template.HTMLEscapeString(source))
	}
	return template.HTML(out.String())
}
