package api

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"testing"
)

func TestModuleZipHoldsEveryFileInItsAreaFolder(t *testing.T) {
	app := testApp(t)
	for _, title := range []string{"Sheet 1", "Sheet 2"} {
		if code, body := call(t, app, http.MethodPost, "/api/modules/1/markdown", "write",
			`{"area":"exercises","title":"`+title+`","body_md":"## `+title+`"}`); code != http.StatusCreated {
			t.Fatalf("create: %d %s", code, body)
		}
	}

	// A whole module in one request needs the token, not just a reader.
	if code, _ := call(t, app, http.MethodGet, "/api/modules/1/zip", "read", ""); code != http.StatusForbidden {
		t.Fatalf("zip for a reader: %d", code)
	}
	code, body := call(t, app, http.MethodGet, "/api/modules/1/zip", "write", "")
	if code != http.StatusOK {
		t.Fatalf("zip: %d %s", code, body)
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range zr.File {
		r, _ := f.Open()
		raw, _ := io.ReadAll(r)
		r.Close()
		got[f.Name] = string(raw)
	}
	if got["Exercises/sheet-1.md"] != "## Sheet 1" || got["Exercises/sheet-2.md"] != "## Sheet 2" {
		t.Fatalf("unexpected zip content %v", got)
	}
}

func TestUniqueNameCountsUp(t *testing.T) {
	taken := map[string]bool{}
	for _, want := range []string{"A/x.pdf", "A/x (2).pdf", "A/x (3).pdf"} {
		if got := uniqueName(taken, "A/x.pdf"); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
	if got := uniqueName(map[string]bool{"A/x": true}, "A/x"); got != "A/x (2)" {
		t.Fatalf("no extension: %q", got)
	}
}
