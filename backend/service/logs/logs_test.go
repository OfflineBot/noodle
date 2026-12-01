package logs

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/OfflineBot/noodle/backend/store"
)

// Whoever the Moodle account belongs to must not end up in a log that the API
// and MCP hand out.
func TestTheAccountIsNotLogged(t *testing.T) {
	db, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	logger := slog.New(NewHandler(db, slog.NewTextHandler(io.Discard, nil)))
	logger.Info("moodle: token obtained", "user", "Firstname.Lastname-25", "base_url", "https://moodle.example.de")

	entries, err := store.ListLogs(db, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("entries = %+v", entries)
	}
	if got := entries[0].Detail; got != "user=*** base_url=https://moodle.example.de" {
		t.Fatalf("detail = %q", got)
	}
}

func TestOnlyInfoAndAboveIsKept(t *testing.T) {
	db, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	handler := NewHandler(db, slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelDebug}))
	logger := slog.New(handler)
	logger.Debug("next sync scheduled", "in", "30m")
	logger.Error("sync failed", "err", "timeout")

	entries, err := store.ListLogs(db, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Level != "error" {
		t.Fatalf("entries = %+v", entries)
	}
	_ = context.Background()
}
