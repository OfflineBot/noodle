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
	for _, name := range []string{"create_content", "update_content", "delete_content", "update_module_description"} {
		if readTools[name] {
			t.Fatalf("read token must not see %q", name)
		}
	}

	_, response = post(t, handler, "write", listTools)
	writeTools := toolNames(t, response)
	for _, name := range []string{"create_content", "update_content", "delete_content", "update_module_description"} {
		if !writeTools[name] {
			t.Fatalf("write token is missing %q", name)
		}
	}
}

func TestCreateContentThroughMCP(t *testing.T) {
	handler := testHandler(t)

	_, response := post(t, handler, "write", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":
		{"name":"create_content","arguments":{"module_id":1,"area":"ai","title":"Overview",
		"body_md":"## Topics","generated_by":"test"}}}`)
	result := response["result"].(map[string]any)
	if result["isError"] == true {
		t.Fatalf("create_content failed: %v", result)
	}
	if id := result["structuredContent"].(map[string]any)["content_id"]; id != float64(1) {
		t.Fatalf("content_id = %v, want 1", id)
	}

	_, response = post(t, handler, "read", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":
		{"name":"list_contents","arguments":{"module_id":1,"area":"ai"}}}`)
	contents := response["result"].(map[string]any)["structuredContent"].(map[string]any)["contents"].([]any)
	if len(contents) != 1 {
		t.Fatalf("want one content, got %v", contents)
	}
	if first := contents[0].(map[string]any); first["title"] != "Overview" || first["is_ai"] != true {
		t.Fatalf("unexpected content %v", first)
	}
}

func TestOriginalAreaIsRejected(t *testing.T) {
	handler := testHandler(t)
	_, response := post(t, handler, "write", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":
		{"name":"create_content","arguments":{"module_id":1,"area":"original","title":"x","body_md":"y"}}}`)
	result := response["result"].(map[string]any)
	if result["isError"] != true {
		t.Fatalf("writing the original area must fail: %v", result)
	}
}
