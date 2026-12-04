package mcp

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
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
func (stubSource) CourseText(int) (string, error)    { return "", nil }
func (stubSource) Download(moodle.File) (io.ReadCloser, error) {
	return nil, errors.New("no downloads in tests")
}

// handlerDB is the database of the handler built last, for the tests that look
// into it afterwards.
var handlerDB *sql.DB

// testHandler is a handler whose instance is already unlocked, which is what
// every test but the ones about the lock itself is interested in.
func testHandler(t *testing.T) http.Handler {
	t.Helper()
	handler := lockedHandler(t)
	unlock(t, handler, password)
	return handler
}

// password is what the website is opened with in these tests.
const password = "pw"

// unlock opens the instance the way an agent does: with the password, through
// the tool.
func unlock(t *testing.T, handler http.Handler, given string) map[string]any {
	t.Helper()
	_, response := post(t, handler, "read", `{"jsonrpc":"2.0","id":99,"method":"tools/call","params":
		{"name":"unlock","arguments":{"password":"`+given+`"}}}`)
	return response
}

// refused covers both ways a call can come back as a no: the gate answers with
// a protocol error, a tool with an error result.
func refused(response map[string]any) bool {
	if response["error"] != nil {
		return true
	}
	result, ok := response["result"].(map[string]any)
	return ok && result["isError"] == true
}

func lockedHandler(t *testing.T) http.Handler {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	handlerDB = db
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
	account := moodle.NewAccount(db, "write")

	return Handler(Deps{
		DB:              db,
		Files:           files,
		Content:         contentService,
		Sync:            syncService,
		Account:         account,
		Moodle:          moodle.NewClient(account),
		Version:         "test",
		DefaultInterval: 30 * time.Minute,
		PasswordOK:      func(given string) bool { return given == password },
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

// An agent may run the sync and ask how it went, but never set credentials.
func TestSyncAndStatusToolsOverMCP(t *testing.T) {
	handler := testHandler(t)

	_, response := post(t, handler, "read", `{"jsonrpc":"2.0","id":20,"method":"tools/call","params":
		{"name":"get_sync_status","arguments":{}}}`)
	status := response["result"].(map[string]any)["structuredContent"].(map[string]any)
	if status["running"] != false {
		t.Fatalf("sync status = %v", status)
	}

	_, response = post(t, handler, "read", `{"jsonrpc":"2.0","id":21,"method":"tools/call","params":
		{"name":"get_moodle_status","arguments":{}}}`)
	moodleStatus := response["result"].(map[string]any)["structuredContent"].(map[string]any)
	if moodleStatus["configured"] != false {
		t.Fatalf("moodle status = %v", moodleStatus)
	}
	if _, leaked := moodleStatus["username"]; leaked {
		t.Fatal("the moodle user must not be reported")
	}

	// Starting a sync is a write, and it is answered at once.
	if _, response = post(t, handler, "read", `{"jsonrpc":"2.0","id":22,"method":"tools/call","params":
		{"name":"start_sync","arguments":{}}}`); response["error"] == nil {
		t.Fatal("a read token must not start a sync")
	}
	_, response = post(t, handler, "write", `{"jsonrpc":"2.0","id":23,"method":"tools/call","params":
		{"name":"start_sync","arguments":{}}}`)
	if response["result"].(map[string]any)["isError"] == true {
		t.Fatalf("start_sync failed: %v", response["result"])
	}

	_, response = post(t, handler, "read", `{"jsonrpc":"2.0","id":24,"method":"tools/call","params":
		{"name":"get_logs","arguments":{"limit":5}}}`)
	if _, ok := response["result"].(map[string]any)["structuredContent"].(map[string]any)["logs"]; !ok {
		t.Fatalf("get_logs = %v", response["result"])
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

func TestModuleAndFileWritesThroughMCP(t *testing.T) {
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
	_, response = post(t, handler, "read", `{"jsonrpc":"2.0","id":8,"method":"tools/call","params":
		{"name":"get_file_text","arguments":{"file_id":`+strconv.Itoa(fileID)+`}}}`)
	text := response["result"].(map[string]any)["structuredContent"].(map[string]any)
	if !strings.Contains(text["text"].(string), "Grenzwert") {
		t.Fatalf("get_file_text = %v", text)
	}

	// The general information belongs to no module and is read and written here.
	_, response = post(t, handler, "write", `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":
		{"name":"set_general_info","arguments":{"markdown":"# Plan\nAnalysis first"}}}`)
	if response["result"].(map[string]any)["isError"] == true {
		t.Fatalf("set_overview failed: %v", response["result"])
	}
	_, response = post(t, handler, "read", `{"jsonrpc":"2.0","id":10,"method":"tools/call","params":
		{"name":"get_general_info","arguments":{}}}`)
	general := response["result"].(map[string]any)["structuredContent"].(map[string]any)
	if !strings.Contains(general["markdown"].(string), "Analysis first") {
		t.Fatalf("get_general_info = %v", general)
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

// Every tool says whether it only reads or changes data, so a client can run
// reads unasked and ask before every write.
func TestEveryToolIsMarkedReadOrWrite(t *testing.T) {
	handler := testHandler(t)
	_, response := post(t, handler, "write", listTools)
	marks := map[string]string{}
	for _, tool := range response["result"].(map[string]any)["tools"].([]any) {
		tool := tool.(map[string]any)
		hints, _ := tool["annotations"].(map[string]any)
		switch {
		case tool["name"] == unlockTool:
			// The one tool that is neither: it changes what the session may
			// do, not the data.
			marks[unlockTool] = "gate"
		case hints["readOnlyHint"] == true:
			marks[tool["name"].(string)] = "read"
		case hints["destructiveHint"] == true:
			marks[tool["name"].(string)] = "write"
		default:
			t.Fatalf("tool %v carries no read or write hint", tool["name"])
		}
	}
	for _, name := range []string{"list_modules", "search", "get_file_text", "get_settings"} {
		if marks[name] != "read" {
			t.Errorf("%s should be read only, is %q", name, marks[name])
		}
	}
	for _, name := range []string{"write_markdown_file", "upload_file", "delete_file", "delete_module",
		"set_settings", "start_sync", "extract_text"} {
		if marks[name] != "write" {
			t.Errorf("%s should be a write, is %q", name, marks[name])
		}
	}

	read, write := ToolNames()
	if len(read)+len(write) != len(marks) {
		t.Fatalf("ToolNames knows %d tools, the server lists %d", len(read)+len(write), len(marks))
	}
	// unlock stands with the reading tools in a permission rule: it has to run
	// without asking, since the password came from the user to begin with.
	if !slices.Contains(read, unlockTool) {
		t.Fatalf("%s is not among the tools a client may run unasked: %v", unlockTool, read)
	}
}

// Nothing answers before the unlock - not a write, not a listing - so an MCP
// connection somebody added is no access on its own.
func TestEverythingIsLockedUntilTheUnlock(t *testing.T) {
	handler := lockedHandler(t)

	// The tools are still listed: a client has to see unlock to be able to call
	// it, and the description is what tells an agent to ask for the password.
	_, response := post(t, handler, "write", listTools)
	if names := toolNames(t, response); !names[unlockTool] {
		t.Fatalf("unlock must be listed while locked: %v", names)
	}

	for _, call := range []string{
		`{"name":"list_modules","arguments":{}}`,
		`{"name":"get_general_info","arguments":{}}`,
		`{"name":"search","arguments":{"query":"klausur"}}`,
		`{"name":"write_markdown_file","arguments":{"module_id":1,"area":"ai","title":"x","body_md":"y"}}`,
	} {
		_, response := post(t, handler, "write", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":`+call+`}`)
		if response["error"] == nil {
			t.Fatalf("%s answered while locked: %v", call, response)
		}
	}

	// A wrong password opens nothing.
	if response := unlock(t, handler, "guess"); !refused(response) {
		t.Fatalf("a wrong password unlocked: %v", response)
	}
	_, response = post(t, handler, "read", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":
		{"name":"list_modules","arguments":{}}}`)
	if response["error"] == nil {
		t.Fatal("still locked after a wrong password, but a tool answered")
	}

	// The right one does, and then the same call goes through.
	if response := unlock(t, handler, password); refused(response) {
		t.Fatalf("unlock failed: %v", response)
	}
	_, response = post(t, handler, "read", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":
		{"name":"list_modules","arguments":{}}}`)
	if response["error"] != nil {
		t.Fatalf("locked after the unlock: %v", response)
	}

	// An unlock that has run out is no unlock.
	if err := store.SetMCPOpenUntil(handlerDB, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	_, response = post(t, handler, "read", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":
		{"name":"list_modules","arguments":{}}}`)
	if response["error"] == nil {
		t.Fatal("an expired unlock still let a tool answer")
	}
}

// download_file is a reading tool and hands back the stored bytes untouched.
func TestDownloadFileReturnsTheOriginalBytes(t *testing.T) {
	handler := testHandler(t)
	_, response := post(t, handler, "write", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"upload_file","arguments":
		{"module_id":1,"area":"own","kind":"old_exam","filename":"klausur.pdf","mime":"application/pdf",
		"content_base64":"JVBERi0xLjQKQWx0a2xhdXN1cg=="}}}`)
	result := response["result"].(map[string]any)
	if result["isError"] == true {
		t.Fatalf("upload_file failed: %v", result)
	}
	fileID := int(result["structuredContent"].(map[string]any)["file_id"].(float64))

	_, response = post(t, handler, "read", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":
		{"name":"download_file","arguments":{"file_id":`+strconv.Itoa(fileID)+`}}}`)
	result = response["result"].(map[string]any)
	if result["isError"] == true {
		t.Fatalf("download_file failed: %v", result)
	}
	var resource map[string]any
	for _, c := range result["content"].([]any) {
		if c := c.(map[string]any); c["type"] == "resource" {
			resource = c["resource"].(map[string]any)
		}
	}
	if resource == nil {
		t.Fatalf("no embedded resource in %v", result)
	}
	if resource["blob"] != "JVBERi0xLjQKQWx0a2xhdXN1cg==" || resource["mimeType"] != "application/pdf" {
		t.Fatalf("resource = %v", resource)
	}
	if !strings.HasSuffix(resource["uri"].(string), "/klausur.pdf") {
		t.Fatalf("uri = %v", resource["uri"])
	}
}

// Users are set up and read over MCP as well: a name, a document, no password.
func TestUserDocumentsOverMCP(t *testing.T) {
	handler := testHandler(t)

	write := `{"jsonrpc":"2.0","id":30,"method":"tools/call","params":{"name":"set_user_info",
		"arguments":{"username":"Leon","markdown":"# Semester 3\nTransaktionen üben"}}}`
	if response := post2(t, handler, "read", write); response["error"] == nil {
		t.Fatalf("a read token must not write a user: %v", response)
	}
	_, response := post(t, handler, "write", write)
	if response["result"].(map[string]any)["isError"] == true {
		t.Fatalf("set_user_info failed: %v", response["result"])
	}

	_, response = post(t, handler, "read", `{"jsonrpc":"2.0","id":31,"method":"tools/call","params":
		{"name":"get_user_info","arguments":{"username":"LEON"}}}`)
	user := response["result"].(map[string]any)["structuredContent"].(map[string]any)
	if user["username"] != "Leon" || !strings.Contains(user["markdown"].(string), "Transaktionen") {
		t.Fatalf("get_user_info = %v", user)
	}

	_, response = post(t, handler, "read", `{"jsonrpc":"2.0","id":32,"method":"tools/call","params":
		{"name":"list_users","arguments":{}}}`)
	users := response["result"].(map[string]any)["structuredContent"].(map[string]any)["users"].([]any)
	if len(users) != 1 {
		t.Fatalf("list_users = %v", users)
	}

	_, response = post(t, handler, "write", `{"jsonrpc":"2.0","id":33,"method":"tools/call","params":
		{"name":"delete_user","arguments":{"username":"leon"}}}`)
	if response["result"].(map[string]any)["isError"] == true {
		t.Fatalf("delete_user failed: %v", response["result"])
	}
}

// post2 is post without the status, for the calls that are expected to fail.
func post2(t *testing.T, handler http.Handler, token, body string) map[string]any {
	t.Helper()
	_, response := post(t, handler, token, body)
	return response
}

// Every tool call is tallied, so one can see what agents actually use.
func TestToolCallsAreCounted(t *testing.T) {
	handler := testHandler(t)

	post(t, handler, "read", `{"jsonrpc":"2.0","id":40,"method":"tools/call","params":
		{"name":"list_modules","arguments":{}}}`)
	post(t, handler, "read", `{"jsonrpc":"2.0","id":41,"method":"tools/call","params":
		{"name":"list_modules","arguments":{}}}`)
	post(t, handler, "read", `{"jsonrpc":"2.0","id":42,"method":"tools/call","params":
		{"name":"list_areas","arguments":{}}}`)

	calls, err := store.ToolCalls(handlerDB)
	if err != nil {
		t.Fatal(err)
	}
	counted := map[string]int{}
	for _, c := range calls {
		counted[c.Tool] = c.Calls
	}
	if counted["list_modules"] != 2 || counted["list_areas"] != 1 {
		t.Fatalf("counted = %v", counted)
	}
}
