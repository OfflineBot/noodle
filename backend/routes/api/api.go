// Package api serves the REST endpoints; MCP and frontend use the same services.
package api

import (
	"database/sql"
	"errors"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/OfflineBot/noodle/backend/service/content"
	"github.com/OfflineBot/noodle/backend/service/filestore"
	"github.com/OfflineBot/noodle/backend/service/moodle"
	syncsvc "github.com/OfflineBot/noodle/backend/service/sync"
	"github.com/OfflineBot/noodle/backend/store"
)

type Handler struct {
	DB      *sql.DB
	Files   *filestore.Store
	Content *content.Service
	Sync    *syncsvc.Service
	Account *moodle.Account
	Moodle  *moodle.Client
	// DefaultInterval is the sync interval from the configuration file.
	DefaultInterval time.Duration
	// Token is handed to a caller that already holds it, for the MCP setup,
	// together with the tool names a client's permission rules need.
	Token     string
	ToolNames func() (read, write []string)
}

// FullAccess is set in the request locals by the auth middleware when the
// caller holds the write token or a frontend session.
const FullAccess = "full_access"

func Register(r fiber.Router, h *Handler) {
	r.Get("/areas", h.listAreas)

	r.Get("/session", func(c *fiber.Ctx) error {
		full, _ := c.Locals(FullAccess).(bool)
		return c.JSON(fiber.Map{"ok": true, "write": full})
	})

	r.Get("/general", h.getGeneral)
	r.Put("/general", h.putGeneral)
	r.Get("/logs", h.listLogs)

	r.Get("/users", h.listUsers)
	r.Get("/users/:username", h.getUser)
	r.Put("/users/:username", h.putUser)
	r.Delete("/users/:username", h.deleteUser)

	r.Get("/modules", h.listModules)
	r.Post("/modules", h.createModule)
	r.Get("/modules/:id", h.getModule)
	r.Get("/modules/:id/areas", h.listModuleAreas)
	r.Delete("/modules/:id", h.deleteModule)
	r.Put("/modules/:id/description", h.putDescription)
	r.Put("/modules/:id/archived", h.putArchived)

	r.Get("/modules/:id/files", h.listFiles)
	r.Get("/modules/:id/zip", h.zipModule)
	r.Post("/modules/:id/files", h.uploadFile)
	r.Post("/modules/:id/markdown", h.writeMarkdown)
	r.Get("/files", h.findFiles)
	r.Get("/files/:id", h.getFile)
	r.Get("/files/:id/raw", h.rawFile)
	r.Get("/files/:id/text", h.fileText)
	r.Get("/files/:id/body", h.getFileBody)
	r.Put("/files/:id/body", h.putFileBody)
	r.Put("/files/:id", h.updateFile)
	r.Post("/files/:id/extract", h.extractText)
	r.Delete("/files/:id", h.deleteFile)

	r.Get("/search", h.search)

	r.Get("/export", h.exportBundle)
	r.Post("/import", h.importBundle)

	r.Get("/sync", h.syncStatus)
	r.Post("/sync", h.runSync)
	r.Post("/sync/error/dismiss", h.dismissSyncError)

	r.Get("/mcp", h.mcpTokens)
	r.Post("/mcp/lock", h.lockMCP)
	r.Get("/stats", h.stats)
	r.Get("/settings", h.getSettings)
	r.Put("/settings", h.putSettings)

	r.Get("/moodle", h.moodleStatus)
	r.Post("/moodle/check", h.checkMoodle)
	r.Put("/moodle", h.saveMoodle)
	r.Delete("/moodle", h.clearMoodle)
}

// fail maps service errors onto HTTP status codes.
func fail(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return fiber.NewError(fiber.StatusNotFound, err.Error())
	case errors.Is(err, syncsvc.ErrAlreadyRunning):
		return fiber.NewError(fiber.StatusConflict, err.Error())
	case errors.Is(err, syncsvc.ErrTooSoon):
		return fiber.NewError(fiber.StatusTooManyRequests, err.Error())
	default:
		return fiber.NewError(fiber.StatusBadRequest, err.Error())
	}
}

func id(c *fiber.Ctx) (int, error) {
	value, err := c.ParamsInt("id")
	if err != nil || value <= 0 {
		return 0, fiber.NewError(fiber.StatusBadRequest, "invalid id")
	}
	return value, nil
}
