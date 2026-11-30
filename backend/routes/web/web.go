// Package web serves the server rendered frontend.
package web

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
	DB              *sql.DB
	Files           *filestore.Store
	Content         *content.Service
	Sync            *syncsvc.Service
	DefaultInterval time.Duration
}

// Register mounts the pages that need a session; login lives in RegisterPublic.
func Register(r fiber.Router, h *Handler) {
	r.Get("/", h.index)
	r.Get("/search", h.search)
	r.Post("/sync", h.runSync)
	r.Post("/settings/interval", h.setInterval)

	r.Get("/modules/:id", h.module)
	r.Post("/modules/:id/description", h.saveDescription)
	r.Post("/modules/:id/contents", h.createContent)
	r.Post("/modules/:id/upload", h.upload)

	r.Post("/preview", h.preview)

	r.Get("/files/:id/raw", h.rawFile)
	r.Get("/files/:id/text", h.fileText)
	r.Post("/files/:id/delete", h.deleteFile)
	r.Post("/contents/:id/delete", h.deleteContent)
}

func id(c *fiber.Ctx) (int, error) {
	value, err := c.ParamsInt("id")
	if err != nil || value <= 0 {
		return 0, fiber.NewError(fiber.StatusBadRequest, "invalid id")
	}
	return value, nil
}

func fail(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return fiber.NewError(fiber.StatusNotFound, err.Error())
	}
	return fiber.NewError(fiber.StatusBadRequest, err.Error())
}

// back returns to the page the form was submitted from.
func back(c *fiber.Ctx, fallback string) error {
	target := c.FormValue("return_to")
	if target == "" {
		target = fallback
	}
	return c.Redirect(target, fiber.StatusSeeOther)
}
