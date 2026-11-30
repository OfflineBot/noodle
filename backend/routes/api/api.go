// Package api serves the REST endpoints; MCP and frontend use the same services.
package api

import (
	"database/sql"
	"errors"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/OfflineBot/noodle/backend/service/content"
	"github.com/OfflineBot/noodle/backend/service/filestore"
	syncsvc "github.com/OfflineBot/noodle/backend/service/sync"
	"github.com/OfflineBot/noodle/backend/store"
)

type Handler struct {
	DB *sql.DB
	// DefaultInterval is the sync interval from the configuration file.
	DefaultInterval time.Duration
	Files           *filestore.Store
	Content         *content.Service
	Sync            *syncsvc.Service
}

func Register(r fiber.Router, h *Handler) {
	r.Get("/areas", h.listAreas)

	r.Get("/modules", h.listModules)
	r.Get("/modules/:id", h.getModule)
	r.Put("/modules/:id/description", h.putDescription)

	r.Get("/modules/:id/files", h.listFiles)
	r.Post("/modules/:id/files", h.uploadFile)
	r.Get("/files/:id", h.getFile)
	r.Get("/files/:id/raw", h.rawFile)
	r.Get("/files/:id/text", h.fileText)
	r.Delete("/files/:id", h.deleteFile)

	r.Get("/modules/:id/contents", h.listContents)
	r.Post("/modules/:id/contents", h.createContent)
	r.Get("/contents/:id", h.getContent)
	r.Put("/contents/:id", h.updateContent)
	r.Delete("/contents/:id", h.deleteContent)

	r.Get("/search", h.search)

	r.Get("/sync", h.syncStatus)
	r.Post("/sync", h.runSync)
	r.Put("/sync/interval", h.setInterval)
}

// fail maps service errors onto HTTP status codes.
func fail(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return fiber.NewError(fiber.StatusNotFound, err.Error())
	case errors.Is(err, syncsvc.ErrAlreadyRunning):
		return fiber.NewError(fiber.StatusConflict, err.Error())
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
