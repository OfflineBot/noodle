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
		Token:       "secret",
		FrontendDir: t.TempDir(),
		CORSOrigins: []string{"http://localhost:5173"},
	}
	account := moodle.NewAccount(db, cfg.Token)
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

// Reading is open to anyone; the token is only needed to change something.
func TestReadingIsOpenAndWritingNeedsTheToken(t *testing.T) {
	app := testApp(t)

	if status, raw := call(t, app, http.MethodGet, "/api/modules", nil, ""); status != http.StatusOK {
		t.Fatalf("reading without a token = %d %s", status, raw)
	}
	if status, _ := call(t, app, http.MethodPut, "/api/general", nil, `{"markdown":"x"}`); status != http.StatusUnauthorized {
		t.Fatalf("writing without a token = %d", status)
	}

	token := map[string]string{"Authorization": "Bearer secret"}
	if status, raw := call(t, app, http.MethodPut, "/api/general", token, `{"markdown":"# Exams"}`); status != http.StatusNoContent {
		t.Fatalf("writing with the token = %d %s", status, raw)
	}
	if status, raw := call(t, app, http.MethodGet, "/api/general", nil, ""); status != http.StatusOK ||
		!strings.Contains(string(raw), "Exams") {
		t.Fatalf("general = %d %s", status, raw)
	}
}

// The login hands the token in once and gets it back as a cookie.
func TestLoginTakesTheTokenAndSetsTheCookie(t *testing.T) {
	app := testApp(t)

	status, raw := call(t, app, http.MethodPost, "/api/login", nil, `{"token":"secret"}`)
	if status != http.StatusOK {
		t.Fatalf("login = %d %s", status, raw)
	}
	var out struct {
		OK    bool `json:"ok"`
		Write bool `json:"write"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || !out.OK || !out.Write {
		t.Fatalf("login body = %s (%v)", raw, err)
	}
	// A login form calls its field "password", which is taken as well.
	if status, _ = call(t, app, http.MethodPost, "/api/login", nil, `{"password":"secret"}`); status != http.StatusOK {
		t.Fatalf("password field = %d", status)
	}
	cookie := map[string]string{"Cookie": "ds_session=secret"}
	if status, _ = call(t, app, http.MethodPut, "/api/general", cookie, `{"markdown":"y"}`); status != http.StatusNoContent {
		t.Fatalf("writing with the cookie = %d", status)
	}
}

func TestLoginRefusesAWrongToken(t *testing.T) {
	app := testApp(t)
	if status, _ := call(t, app, http.MethodPost, "/api/login", nil, `{"token":"nope"}`); status != http.StatusUnauthorized {
		t.Fatalf("wrong token = %d", status)
	}
	wrong := map[string]string{"Authorization": "Bearer nope"}
	if status, _ := call(t, app, http.MethodGet, "/api/modules", wrong, ""); status != http.StatusUnauthorized {
		t.Fatalf("a wrong token must not even read: %d", status)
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

// A session from before the token changed is unknown: 401, so the frontend asks
// for the token again instead of showing an error.
func TestStaleSessionIsUnauthorized(t *testing.T) {
	app := testApp(t)
	stale := map[string]string{"Cookie": sessionCookie + "=old-session"}
	if status, _ := call(t, app, http.MethodGet, "/api/modules", stale, ""); status != http.StatusUnauthorized {
		t.Fatalf("stale session = %d", status)
	}
}

// The settings page shows the MCP setup; a plain reader must not get the token
// out of it.
func TestMCPTokenNeedsFullAccess(t *testing.T) {
	app := testApp(t)
	if status, _ := call(t, app, http.MethodGet, "/api/mcp", nil, ""); status != http.StatusForbidden {
		t.Fatalf("without the token = %d", status)
	}
	session := map[string]string{"Cookie": sessionCookie + "=secret"}
	status, raw := call(t, app, http.MethodGet, "/api/mcp", session, "")
	if status != http.StatusOK || !strings.Contains(string(raw), `"token":"secret"`) {
		t.Fatalf("with the token = %d %s", status, raw)
	}
}

// Over MCP, reading needs no token and the token adds the writing tools.
func TestMCPRolesFollowTheToken(t *testing.T) {
	app := testApp(t)
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	headers := func(extra map[string]string) map[string]string {
		h := map[string]string{"Accept": "application/json, text/event-stream"}
		for k, v := range extra {
			h[k] = v
		}
		return h
	}
	count := func(raw []byte) int {
		var out struct {
			Result struct {
				Tools []struct{} `json:"tools"`
			} `json:"result"`
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("tools/list = %s (%v)", raw, err)
		}
		return len(out.Result.Tools)
	}

	status, raw := call(t, app, http.MethodPost, "/mcp", headers(nil), body)
	if status != http.StatusOK {
		t.Fatalf("reading tools without a token = %d %s", status, raw)
	}
	open := count(raw)

	status, raw = call(t, app, http.MethodPost, "/mcp",
		headers(map[string]string{"Authorization": "Bearer secret"}), body)
	if status != http.StatusOK {
		t.Fatalf("with the token = %d %s", status, raw)
	}
	if full := count(raw); full <= open {
		t.Fatalf("the token must add tools: %d with, %d without", full, open)
	}

	status, _ = call(t, app, http.MethodPost, "/mcp",
		headers(map[string]string{"Authorization": "Bearer nope"}), body)
	if status != http.StatusUnauthorized {
		t.Fatalf("a wrong token = %d", status)
	}
}
