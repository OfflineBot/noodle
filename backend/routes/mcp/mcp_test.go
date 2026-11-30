package mcp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/OfflineBot/noodle/backend/service/content"
	"github.com/OfflineBot/noodle/backend/service/filestore"
	"github.com/OfflineBot/noodle/backend/store"
)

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
	if _, err := store.UpsertModule(db, 1, "Datenbanken", "DB", "WiSe 2026/2027"); err != nil {
		t.Fatal(err)
	}

	return Handler(Deps{
		DB:      db,
		Content: content.New(db, files),
		Version: "test",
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
	for _, name := range []string{"write_markdown_file", "delete_file", "update_module_description"} {
		if readTools[name] {
			t.Fatalf("read token must not see %q", name)
		}
	}

	_, response = post(t, handler, "write", listTools)
	writeTools := toolNames(t, response)
	for _, name := range []string{"write_markdown_file", "delete_file", "update_module_description"} {
		if !writeTools[name] {
			t.Fatalf("write token is missing %q", name)
		}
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
