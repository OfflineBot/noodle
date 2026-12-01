package mcp

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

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
func (stubSource) Download(moodle.File) (io.ReadCloser, error) {
	return nil, errors.New("no downloads in tests")
}

func testHandler(t *testing.T) http.Handler {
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

	contentService := content.New(db, files)
	syncService := syncsvc.New(db, stubSource{}, files)
	contentService.SetFetcher(syncService.FetchFile)

	return Handler(Deps{
		DB:              db,
		Content:         contentService,
		Sync:            syncService,
		Version:         "test",
		DefaultInterval: 30 * time.Minute,
		Authorize: func(token string) Role {
			switch token {
			case "write":
				return RoleWrite
			case "read":
				return RoleRead
			default:
				return RoleNone
			}
		},
	})
}

func post(t *testing.T, handler http.Handler, token, body string) (int, map[string]any) {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	var decoded map[string]any
	if recorder.Code == http.StatusOK {
		if err := json.Unmarshal(recorder.Body.Bytes(), &decoded); err != nil {
			t.Fatalf("response is not json: %s", recorder.Body.String())
		}
	}
	return recorder.Code, decoded
}

func toolNames(t *testing.T, response map[string]any) map[string]bool {
	t.Helper()
	result, ok := response["result"].(map[string]any)
	if !ok {
		t.Fatalf("no result in %v", response)
	}
	tools, ok := result["tools"].([]any)
	if !ok {
		t.Fatalf("no tools in %v", result)
	}
	names := map[string]bool{}
	for _, tool := range tools {
		names[tool.(map[string]any)["name"].(string)] = true
	}
	return names
}

const listTools = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`

func TestUnknownTokenIsRejected(t *testing.T) {
	handler := testHandler(t)
	if code, _ := post(t, handler, "", listTools); code != http.StatusUnauthorized {
		t.Fatalf("status without token = %d, want 401", code)
	}
	if code, _ := post(t, handler, "guess", listTools); code != http.StatusUnauthorized {
		t.Fatalf("status with a wrong token = %d, want 401", code)
	}
}

func TestReadTokenHasNoWriteTools(t *testing.T) {
	handler := testHandler(t)

	_, response := post(t, handler, "read", listTools)
	readTools := toolNames(t, response)
	if !readTools["list_modules"] || !readTools["search"] {
		t.Fatalf("reading tools missing: %v", readTools)
	}
	for _, name := range []string{"write_markdown_file", "upload_file", "update_file",
		"delete_file", "update_module_description", "create_module", "delete_module", "set_settings"} {
		if readTools[name] {
			t.Fatalf("read token must not see %q", name)
		}
	}

	_, response = post(t, handler, "write", listTools)
	writeTools := toolNames(t, response)
	for _, name := range []string{"write_markdown_file", "upload_file", "update_file",
		"delete_file", "update_module_description", "create_module", "delete_module", "set_settings"} {
		if !writeTools[name] {
			t.Fatalf("write token is missing %q", name)
		}
	}
	if !readTools["get_settings"] || !writeTools["get_settings"] {
		t.Fatal("get_settings must be readable with both tokens")
	}
}

func TestWriteMarkdownFileThroughMCP(t *testing.T) {
	handler := testHandler(t)

	_, response := post(t, handler, "write", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":
		{"name":"write_markdown_file","arguments":{"module_id":1,"area":"ai","title":"Topic overview",
		"body_md":"## Topics","generated_by":"test"}}}`)
	result := response["result"].(map[string]any)
	if result["isError"] == true {
		t.Fatalf("write_markdown_file failed: %v", result)
	}
	if id := result["structuredContent"].(map[string]any)["file_id"]; id != float64(1) {
		t.Fatalf("file_id = %v, want 1", id)
	}

	_, response = post(t, handler, "read", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":
		{"name":"list_files","arguments":{"module_id":1,"area":"ai"}}}`)
	files := response["result"].(map[string]any)["structuredContent"].(map[string]any)["files"].([]any)
	if len(files) != 1 {
		t.Fatalf("want one file, got %v", files)
	}
	first := files[0].(map[string]any)
	if first["title"] != "Topic overview" || first["is_ai"] != true || first["filename"] != "topic-overview.md" {
		t.Fatalf("unexpected file %v", first)
	}

	// The markdown is readable again as the file text.
	_, response = post(t, handler, "read", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":
		{"name":"get_file_text","arguments":{"file_id":1}}}`)
	text := response["result"].(map[string]any)["structuredContent"].(map[string]any)["text"]
	if text != "## Topics" {
		t.Fatalf("text = %v", text)
	}
}

func TestOriginalAreaIsRejected(t *testing.T) {
	handler := testHandler(t)
	_, response := post(t, handler, "write", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":
		{"name":"write_markdown_file","arguments":{"module_id":1,"area":"original","title":"x","body_md":"y"}}}`)
	result := response["result"].(map[string]any)
	if result["isError"] != true {
		t.Fatalf("writing the original area must fail: %v", result)
	}
}

func TestModuleUploadAndArchiveThroughMCP(t *testing.T) {
	handler := testHandler(t)

	// A subject without a Moodle course.
	_, response := post(t, handler, "write", `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":
		{"name":"create_module","arguments":{"name":"Mathematik 2","shortname":"M2","semester":"SoSe 2027"}}}`)
	result := response["result"].(map[string]any)
	if result["isError"] == true {
		t.Fatalf("create_module failed: %v", result)
	}
	moduleID := int(result["structuredContent"].(map[string]any)["module_id"].(float64))

	// Upload a file that is not markdown.
	body := `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"upload_file","arguments":
		{"module_id":` + strconv.Itoa(moduleID) + `,"area":"own","kind":"old_exam",
		"filename":"klausur.txt","mime":"text/plain","content_base64":"QXVmZ2FiZSAxOiBHcmVuendlcnQ="}}}`
	_, response = post(t, handler, "write", body)
	result = response["result"].(map[string]any)
	if result["isError"] == true {
		t.Fatalf("upload_file failed: %v", result)
	}
	fileID := int(result["structuredContent"].(map[string]any)["file_id"].(float64))

	// Its text is extracted, so it can be searched and read.
	_, response = post(t, handler, "read", `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":
		{"name":"search","arguments":{"query":"Grenzwert"}}}`)
	hits := response["result"].(map[string]any)["structuredContent"].(map[string]any)["hits"]
	if hits == nil {
		t.Fatal("the uploaded file must be searchable")
	}

	// Archiving takes it out of the listings and the search.
	_, response = post(t, handler, "write", `{"jsonrpc":"2.0","id":8,"method":"tools/call","params":
		{"name":"update_file","arguments":{"file_id":`+strconv.Itoa(fileID)+`,"archived":true,
		"archived_reason":"not relevant"}}}`)
	if response["result"].(map[string]any)["isError"] == true {
		t.Fatalf("update_file failed: %v", response["result"])
	}
	_, response = post(t, handler, "read", `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":
		{"name":"search","arguments":{"query":"Grenzwert"}}}`)
	if h := response["result"].(map[string]any)["structuredContent"].(map[string]any)["hits"]; h != nil {
		t.Fatalf("an archived file must not be searchable: %v", h)
	}
	_, response = post(t, handler, "read", `{"jsonrpc":"2.0","id":10,"method":"tools/call","params":
		{"name":"list_files","arguments":{"module_id":`+strconv.Itoa(moduleID)+`,"archived":true}}}`)
	files := response["result"].(map[string]any)["structuredContent"].(map[string]any)["files"].([]any)
	if len(files) != 1 || files[0].(map[string]any)["archived_reason"] != "not relevant" {
		t.Fatalf("archived listing = %v", files)
	}

	// Reading it costs context, so it takes a second ask - and then works.
	_, response = post(t, handler, "read", `{"jsonrpc":"2.0","id":15,"method":"tools/call","params":
		{"name":"get_file_text","arguments":{"file_id":`+strconv.Itoa(fileID)+`}}}`)
	if response["result"].(map[string]any)["isError"] != true {
		t.Fatalf("an archived file must not be handed out by itself: %v", response["result"])
	}
	_, response = post(t, handler, "read", `{"jsonrpc":"2.0","id":16,"method":"tools/call","params":
		{"name":"get_file_text","arguments":{"file_id":`+strconv.Itoa(fileID)+`,"include_archived":true}}}`)
	text := response["result"].(map[string]any)["structuredContent"].(map[string]any)
	if !strings.Contains(text["text"].(string), "Grenzwert") {
		t.Fatalf("the archive must be readable on request: %v", text)
	}
	_, response = post(t, handler, "read", `{"jsonrpc":"2.0","id":17,"method":"tools/call","params":
		{"name":"search","arguments":{"query":"Grenzwert","include_archived":true}}}`)
	if h := response["result"].(map[string]any)["structuredContent"].(map[string]any)["hits"]; h == nil {
		t.Fatal("the archive must be searchable on request")
	}

	// Settings are readable and writable through MCP.
	_, response = post(t, handler, "write", `{"jsonrpc":"2.0","id":11,"method":"tools/call","params":
		{"name":"set_settings","arguments":{"max_file_mb":25,"sync_interval_minutes":45}}}`)
	if response["result"].(map[string]any)["isError"] == true {
		t.Fatalf("set_settings failed: %v", response["result"])
	}
	_, response = post(t, handler, "read", `{"jsonrpc":"2.0","id":12,"method":"tools/call","params":
		{"name":"get_settings","arguments":{}}}`)
	settings := response["result"].(map[string]any)["structuredContent"].(map[string]any)
	if settings["max_file_mb"] != float64(25) || settings["sync_interval_minutes"] != float64(45) {
		t.Fatalf("settings = %v", settings)
	}

	// Every module can go again, Moodle modules included.
	_, response = post(t, handler, "write", `{"jsonrpc":"2.0","id":13,"method":"tools/call","params":
		{"name":"delete_module","arguments":{"module_id":1}}}`)
	if response["result"].(map[string]any)["isError"] == true {
		t.Fatalf("delete_module failed: %v", response["result"])
	}
	_, response = post(t, handler, "write", `{"jsonrpc":"2.0","id":14,"method":"tools/call","params":
		{"name":"delete_module","arguments":{"module_id":`+strconv.Itoa(moduleID)+`}}}`)
	if response["result"].(map[string]any)["isError"] == true {
		t.Fatalf("delete_module failed: %v", response["result"])
	}
}
