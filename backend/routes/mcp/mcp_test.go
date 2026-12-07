package mcp

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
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
func (stubSource) CourseText(int) (string, error)    { return "", nil }
func (stubSource) Download(moodle.File) (io.ReadCloser, error) {
	return nil, errors.New("no downloads in tests")
}

// handlerDB is the database of the handler built last, for the tests that look
// into it afterwards.
var handlerDB *sql.DB

func testHandler(t *testing.T) http.Handler {
	t.Helper()
	// The approval is one window for the whole server, so every test starts
	// where a restart would leave it: writing closed.
	approval.Lock()
	approval.until = time.Time{}
	approval.Unlock()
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

// refusal is the text a refused tool call came back with.
func refusal(t *testing.T, result map[string]any) string {
	t.Helper()
	var out strings.Builder
	for _, c := range result["content"].([]any) {
		if c := c.(map[string]any); c["type"] == "text" {
			out.WriteString(c["text"].(string))
		}
	}
	return out.String()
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

// Without a token the writing tools are listed - a client reads that list once
// and could never call what is missing from it - and they refuse until the
// token was handed to approve_writing in the session.
func TestWithoutATokenWritingNeedsApproval(t *testing.T) {
	handler := testHandler(t)

	_, response := post(t, handler, "read", listTools)
	listed := toolNames(t, response)
	for _, name := range []string{"list_modules", "search", "get_settings",
		"write_markdown_file", "delete_file", approveTool} {
		if !listed[name] {
			t.Fatalf("%q is not listed without a token: %v", name, listed)
		}
	}

	write := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"write_markdown_file",
		"arguments":{"module_id":1,"area":"ai","title":"Topics","body_md":"## Topics"}}}`
	if _, response := post(t, handler, "read", write); response["error"] == nil {
		t.Fatalf("writing answered without an approval: %v", response)
	}

	// The password of the website is not what opens this; the token is.
	approve := func(given string) map[string]any {
		_, out := post(t, handler, "read", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":
			{"name":"`+approveTool+`","arguments":{"token":"`+given+`"}}}`)
		return out
	}
	if result := approve("pw")["result"].(map[string]any); result["isError"] != true {
		t.Fatalf("a wrong token approved: %v", result)
	}
	if _, response := post(t, handler, "read", write); response["error"] == nil {
		t.Fatal("still closed after a wrong token, but writing answered")
	}

	if result := approve("write")["result"].(map[string]any); result["isError"] == true {
		t.Fatalf("%s failed: %v", approveTool, result)
	}
	if _, response := post(t, handler, "read", write); response["error"] != nil {
		t.Fatalf("writing after the approval: %v", response)
	}

	// An approval that has run out is no approval.
	approveFor(-time.Minute)
	if _, response := post(t, handler, "read", write); response["error"] == nil {
		t.Fatal("an expired approval still let a write through")
	}

	// A client that carries the token never needs any of this.
	_, response = post(t, handler, "write", write)
	if response["error"] != nil || response["result"].(map[string]any)["isError"] == true {
		t.Fatalf("writing with the token: %v", response)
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

// A document longer than one answer comes back in pieces: next_offset is where
// the next one starts, and it is gone once the end is reached.
func TestLongTextComesBackInPieces(t *testing.T) {
	handler := testHandler(t)

	var body strings.Builder
	for i := 0; body.Len() < 2*defaultTextChars; i++ {
		fmt.Fprintf(&body, "Zeile %d: Normalisierung, Schluesselkandidaten und Anomalien.\n", i)
	}
	whole := body.String()

	_, response := post(t, handler, "write", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":
		{"name":"write_markdown_file","arguments":{"module_id":1,"area":"ai","title":"Skript",
		"body_md":`+strconv.Quote(whole)+`,"generated_by":"test"}}}`)
	if result := response["result"].(map[string]any); result["isError"] == true {
		t.Fatalf("write_markdown_file failed: %v", result)
	}

	read := func(offset int) map[string]any {
		t.Helper()
		_, response := post(t, handler, "read", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":
			{"name":"get_file_text","arguments":{"file_id":1,"offset":`+strconv.Itoa(offset)+`}}}`)
		return response["result"].(map[string]any)["structuredContent"].(map[string]any)
	}

	var pieces strings.Builder
	first := read(0)
	if first["chars"] != float64(len([]rune(whole))) {
		t.Fatalf("chars = %v, want %d", first["chars"], len([]rune(whole)))
	}
	piece := first["text"].(string)
	if len([]rune(piece)) > defaultTextChars {
		t.Fatalf("the first piece is %d characters long", len([]rune(piece)))
	}
	if !strings.HasSuffix(piece, "\n") {
		t.Fatalf("a piece has to end on a whole line: %q", piece[len(piece)-40:])
	}
	pieces.WriteString(piece)

	for next, ok := first["next_offset"]; ok; next, ok = first["next_offset"] {
		first = read(int(next.(float64)))
		pieces.WriteString(first["text"].(string))
	}
	if pieces.String() != whole {
		t.Fatalf("the pieces do not add up to the document: %d of %d characters",
			len([]rune(pieces.String())), len([]rune(whole)))
	}
}

// An original is read page by page without being extracted first, and a file
// that has no pages says so.
func TestPagesNeedAPDFOrADeck(t *testing.T) {
	handler := testHandler(t)

	_, response := post(t, handler, "write", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":
		{"name":"write_markdown_file","arguments":{"module_id":1,"area":"ai","title":"Notes",
		"body_md":"## Topics","generated_by":"test"}}}`)
	if result := response["result"].(map[string]any); result["isError"] == true {
		t.Fatalf("write_markdown_file failed: %v", result)
	}

	_, response = post(t, handler, "read", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":
		{"name":"get_file_pages","arguments":{"file_id":1,"pages":"2"}}}`)
	result := response["result"].(map[string]any)
	if result["isError"] != true {
		t.Fatalf("a markdown file has no pages: %v", result)
	}
	if message := refusal(t, result); !strings.Contains(message, "no pages or slides") {
		t.Fatalf("unhelpful refusal: %q", message)
	}

	// A spec that is not a page number is refused before anything is read.
	_, response = post(t, handler, "read", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":
		{"name":"get_file_pages","arguments":{"file_id":1,"pages":"zwei"}}}`)
	result = response["result"].(map[string]any)
	if result["isError"] != true || !strings.Contains(refusal(t, result), "not a page number") {
		t.Fatalf("unexpected answer to a bad spec: %v", result)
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
		case tool["name"] == approveTool:
			// The one tool that is neither: it opens what the session may do,
			// not the data.
			marks[approveTool] = "gate"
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
