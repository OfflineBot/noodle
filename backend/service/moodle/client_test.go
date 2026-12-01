package moodle

import (
	"encoding/json"
	"testing"

	lib "github.com/OfflineBot/nicht-libs/moodle"
)

// Moodle calls every page index.html, so without the activity name a course
// looks like fifty files of the same name. The mapping is what fixes that, and
// it runs on what Moodle actually answers.
func TestPagesAreNamedAfterTheirActivity(t *testing.T) {
	answer := `[
	  {"id": 1, "name": "Woche 1", "modules": [
	    {"id": 11, "name": "Organisatorisches", "modname": "page", "contents": [
	      {"filename": "index.html", "fileurl": "https://m/pluginfile.php/1/mod_page/content/index.html",
	       "filesize": 2126, "mimetype": "text/html", "timemodified": 100}
	    ]},
	    {"id": 12, "name": "Kapitel 1 als PDF", "modname": "resource", "contents": [
	      {"filename": "Kapitel_01.pdf", "fileurl": "https://m/pluginfile.php/2/mod_resource/content/Kapitel_01.pdf",
	       "filesize": 500, "mimetype": "application/pdf", "timemodified": 200}
	    ]}
	  ]},
	  {"id": 2, "name": "Woche 2", "modules": [
	    {"id": 13, "name": "Automaten", "modname": "page", "contents": [
	      {"filename": "index.html", "fileurl": "https://m/pluginfile.php/3/mod_page/content/index.html",
	       "filesize": 1891, "mimetype": "text/html", "timemodified": 300},
	      {"filename": "schema.png", "fileurl": "https://m/pluginfile.php/4/mod_page/content/schema.png",
	       "filesize": 900, "mimetype": "image/png", "timemodified": 300}
	    ]},
	    {"id": 14, "name": "Nur ein Label", "modname": "label", "contents": []},
	    {"id": 15, "name": "Ohne Url", "modname": "page", "contents": [
	      {"filename": "index.html", "fileurl": "", "mimetype": "text/html"}
	    ]}
	  ]}
	]`

	var sections []lib.Section
	if err := json.Unmarshal([]byte(answer), &sections); err != nil {
		t.Fatal(err)
	}
	files := filesOf(sections)

	if len(files) != 4 {
		t.Fatalf("files = %d, want the four with a url: %+v", len(files), files)
	}
	want := map[string]string{
		"https://m/pluginfile.php/1/mod_page/content/index.html": "Organisatorisches",
		// A file name that says something keeps it and gets no title.
		"https://m/pluginfile.php/2/mod_resource/content/Kapitel_01.pdf": "",
		// Two files in one activity: the title says which one it is.
		"https://m/pluginfile.php/3/mod_page/content/index.html": "Automaten (index.html)",
		// An image beside the page keeps its own name.
		"https://m/pluginfile.php/4/mod_page/content/schema.png": "",
	}
	for _, f := range files {
		if got, ok := want[f.URL]; !ok {
			t.Errorf("unexpected file %q", f.URL)
		} else if f.Title != got {
			t.Errorf("%s: title = %q, want %q", f.Name, f.Title, got)
		}
	}
}

// The library answers "other" for every text type, which is the one group worth
// telling apart.
func TestDocTypeNamesTheTextKinds(t *testing.T) {
	cases := map[string]string{
		"text/html":                 "html",
		"text/markdown":             "markdown",
		"text/plain":                "text",
		"application/pdf":           "pdf",
		"video/mp4":                 "video",
		"image/png":                 "image",
		"application/zip":           "archive",
		"application/octet-stream":  "other",
		"application/vnd.ms-office": "other",
	}
	for mime, want := range cases {
		if got := DocType(mime, "datei.bin"); got != want {
			t.Errorf("DocType(%q) = %q, want %q", mime, got, want)
		}
	}
}
