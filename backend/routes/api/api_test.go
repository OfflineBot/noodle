package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/OfflineBot/noodle/backend/service/content"
	"github.com/OfflineBot/noodle/backend/service/filestore"
	"github.com/OfflineBot/noodle/backend/service/moodle"
	syncsvc "github.com/OfflineBot/noodle/backend/service/sync"
	"github.com/OfflineBot/noodle/backend/store"
)

// stubSource stands in for Moodle: these tests never sync, they only need a
// source the services can hold on to.
type stubSource struct{}

func (stubSource) Courses() ([]moodle.Course, error) { return nil, nil }
func (stubSource) Files(int) ([]moodle.File, error)  { return nil, nil }
func (stubSource) CourseText(int) (string, error)    { return "", nil }
func (stubSource) Download(moodle.File) (io.ReadCloser, error) {
	return nil, errors.New("no downloads in tests")
}

// testApp mounts the API the way the router does, with the same token rules.
func testApp(t *testing.T) *fiber.App {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	files, err := filestore.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpsertModule(db, 1, "Datenbanken", "DB", "WiSe 2026/2027", true); err != nil {
		t.Fatal(err)
	}

	source := stubSource{}
	app := fiber.New()
	group := app.Group("/api", func(c *fiber.Ctx) error {
		token := strings.TrimPrefix(c.Get(fiber.HeaderAuthorization), "Bearer ")
		readOnly := c.Method() == fiber.MethodGet || c.Method() == fiber.MethodHead
		switch {
		case token == "write":
			// Mirrors the real middleware: the token means full access.
			c.Locals(FullAccess, true)
			return c.Next()
		case token == "read" && readOnly:
			return c.Next()
		case token == "read":
			return fiber.NewError(fiber.StatusForbidden, "read token")
		default:
			return fiber.NewError(fiber.StatusUnauthorized, "no token")
		}
	})
	Register(group, &Handler{
		DB:              db,
		Files:           files,
		Content:         content.New(db, files),
		Sync:            syncsvc.New(db, source, files),
		Account:         moodle.NewAccount(db, "write"),
		Moodle:          moodle.NewClient(moodle.NewAccount(db, "write")),
		DefaultInterval: 30 * time.Minute,
	})
	return app
}

func call(t *testing.T, app *fiber.App, method, path, token, body string) (int, []byte) {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := app.Test(request, 5000)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(response.Body)
	return response.StatusCode, raw
}

func TestTokensGuardTheAPI(t *testing.T) {
	app := testApp(t)

	if code, _ := call(t, app, http.MethodGet, "/api/modules", "", ""); code != http.StatusUnauthorized {
		t.Fatalf("without a token: %d", code)
	}
	if code, _ := call(t, app, http.MethodGet, "/api/modules", "read", ""); code != http.StatusOK {
		t.Fatalf("read token on GET: %d", code)
	}
	if code, _ := call(t, app, http.MethodPost, "/api/modules/1/markdown", "read",
		`{"area":"ai","title":"x","body_md":"y"}`); code != http.StatusForbidden {
		t.Fatalf("read token on POST: %d", code)
	}
}

func TestMarkdownFileLifecycleOverHTTP(t *testing.T) {
	app := testApp(t)

	code, body := call(t, app, http.MethodPost, "/api/modules/1/markdown", "write",
		`{"area":"exercises","title":"Sheet 1","body_md":"## Task 1","generated_by":"agent","is_ai":true,"source_files":[]}`)
	if code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, body)
	}
	var created struct{ ID int }
	if err := json.Unmarshal(body, &created); err != nil || created.ID == 0 {
		t.Fatalf("create body %s", body)
	}

	code, body = call(t, app, http.MethodGet, "/api/modules/1/files?area=exercises", "read", "")
	if code != http.StatusOK {
		t.Fatalf("list: %d", code)
	}
	var files []store.File
	if err := json.Unmarshal(body, &files); err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Filename != "sheet-1.md" || !files[0].IsAI {
		t.Fatalf("unexpected files %+v", files)
	}

	code, body = call(t, app, http.MethodGet, "/api/files/1/text", "read", "")
	if code != http.StatusOK || !strings.Contains(string(body), "Task 1") {
		t.Fatalf("text: %d %s", code, body)
	}

	code, body = call(t, app, http.MethodGet, "/api/search?q=Task", "read", "")
	if code != http.StatusOK || !strings.Contains(string(body), "sheet-1.md") {
		t.Fatalf("search: %d %s", code, body)
	}

	if code, body = call(t, app, http.MethodDelete, "/api/files/1", "write", ""); code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", code, body)
	}
	code, body = call(t, app, http.MethodGet, "/api/modules/1/files", "read", "")
	if code != http.StatusOK || strings.Contains(string(body), "sheet-1.md") {
		t.Fatalf("file still listed: %s", body)
	}
}

func TestOriginalAreaIsNotWritableOverHTTP(t *testing.T) {
	app := testApp(t)
	code, body := call(t, app, http.MethodPost, "/api/modules/1/markdown", "write",
		`{"area":"original","title":"x","body_md":"y"}`)
	if code != http.StatusBadRequest {
		t.Fatalf("writing the original area: %d %s", code, body)
	}
}

func TestDescriptionAndSyncEndpoints(t *testing.T) {
	app := testApp(t)

	if code, body := call(t, app, http.MethodPut, "/api/modules/1/description", "write",
		`{"markdown":"# Exam\n90 min"}`); code != http.StatusNoContent {
		t.Fatalf("description: %d %s", code, body)
	}
	code, body := call(t, app, http.MethodGet, "/api/modules/1", "read", "")
	if code != http.StatusOK || !strings.Contains(string(body), "90 min") {
		t.Fatalf("module: %d %s", code, body)
	}

	if code, body := call(t, app, http.MethodPut, "/api/settings", "write",
		`{"sync_interval_minutes":45,"max_file_mb":20}`); code != http.StatusNoContent {
		t.Fatalf("settings: %d %s", code, body)
	}
	// Below the floor the setting is refused, not silently lifted.
	if code, _ := call(t, app, http.MethodPut, "/api/settings", "write",
		`{"sync_interval_minutes":5}`); code != http.StatusBadRequest {
		t.Fatalf("5 minutes was accepted: %d", code)
	}
	code, body = call(t, app, http.MethodGet, "/api/settings", "read", "")
	if code != http.StatusOK || !strings.Contains(string(body), `"max_file_mb":20`) {
		t.Fatalf("settings read back: %d %s", code, body)
	}
	code, body = call(t, app, http.MethodGet, "/api/sync", "read", "")
	if code != http.StatusOK || !strings.Contains(string(body), `"interval_minutes":45`) {
		t.Fatalf("sync status: %d %s", code, body)
	}
	if code, body := call(t, app, http.MethodPost, "/api/sync", "write", ""); code != http.StatusAccepted {
		t.Fatalf("sync start: %d %s", code, body)
	}
}

func TestMoodleStatusNeverCarriesAPassword(t *testing.T) {
	app := testApp(t)

	code, body := call(t, app, http.MethodGet, "/api/moodle", "read", "")
	if code != http.StatusOK {
		t.Fatalf("moodle status: %d %s", code, body)
	}
	for _, field := range []string{"password", "token"} {
		if strings.Contains(string(body), field) {
			t.Fatalf("status mentions %q: %s", field, body)
		}
	}

	// A login that cannot be verified must not be stored.
	code, _ = call(t, app, http.MethodPut, "/api/moodle", "write",
		`{"base_url":"https://moodle.invalid.test","email":"me@example.de","password":"pw"}`)
	if code != http.StatusBadRequest {
		t.Fatalf("unverifiable login: %d", code)
	}
	_, body = call(t, app, http.MethodGet, "/api/moodle", "read", "")
	if !strings.Contains(string(body), `"configured":false`) {
		t.Fatalf("status after failed save: %s", body)
	}
}

func TestArchiveMovesAModuleAndBack(t *testing.T) {
	app := testApp(t)
	if code, body := call(t, app, http.MethodPut, "/api/modules/1/archived", "write", `{"archived":true}`); code != http.StatusNoContent {
		t.Fatalf("archive: %d %s", code, body)
	}
	if _, body := call(t, app, http.MethodGet, "/api/modules/1", "read", ""); !strings.Contains(string(body), `"archived":true`) {
		t.Fatalf("module not archived: %s", body)
	}
	call(t, app, http.MethodPut, "/api/modules/1/archived", "write", `{"archived":false}`)
	if _, body := call(t, app, http.MethodGet, "/api/modules/1", "read", ""); !strings.Contains(string(body), `"archived":false`) {
		t.Fatalf("module still archived: %s", body)
	}
	if code, _ := call(t, app, http.MethodPut, "/api/modules/99/archived", "write", `{"archived":true}`); code != http.StatusNotFound {
		t.Fatalf("unknown module: %d", code)
	}
}

// Users: reading is open, writing needs the token, and writing creates them.
func TestUserDocumentsOverREST(t *testing.T) {
	app := testApp(t)

	if code, _ := call(t, app, http.MethodPut, "/api/users/Leon", "read",
		`{"markdown":"x"}`); code != http.StatusForbidden {
		t.Fatalf("a reader must not write a user: %d", code)
	}
	code, body := call(t, app, http.MethodPut, "/api/users/Leon", "write",
		`{"markdown":"# Semester 3"}`)
	if code != http.StatusOK {
		t.Fatalf("write: %d %s", code, body)
	}

	if code, body = call(t, app, http.MethodGet, "/api/users/leon", "read", ""); code != http.StatusOK ||
		!strings.Contains(string(body), "Semester 3") {
		t.Fatalf("read without case: %d %s", code, body)
	}
	if code, body = call(t, app, http.MethodGet, "/api/users", "read", ""); code != http.StatusOK ||
		!strings.Contains(string(body), `"username":"Leon"`) {
		t.Fatalf("list: %d %s", code, body)
	}
	if code, _ = call(t, app, http.MethodGet, "/api/users/nobody", "read", ""); code != http.StatusNotFound {
		t.Fatalf("unknown user: %d", code)
	}
	if code, _ = call(t, app, http.MethodDelete, "/api/users/LEON", "write", ""); code != http.StatusNoContent {
		t.Fatalf("delete: %d", code)
	}
}
