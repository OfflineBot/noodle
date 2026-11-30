// Package mcp exposes the modules, originals and prepared contents to AI agents
// over MCP (streamable HTTP). Read tokens get the reading tools, write tokens
// additionally get the tools that prepare content.
package mcp

import (
	"database/sql"
	"net/http"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/OfflineBot/noodle/backend/service/content"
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
	Content *content.Service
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

// authorized answers an unknown token with 401 instead of a protocol error.
func authorized(authorize func(string) Role, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if authorize(bearer(r)) == RoleNone {
			w.Header().Set("WWW-Authenticate", `Bearer realm="noodle"`)
			http.Error(w, "bearer token required", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func bearer(r *http.Request) string {
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}

func newServer(d Deps, role Role) *sdk.Server {
	server := sdk.NewServer(&sdk.Implementation{
		Name:        "noodle",
		Title:       "noodle exam preparation",
		Description: "Moodle course material per module: originals, extracted text and prepared contents.",
		Version:     d.Version,
	}, nil)

	addReadTools(server, d)
	if role == RoleWrite {
		addWriteTools(server, d)
	}
	return server
}
