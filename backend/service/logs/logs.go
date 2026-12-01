// Package logs keeps the application log in the database as well, so the
// settings page can show what happened without access to the container.
package logs

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"strings"

	"github.com/OfflineBot/noodle/backend/store"
)

// Handler passes every record on to the usual output and keeps the ones worth
// looking at later in the database.
type Handler struct {
	slog.Handler
	db *sql.DB
}

func NewHandler(db *sql.DB, next slog.Handler) *Handler {
	return &Handler{Handler: next, db: db}
}

func (h *Handler) Handle(ctx context.Context, record slog.Record) error {
	detail, clean := attrs(record)
	if record.Level >= slog.LevelInfo {
		// A failed write must stay silent: logging it would come back here.
		store.AddLog(h.db, strings.ToLower(record.Level.String()), record.Message, detail)
	}
	// The record passed on carries the same redaction, so nothing identifying
	// reaches the container log either.
	next := slog.NewRecord(record.Time, record.Level, record.Message, record.PC)
	next.AddAttrs(clean...)
	return h.Handler.Handle(ctx, next)
}

// hidden are attribute keys whose value never belongs in a log: the Moodle
// library names the account it logs in with, and the log is readable over the
// API and over MCP.
var hidden = map[string]bool{
	"user": true, "username": true, "email": true,
	"password": true, "token": true, "secret": true,
}

func (h *Handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &Handler{Handler: h.Handler.WithAttrs(attrs), db: h.db}
}

func (h *Handler) WithGroup(name string) slog.Handler {
	return &Handler{Handler: h.Handler.WithGroup(name), db: h.db}
}

// attrs renders the attributes for storage and returns them redacted, so both
// outputs show the same thing.
func attrs(record slog.Record) (string, []slog.Attr) {
	var parts []string
	var clean []slog.Attr
	record.Attrs(func(a slog.Attr) bool {
		if hidden[strings.ToLower(a.Key)] {
			a = slog.String(a.Key, "***")
		}
		parts = append(parts, fmt.Sprintf("%s=%v", a.Key, a.Value))
		clean = append(clean, a)
		return true
	})
	return strings.Join(parts, " "), clean
}
