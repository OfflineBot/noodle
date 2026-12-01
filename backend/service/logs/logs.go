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
	if record.Level >= slog.LevelInfo {
		// A failed write must stay silent: logging it would come back here.
		store.AddLog(h.db, strings.ToLower(record.Level.String()), record.Message, attrs(record))
	}
	return h.Handler.Handle(ctx, record)
}

func (h *Handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &Handler{Handler: h.Handler.WithAttrs(attrs), db: h.db}
}

func (h *Handler) WithGroup(name string) slog.Handler {
	return &Handler{Handler: h.Handler.WithGroup(name), db: h.db}
}

func attrs(record slog.Record) string {
	var parts []string
	record.Attrs(func(a slog.Attr) bool {
		parts = append(parts, fmt.Sprintf("%s=%v", a.Key, a.Value))
		return true
	})
	return strings.Join(parts, " ")
}
