// Package web serves the server rendered frontend.
package web

import (
	"database/sql"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/OfflineBot/noodle/backend/service/content"
	"github.com/OfflineBot/noodle/backend/service/filestore"
	"github.com/OfflineBot/noodle/backend/service/moodle"
	syncsvc "github.com/OfflineBot/noodle/backend/service/sync"
	"github.com/OfflineBot/noodle/backend/store"
)

type Handler struct {
	DB              *sql.DB
	Files           *filestore.Store
	Content         *content.Service
	Sync            *syncsvc.Service
	Account         *moodle.Account
	Moodle          *moodle.Client
	MoodleBaseURL   string
	DefaultInterval time.Duration
}

// Register mounts the pages that need a session; login lives in the router.
func Register(r fiber.Router, h *Handler) {
	r.Get("/", h.index)
	r.Get("/search", h.search)
	r.Get("/overview", h.overview)
	r.Post("/overview", h.saveOverview)

	r.Get("/settings", h.settings)
	r.Post("/settings/sync", h.saveSyncSettings)
	r.Post("/settings/moodle", h.saveMoodle)
	r.Post("/settings/moodle/check", h.checkMoodle)
	r.Post("/settings/moodle/disconnect", h.disconnectMoodle)

	r.Get("/sync/status", h.syncStatus)
	r.Post("/sync", h.runSync)
	r.Post("/sync/error/dismiss", h.dismissSyncError)
	r.Post("/preview", h.preview)

	r.Post("/modules", h.createModule)
	r.Get("/modules/:id", h.module)
	r.Post("/modules/:id/delete", h.deleteModule)
	r.Post("/modules/:id/description", h.saveDescription)
	r.Post("/modules/:id/markdown", h.createMarkdown)
	r.Post("/modules/:id/upload", h.upload)

	r.Get("/files/:id/raw", h.rawFile)
	r.Get("/files/:id/text", h.fileText)
	r.Get("/files/:id/edit", h.editFile)
	r.Post("/files/:id", h.saveFile)
	r.Post("/files/:id/ocr", h.readImage)
	r.Post("/files/:id/delete", h.deleteFile)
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

// back returns to the page the form was submitted from: the field a form sets,
// otherwise the page it was sent from, otherwise the fallback.
func back(c *fiber.Ctx, fallback string) error {
	target := c.FormValue("return_to")
	if target == "" {
		target = refererPath(c)
	}
	if target == "" {
		target = fallback
	}
	return c.Redirect(target, fiber.StatusSeeOther)
}

// refererPath keeps only the path of our own referer, so a redirect can never
// be steered somewhere else.
func refererPath(c *fiber.Ctx) string {
	referer, err := url.Parse(c.Get(fiber.HeaderReferer))
	if err != nil || referer.Path == "" || !strings.HasPrefix(referer.Path, "/") {
		return ""
	}
	if referer.Host != "" && referer.Host != string(c.Request().Host()) {
		return ""
	}
	if referer.RawQuery != "" {
		return referer.Path + "?" + referer.RawQuery
	}
	return referer.Path
}
