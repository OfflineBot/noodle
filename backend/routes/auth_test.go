package routes

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"

	"github.com/OfflineBot/noodle/backend/config"
	"github.com/OfflineBot/noodle/backend/service/content"
	"github.com/OfflineBot/noodle/backend/service/filestore"
	"github.com/OfflineBot/noodle/backend/service/moodle"
	syncsvc "github.com/OfflineBot/noodle/backend/service/sync"
	"github.com/OfflineBot/noodle/backend/store"
)

type stubSource struct{}

func (stubSource) Courses() ([]moodle.Course, error) { return nil, nil }
func (stubSource) Files(int) ([]moodle.File, error)  { return nil, nil }
func (stubSource) Download(moodle.File) (io.ReadCloser, error) {
	return nil, fiber.ErrNotImplemented
}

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
	cfg := config.Config{
		ReadToken:        "read",
		WriteToken:       "write",
		FrontendPassword: "pw",
		FrontendDir:      t.TempDir(),
		CORSOrigins:      []string{"http://localhost:5173"},
	}
	account := moodle.NewAccount(db, cfg.WriteToken)
	app := fiber.New()
	Register(app, Deps{
		Cfg:     cfg,
		Version: "test",
		DB:      db,
		Files:   files,
		Content: content.New(db, files),
		Sync:    syncsvc.New(db, stubSource{}, files),
		Account: account,
		Moodle:  moodle.NewClient(account),
	})
	return app
}

func call(t *testing.T, app *fiber.App, method, path string, headers map[string]string, body string) (int, []byte) {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := app.Test(request, -1)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, raw
}

// A frontend of its own logs in with the password and uses the token it gets as
// its bearer token from then on.
func TestLoginReturnsASessionTokenThatWorksOnTheAPI(t *testing.T) {
	app := testApp(t)

	status, raw := call(t, app, http.MethodPost, "/api/login", nil, `{"password":"pw"}`)
	if status != http.StatusOK {
		t.Fatalf("login = %d %s", status, raw)
	}
	var out struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.Token == "" {
		t.Fatalf("login body = %s (%v)", raw, err)
	}

	session := map[string]string{"Authorization": "Bearer " + out.Token}
	if status, raw = call(t, app, http.MethodGet, "/api/modules", session, ""); status != http.StatusOK {
		t.Fatalf("reading with a session token = %d %s", status, raw)
	}
	// A session may write, which is what the frontend needs.
	status, raw = call(t, app, http.MethodPut, "/api/general", session, `{"markdown":"# Exams"}`)
	if status != http.StatusNoContent {
		t.Fatalf("writing with a session token = %d %s", status, raw)
	}
	if status, raw = call(t, app, http.MethodGet, "/api/general", session, ""); status != http.StatusOK ||
		!strings.Contains(string(raw), "Exams") {
		t.Fatalf("general = %d %s", status, raw)
	}
}

func TestLoginRefusesTheWrongPassword(t *testing.T) {
	app := testApp(t)
	if status, _ := call(t, app, http.MethodPost, "/api/login", nil, `{"password":"nope"}`); status != http.StatusUnauthorized {
		t.Fatalf("wrong password = %d", status)
	}
	if status, _ := call(t, app, http.MethodGet, "/api/modules", nil, ""); status != http.StatusUnauthorized {
		t.Fatalf("no token = %d", status)
	}
}

// The read token may read and nothing else; the write token may do everything.
func TestTokenRolesStayAsTheyWere(t *testing.T) {
	app := testApp(t)
	read := map[string]string{"Authorization": "Bearer read"}
	write := map[string]string{"Authorization": "Bearer write"}

	if status, _ := call(t, app, http.MethodGet, "/api/modules", read, ""); status != http.StatusOK {
		t.Fatalf("read token reading = %d", status)
	}
	if status, _ := call(t, app, http.MethodPut, "/api/general", read, `{"markdown":"x"}`); status != http.StatusForbidden {
		t.Fatalf("read token writing = %d", status)
	}
	if status, _ := call(t, app, http.MethodPut, "/api/general", write, `{"markdown":"x"}`); status != http.StatusNoContent {
		t.Fatalf("write token writing = %d", status)
	}
}

// A frontend on another origin needs the CORS headers on its preflight.
func TestCORSAllowsTheConfiguredOrigin(t *testing.T) {
	app := testApp(t)
	request := httptest.NewRequest(http.MethodOptions, "/api/modules", nil)
	request.Header.Set("Origin", "http://localhost:5173")
	request.Header.Set("Access-Control-Request-Method", "GET")
	response, err := app.Test(request, -1)
	if err != nil {
		t.Fatal(err)
	}
	if got := response.Header.Get("Access-Control-Allow-Origin"); got != "http://localhost:5173" {
		t.Fatalf("allow origin = %q", got)
	}
	if got := response.Header.Get("Access-Control-Allow-Credentials"); got != "true" {
		t.Fatalf("allow credentials = %q", got)
	}
}

// A session from before a password change is unknown: 401, so the frontend
// shows its login again instead of an error.
func TestStaleSessionIsUnauthorized(t *testing.T) {
	app := testApp(t)
	stale := map[string]string{"Cookie": sessionCookie + "=old-session"}
	if status, _ := call(t, app, http.MethodGet, "/api/modules", stale, ""); status != http.StatusUnauthorized {
		t.Fatalf("stale session = %d", status)
	}
}

// The settings page shows the MCP tokens; the read token must never reach
// the write token through it.
func TestMCPTokensNeedFullAccess(t *testing.T) {
	app := testApp(t)
	read := map[string]string{"Authorization": "Bearer read"}
	if status, _ := call(t, app, http.MethodGet, "/api/mcp", read, ""); status != http.StatusForbidden {
		t.Fatalf("read token = %d", status)
	}
	session := map[string]string{"Cookie": sessionCookie + "=" + sessionToken(hash("pw"))}
	status, raw := call(t, app, http.MethodGet, "/api/mcp", session, "")
	if status != http.StatusOK || !strings.Contains(string(raw), `"write_token":"write"`) {
		t.Fatalf("session = %d %s", status, raw)
	}
}
