package api

import "testing"

// A Moodle file name must not steer where it lands in the zip.
func TestEntryNameStaysOneSegment(t *testing.T) {
	cases := map[string]string{
		"Skript.pdf":          "Skript.pdf",
		"../../etc/passwd":    "passwd",
		`..\..\windows\x.pdf`: "x.pdf",
		"a/b/c.pdf":           "c.pdf",
		"...":                 "datei",
		"":                    "datei",
	}
	for in, want := range cases {
		if got := entryName(in); got != want {
			t.Errorf("entryName(%q) = %q, want %q", in, got, want)
		}
	}
}
