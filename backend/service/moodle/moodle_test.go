package moodle

import (
	"strings"
	"testing"

	lib "github.com/OfflineBot/nicht-libs/moodle"
)

// The text of the course page is HTML; what matters is that the words survive
// and can be searched.
func TestPlainAndTextOf(t *testing.T) {
	sections := []lib.Section{{
		Name:    "Woche 1",
		Summary: "<p>Lest <b>Kapitel&nbsp;3</b>.</p>",
		Modules: []lib.Module{
			{Name: "BSBS-Fragen", Description: "<ul><li>Was ist ein Black Swan?</li><li>Nennen Sie zwei.</li></ul>"},
			{Name: "Skript", Description: "", Contents: []lib.File{{Filename: "skript.pdf", Fileurl: "https://moodle/skript.pdf"}}},
			{Name: "Seite", Contents: []lib.File{{Type: "content", Content: "<p>Inline-Text</p>"}}},
		},
	}, {
		Name:    "Leer",
		Modules: []lib.Module{{Name: "Nur eine Datei", Contents: []lib.File{{Filename: "a.pdf", Fileurl: "u"}}}},
	}}

	text := textOf(sections)
	for _, want := range []string{"## Woche 1", "Lest Kapitel 3.", "### BSBS-Fragen",
		"- Was ist ein Black Swan?", "- Nennen Sie zwei.", "### Seite", "Inline-Text"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	// A section with nothing but files has no text of its own.
	if strings.Contains(text, "## Leer") || strings.Contains(text, "Nur eine Datei") {
		t.Errorf("a file-only section was written:\n%s", text)
	}
	if strings.Contains(text, "<") {
		t.Errorf("markup left over:\n%s", text)
	}
}

// Moodle does not always send a type, and then the name has to say it.
func TestDocTypeFallsBackToTheName(t *testing.T) {
	cases := []struct{ mime, name, want string }{
		{"application/pdf", "a.pdf", "pdf"},
		{"text/plain", "ET01.txt", "text"},
		{"", "ET01.txt", "text"},
		{"application/octet-stream", "UC-Template.txt", "text"},
		{"", "notizen.md", "markdown"},
		{"", "seite.html", "html"},
		{"", "irgendwas.bin", "other"},
		{"", "", "other"},
	}
	for _, c := range cases {
		if got := DocType(c.mime, c.name); got != c.want {
			t.Errorf("DocType(%q, %q) = %q, want %q", c.mime, c.name, got, c.want)
		}
	}
}
