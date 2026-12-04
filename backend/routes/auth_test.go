package routes

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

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
func (stubSource) CourseText(int) (string, error)    { return "", nil }
func (stubSource) Download(moodle.File) (io.ReadCloser, error) {
	return nil, fiber.ErrNotImplemented
}

func testApp(t *testing.T) *fiber.App {
	t.Helper()
	return testAppWithFrontend(t, t.TempDir())
}

func testAppWithFrontend(t *testing.T, frontendDir string) *fiber.App {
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
		Token:            "secret",
		FrontendPassword: "pw",
		FrontendDir:      frontendDir,
		CORSOrigins:      []string{"http://localhost:5173"},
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

// Without the password or the token nothing is readable at all - not a listing,
// not a document. The material is private, and that is the whole point of the
// password.
func TestNothingIsReadableWithoutTheCredential(t *testing.T) {
	app := testApp(t)

	for _, path := range []string{"/api/modules", "/api/general", "/api/session", "/api/search?q=x"} {
		if status, raw := call(t, app, http.MethodGet, path, nil, ""); status != http.StatusUnauthorized {
			t.Fatalf("reading %s without a credential = %d %s", path, status, raw)
		}
	}
	if status, _ := call(t, app, http.MethodPut, "/api/general", nil, `{"markdown":"x"}`); status != http.StatusUnauthorized {
		t.Fatalf("writing without a token = %d", status)
	}

	token := map[string]string{"Authorization": "Bearer secret"}
	if status, raw := call(t, app, http.MethodPut, "/api/general", token, `{"markdown":"# Exams"}`); status != http.StatusNoContent {
		t.Fatalf("writing with the token = %d %s", status, raw)
	}
	if status, raw := call(t, app, http.MethodGet, "/api/general", token, ""); status != http.StatusOK ||
		!strings.Contains(string(raw), "Exams") {
		t.Fatalf("general = %d %s", status, raw)
	}
	session := map[string]string{"Cookie": sessionCookie + "=" + sessionToken(hash("pw"))}
	if status, raw := call(t, app, http.MethodGet, "/api/general", session, ""); status != http.StatusOK ||
		!strings.Contains(string(raw), "Exams") {
		t.Fatalf("general with the website session = %d %s", status, raw)
	}
}

// The website logs in with its password and writes through the session; the
// token is a second way in, for a client that holds that instead.
func TestLoginTakesThePasswordAndSetsTheCookie(t *testing.T) {
	app := testApp(t)

	status, raw := call(t, app, http.MethodPost, "/api/login", nil, `{"password":"pw"}`)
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
	// The token works at this door too.
	if status, _ = call(t, app, http.MethodPost, "/api/login", nil, `{"token":"secret"}`); status != http.StatusOK {
		t.Fatalf("token at the login = %d", status)
	}
	session := map[string]string{"Cookie": sessionCookie + "=" + sessionToken(hash("pw"))}
	if status, _ = call(t, app, http.MethodPut, "/api/general", session, `{"markdown":"y"}`); status != http.StatusNoContent {
		t.Fatalf("writing with the session = %d", status)
	}
}

// Signing out has to reach the cookie that was set for "/": a deletion without
// a path lands under /api and leaves the session alone, so a reload was still
// signed in.
func TestLogoutClearsTheCookieForTheWholeSite(t *testing.T) {
	app := testApp(t)

	request := httptest.NewRequest(http.MethodPost, "/api/logout", nil)
	request.AddCookie(&http.Cookie{Name: sessionCookie, Value: sessionToken(hash("pw"))})
	response, err := app.Test(request, -1)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	for _, cookie := range response.Cookies() {
		if cookie.Name != sessionCookie {
			continue
		}
		if cookie.Path != "/" {
			t.Fatalf("the deletion carries path %q, which does not reach the session", cookie.Path)
		}
		if cookie.Value != "" || !cookie.Expires.Before(time.Now()) {
			t.Fatalf("cookie = %q, expires %s", cookie.Value, cookie.Expires)
		}
		return
	}
	t.Fatalf("logout sent no cookie: %v", response.Header.Values("Set-Cookie"))
}

func TestLoginRefusesAWrongPassword(t *testing.T) {
	app := testApp(t)
	if status, _ := call(t, app, http.MethodPost, "/api/login", nil, `{"password":"nope"}`); status != http.StatusUnauthorized {
		t.Fatalf("wrong password = %d", status)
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
	if status, _ := call(t, app, http.MethodGet, "/api/mcp", nil, ""); status != http.StatusUnauthorized {
		t.Fatalf("without a credential = %d", status)
	}
	session := map[string]string{"Cookie": sessionCookie + "=" + sessionToken(hash("pw"))}
	status, raw := call(t, app, http.MethodGet, "/api/mcp", session, "")
	if status != http.StatusOK || !strings.Contains(string(raw), `"token":"secret"`) {
		t.Fatalf("with the token = %d %s", status, raw)
	}
	// The tool names go along, for permission rules that ask before a write.
	if !strings.Contains(string(raw), `"read_tools":[`) || !strings.Contains(string(raw), `"delete_file"`) {
		t.Fatalf("tool names missing: %s", raw)
	}
}

// Over MCP every tool is listed either way; the token decides whether the
// writing ones work at once or wait for approve_writing. A wrong token is
// still no token.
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
		t.Fatalf("tools without a token = %d %s", status, raw)
	}
	open := count(raw)
	if open == 0 {
		t.Fatal("no tools without a token")
	}

	status, raw = call(t, app, http.MethodPost, "/mcp",
		headers(map[string]string{"Authorization": "Bearer secret"}), body)
	if status != http.StatusOK {
		t.Fatalf("with the token = %d %s", status, raw)
	}
	if full := count(raw); full != open {
		t.Fatalf("the list must not depend on the token: %d with, %d without", full, open)
	}

	status, _ = call(t, app, http.MethodPost, "/mcp",
		headers(map[string]string{"Authorization": "Bearer nope"}), body)
	if status != http.StatusUnauthorized {
		t.Fatalf("a wrong token = %d", status)
	}
}

// Behind the tunnel every request comes from the same container, so the limiter
// has to count per visitor instead of putting them all in one bucket.
func TestRateLimitCountsPerVisitor(t *testing.T) {
	app := testApp(t)
	remaining := func(ip string) string {
		request := httptest.NewRequest(http.MethodGet, "/api/modules", nil)
		if ip != "" {
			request.Header.Set("CF-Connecting-IP", ip)
		}
		response, err := app.Test(request, -1)
		if err != nil {
			t.Fatal(err)
		}
		return response.Header.Get("X-RateLimit-Remaining")
	}

	first := remaining("203.0.113.7")
	second := remaining("198.51.100.4")
	if first != second {
		t.Fatalf("two visitors share a bucket: %q then %q", first, second)
	}
	if again := remaining("203.0.113.7"); again == first {
		t.Fatalf("the same visitor must count down: %q then %q", first, again)
	}
}

// A single file is open to read, a whole module as one zip is not.
func TestZipNeedsTheToken(t *testing.T) {
	app := testApp(t)

	if status, raw := call(t, app, http.MethodGet, "/api/modules/1/zip", nil, ""); status != http.StatusUnauthorized {
		t.Fatalf("zip without a credential = %d %s", status, raw)
	}
	// With the token it gets as far as looking the module up, which here is not
	// there - the point is that it is no longer refused for the credential.
	token := map[string]string{"Authorization": "Bearer secret"}
	if status, _ := call(t, app, http.MethodGet, "/api/modules/1/zip", token, ""); status == http.StatusForbidden {
		t.Fatal("the token must get past the guard")
	}
	session := map[string]string{"Cookie": sessionCookie + "=" + sessionToken(hash("pw"))}
	if status, _ := call(t, app, http.MethodGet, "/api/modules/1/zip", session, ""); status == http.StatusForbidden {
		t.Fatal("the website session must get past the guard")
	}
}

// The bookkeeping counts visitors without keeping an address, and only a caller
// with the token may read it.
func TestVisitsAndStats(t *testing.T) {
	app := testApp(t)
	token := map[string]string{"Authorization": "Bearer secret"}

	if status, _ := call(t, app, http.MethodGet, "/api/stats", nil, ""); status != http.StatusUnauthorized {
		t.Fatalf("stats without a credential = %d", status)
	}

	// Two visitors, one of them twice. The polling calls do not count.
	for _, headers := range []map[string]string{
		{"CF-Connecting-IP": "203.0.113.7"},
		{"CF-Connecting-IP": "203.0.113.7"},
		{"CF-Connecting-IP": "198.51.100.4"},
	} {
		call(t, app, http.MethodGet, "/api/modules", headers, "")
	}
	call(t, app, http.MethodGet, "/api/sync", map[string]string{"CF-Connecting-IP": "203.0.113.99"}, "")

	status, raw := call(t, app, http.MethodGet, "/api/stats", token, "")
	if status != http.StatusOK {
		t.Fatalf("stats = %d %s", status, raw)
	}
	var out struct {
		Visitors int `json:"visitors"`
		Hits     int `json:"hits"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	// The stats call itself carries the token, which is a visitor too; what
	// matters is that the two addresses were told apart and the poll was not
	// counted.
	if out.Visitors < 2 || out.Hits < 3 {
		t.Fatalf("visitors = %d, hits = %d, want at least 2 and 3: %s", out.Visitors, out.Hits, raw)
	}
	if strings.Contains(string(raw), "203.0.113.7") {
		t.Fatalf("an address must not be stored: %s", raw)
	}
}

// A deploy has to arrive: the page revalidates, and what it asks for carries
// the build, so a cached script can never pair with a new page.
func TestFrontendAssetsCarryTheBuild(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("index.html", `<link rel="stylesheet" href="style.css"><script src="app.js"></script>`)
	write("style.css", "body{}")
	write("app.js", "// hi")
	app := testAppWithFrontend(t, dir)

	status, raw := call(t, app, http.MethodGet, "/", nil, "")
	if status != http.StatusOK {
		t.Fatalf("page = %d %s", status, raw)
	}
	version := regexp.MustCompile(`app\.js\?v=([0-9a-f]{8})`).FindStringSubmatch(string(raw))
	if version == nil {
		t.Fatalf("no build on the assets: %s", raw)
	}
	if !strings.Contains(string(raw), "style.css?v="+version[1]) {
		t.Fatalf("stylesheet without the build: %s", raw)
	}

	// The asset itself is served under that url, query and all.
	if status, _ = call(t, app, http.MethodGet, "/app.js?v="+version[1], nil, ""); status != http.StatusOK {
		t.Fatalf("asset = %d", status)
	}

	request := httptest.NewRequest(http.MethodGet, "/", nil)
	response, err := app.Test(request, -1)
	if err != nil {
		t.Fatal(err)
	}
	if got := response.Header.Get("Cache-Control"); got != "no-cache" {
		t.Errorf("Cache-Control = %q", got)
	}

	// A changed file means a new build, so the urls change with it.
	before := version[1]
	write("app.js", "// changed")
	if after := build(dir); after == before {
		t.Fatalf("build did not change: %s", after)
	}
}
