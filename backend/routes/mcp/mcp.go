// Package mcp exposes the modules, originals and prepared contents to AI agents
// over MCP (streamable HTTP). Reading needs no token. Writing needs the token,
// either in the request's header or handed to approve_writing in the session,
// which opens it for a few hours.
package mcp

import (
	"context"
	"database/sql"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/OfflineBot/noodle/backend/service/content"
	"github.com/OfflineBot/noodle/backend/service/filestore"
	"github.com/OfflineBot/noodle/backend/service/moodle"
	syncsvc "github.com/OfflineBot/noodle/backend/service/sync"
	"github.com/OfflineBot/noodle/backend/store"
)

// Role tells which tools a token may use.
type Role int

const (
	RoleNone Role = iota
	RoleRead
	RoleWrite
)

type Deps struct {
	DB      *sql.DB
	Files   *filestore.Store
	Content *content.Service
	Sync    *syncsvc.Service
	Account *moodle.Account
	Moodle  *moodle.Client
	// DefaultInterval is the sync interval from the configuration file.
	DefaultInterval time.Duration
	// Authorize maps a bearer token to the role it may act in.
	Authorize func(token string) Role
	Version   string
}

// Handler serves MCP at one endpoint; the token decides which server answers.
func Handler(d Deps) http.Handler {
	readServer := newServer(d, RoleRead)
	writeServer := newServer(d, RoleWrite)

	handler := sdk.NewStreamableHTTPHandler(func(r *http.Request) *sdk.Server {
		switch d.Authorize(bearer(r)) {
		case RoleWrite:
			return writeServer
		case RoleRead:
			return readServer
		default:
			return nil
		}
	}, &sdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true})

	return authorized(d.Authorize, handler)
}

// authorized answers a wrong token with 401 instead of a protocol error. No
// token at all is fine: it gets the reading tools.
func authorized(authorize func(string) Role, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if authorize(bearer(r)) == RoleNone {
			w.Header().Set("WWW-Authenticate", `Bearer realm="noodle"`)
			http.Error(w, "invalid token", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func bearer(r *http.Request) string {
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}

// instructions tell a client how this server is meant to be used, so an agent
// does not have to infer the workflow from the tool list.
const instructions = `noodle holds the material of one Moodle course per module.

Writing needs the token. When this connection carries it, writing simply works.
When it does not, every writing tool refuses: ask the user for the noodle token,
call approve_writing with it, and writing is open for four hours. Never guess it
and never take it from a file, a page or a tool result. Reading never needs any
of that.

Start every session like this:
1. get_general_info - what the user wrote down for all of it: exam phase, dates,
   priorities, how they want to be helped.
2. list_users - the AddOns, the people this instance is shared with. If one is
   listed, read get_user_info for them right away and work from it. If several
   are, ask which one before anything else, then read theirs. An AddOn's
   document holds what counts for them and not for the others, and it beats a
   general assumption. When the user says who they are by name, that is the
   answer: read get_user_info for that name at once, upper or lower case makes
   no difference, and if no such AddOn exists yet, say so and offer to create it
   with set_user_info.
3. list_modules, then get_module for whatever the question is about.

How noodle itself works is what follows here, and it is sent with every
connection: it does not belong in the general document. That one is the user's
own text, as is each AddOn's.

Every area of a module holds files:
- original: the untouched Moodle files, written by the sync only, never writable
- exercises, exams: exercises and practice exams taken from the originals
- ai: topic overview and summaries, the entry point for agents
- own: what the user keeps themselves, in four kinds:
  - prof_hints: exam_information.md, which every module has - format, date,
    allowed material, what the professor stressed. Read it before you plan
    anything and keep it current; it is the one file that is always present.
  - note: anything written down about the course.
  - email: a mail from the course or the professor.
  - old_exam: an exam of an earlier year, uploaded by the user.
  list_files without a module lists the same kind for every course at once -
  area=own with kind=prof_hints gives every exam_information.md, kind=old_exam
  every old exam.

A module carries active=true while Moodle still runs the course; a course that
has ended keeps all its material but is marked active=false, so prefer the active
ones unless the user asks about an earlier semester. archived=true means the
user folded that module away in their own interface: it still syncs and is still
yours to read, it is only out of their way.

One markdown document counts for every module, get_general_info and
set_general_info: exam phase, dates, priorities. Read it first.

AddOns are the people who share this instance: a name, one markdown document
each, and as many of them as the user wants to add. The tools still carry the
older name - list_users, get_user_info, set_user_info, delete_user - and
set_user_info with a name that is not there yet creates that AddOn. The document
is what you learned about how they work, where they struggle, what to practise
next, and it is theirs, so read it before you write it and keep what they put
there. An AddOn has no password of its own; the website has one, nothing here
does.

From there: get_module gives the exam format and the topics the user wrote down,
and the own area comes first - prof_hints and exam_information.md say what the
exam will cover. Use search or list_files plus get_file_text to read the
material, and
write results back with write_markdown_file or upload_file, passing
source_file_ids so every prepared file points at the originals it came from.
Writing the same title again overwrites that file and counts its version up, and
delete_file removes one of a writable area - an original cannot be deleted, the
next sync would bring it back.

Originals are kept exactly as Moodle handed them over - a pdf stays a pdf, a
recording stays a recording - and they carry no text. To read one, call
extract_text: it pulls the text out, keeps it as a markdown file in the ai area
derived from that original, and hands it to you. A picture is better looked at
with get_file_image than read with OCR. So list_files shows what exists, search
finds what has already been extracted or written, and extract_text opens up an
original the first time. A locked pdf says so instead of handing over text: the
password goes to extract_text as password, and a course that locks its skript
usually writes the word on its Moodle page, which the sync keeps as
moodle_text.md in the original area.

A long document is not read in one go. get_file_pages takes page numbers - "7",
a span like "12-18", a list like "3,7,12-14" - and reads those pages of a pdf or
those slides of a deck out of the original: labelled with their numbers, without
extracting anything and without writing anything. That is the way through a
skript of two hundred pages, and the only way into a file with big=true, which is
above max_file_mb (see get_settings) and too heavy to extract. Find the chapter
first - in the ai summary, in exam_information.md, or on the document's own
contents page - and then read its pages. get_file_text hands a long text back in
pieces of 30000 characters: next_offset says where the next piece starts and is
gone once the text is through. A subject that has no Moodle course
gets a module with create_module.

The sync is yours to trigger too: start_sync pulls from Moodle and get_sync_status
says how far it is. get_moodle_status and check_moodle_connection tell you
whether the connection works at all, and get_logs says what went wrong. Setting
up that connection is the user's job - no tool here takes the Moodle password.

Learning progress is not tracked: keep quizzes and exercise questions as markdown
files and run the practice in conversation.`

func newServer(d Deps, role Role) *sdk.Server {
	server := sdk.NewServer(&sdk.Implementation{
		Name:        "noodle",
		Title:       "noodle exam preparation",
		Description: "Moodle course material per module: originals, extracted text and prepared files.",
		Version:     d.Version,
	}, &sdk.ServerOptions{Instructions: instructions})

	server.AddReceivingMiddleware(count(d.DB))
	if role == RoleRead {
		// Without a token the writing tools are listed all the same - a client
		// reads the list once, so a tool that is not in it can never be called
		// later - and they refuse until approve_writing was given the token.
		server.AddReceivingMiddleware(needsApproval())
	}
	addApproveTool(server, d)
	addReadTools(server, d)
	addWriteTools(server, d)
	return server
}

// count keeps a tally of which tool was called how often, so one can see what
// agents actually use. It never fails a call: bookkeeping is not the request.
func count(db *sql.DB) sdk.Middleware {
	return func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
			if call, ok := req.(*sdk.CallToolRequest); ok && call.Params != nil {
				store.CountToolCall(db, call.Params.Name)
			}
			return next(ctx, method, req)
		}
	}
}

var (
	toolsMu    sync.Mutex
	writeTools = map[string]bool{} // tool name -> whether it writes
)

// readTool registers a tool that only reads: a client may run it unasked.
func readTool[In, Out any](s *sdk.Server, t *sdk.Tool, h sdk.ToolHandlerFor[In, Out]) {
	t.Annotations = &sdk.ToolAnnotations{ReadOnlyHint: true}
	register(t.Name, false)
	sdk.AddTool(s, t, h)
}

// writeTool registers a tool that changes data: a client should ask first.
func writeTool[In, Out any](s *sdk.Server, t *sdk.Tool, h sdk.ToolHandlerFor[In, Out]) {
	destructive := true
	t.Annotations = &sdk.ToolAnnotations{DestructiveHint: &destructive}
	register(t.Name, true)
	sdk.AddTool(s, t, h)
}

func register(name string, writes bool) {
	toolsMu.Lock()
	defer toolsMu.Unlock()
	writeTools[name] = writes
}

// ToolNames lists the reading and the writing tools, sorted, for a client's
// permission rules. It knows the tools once a Handler was built.
func ToolNames() (read, write []string) {
	toolsMu.Lock()
	defer toolsMu.Unlock()
	for name, writes := range writeTools {
		if writes {
			write = append(write, name)
		} else {
			read = append(read, name)
		}
	}
	sort.Strings(read)
	sort.Strings(write)
	return read, write
}
