package extract

import (
	"database/sql"
	"errors"
	"log/slog"

	"github.com/OfflineBot/noodle/backend/store"
)

// Store extracts the text of a stored file and saves it as prepared content.
// Unsupported file types are skipped; a failure never fails the caller's work.
func Store(db *sql.DB, fileID int, path, mime, filename string) {
	result, err := Text(path, mime, filename, "")
	if errors.Is(err, ErrUnsupported) {
		return
	}
	if err != nil {
		slog.Warn("extraction failed", "file", filename, "err", err)
		return
	}
	if err := store.SetExtraction(db, fileID, result.Text, result.Extractor); err != nil {
		slog.Error("extraction not stored", "file", filename, "err", err)
	}
}
