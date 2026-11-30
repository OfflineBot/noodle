package web

import (
	"fmt"
	"log/slog"
	"net/url"
	"strconv"

	"github.com/gofiber/fiber/v2"

	"github.com/OfflineBot/noodle/backend/service/areas"
	"github.com/OfflineBot/noodle/backend/service/content"
	"github.com/OfflineBot/noodle/backend/store"
)

func (h *Handler) saveDescription(c *fiber.Ctx) error {
	moduleID, err := id(c)
	if err != nil {
		return err
	}
	if err := store.UpdateModuleDescription(h.DB, moduleID, c.FormValue("description")); err != nil {
		return fail(err)
	}
	return back(c, fmt.Sprintf("/modules/%d", moduleID))
}

// createMarkdown writes a new markdown file into an area.
func (h *Handler) createMarkdown(c *fiber.Ctx) error {
	moduleID, err := id(c)
	if err != nil {
		return err
	}
	area := c.FormValue("area", areas.Own)
	if _, err := h.Content.WriteMarkdown(content.Markdown{
		ModuleID:    moduleID,
		Area:        area,
		Kind:        c.FormValue("kind"),
		Title:       c.FormValue("title"),
		BodyMD:      c.FormValue("body"),
		GeneratedBy: "user",
	}); err != nil {
		return fail(err)
	}
	return back(c, fmt.Sprintf("/modules/%d?area=%s", moduleID, area))
}

// saveFile stores the edited markdown. A changed title renames the file, so no
// copy under the old name is left behind.
func (h *Handler) saveFile(c *fiber.Ctx) error {
	fileID, err := id(c)
	if err != nil {
		return err
	}
	file, err := store.GetFile(h.DB, fileID)
	if err != nil {
		return fail(err)
	}
	title := c.FormValue("title", file.Title)

	newID, err := h.Content.WriteMarkdown(content.Markdown{
		ModuleID:    file.ModuleID,
		Area:        file.Area,
		Kind:        file.Kind,
		Title:       title,
		BodyMD:      c.FormValue("body"),
		GeneratedBy: "user",
		IsAI:        file.IsAI,
		SourceFiles: file.SourceFiles,
	})
	if err != nil {
		return fail(err)
	}
	if newID != fileID {
		if err := h.Content.Delete(fileID); err != nil {
			return fail(err)
		}
	}
	return back(c, fmt.Sprintf("/files/%d/text", newID))
}

func (h *Handler) upload(c *fiber.Ctx) error {
	moduleID, err := id(c)
	if err != nil {
		return err
	}
	header, err := c.FormFile("file")
	if err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "no file selected")
	}
	file, err := header.Open()
	if err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "upload not readable")
	}
	defer file.Close()

	area := c.FormValue("area", areas.Own)
	if _, err := h.Content.Upload(moduleID, area, c.FormValue("kind"),
		header.Filename, header.Header.Get("Content-Type"), file); err != nil {
		return fail(err)
	}
	return back(c, fmt.Sprintf("/modules/%d?area=%s", moduleID, area))
}

func (h *Handler) rawFile(c *fiber.Ctx) error {
	fileID, err := id(c)
	if err != nil {
		return err
	}
	file, err := store.GetFile(h.DB, fileID)
	if err != nil {
		return fail(err)
	}
	path, err := h.Files.Path(file.RelPath)
	if err != nil {
		return fail(err)
	}
	return c.SendFile(path)
}

func (h *Handler) deleteFile(c *fiber.Ctx) error {
	fileID, err := id(c)
	if err != nil {
		return err
	}
	if err := h.Content.Delete(fileID); err != nil {
		return fail(err)
	}
	return back(c, "/")
}

// runSync starts the sync and returns at once; the page polls for its progress.
func (h *Handler) runSync(c *fiber.Ctx) error {
	if err := h.Sync.Start("manual"); err != nil {
		return fail(err)
	}
	return back(c, "/")
}

func (h *Handler) setInterval(c *fiber.Ctx) error {
	minutes, err := strconv.Atoi(c.FormValue("minutes"))
	if err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "minutes must be a number")
	}
	if err := h.Sync.SetInterval(minutes); err != nil {
		return fail(err)
	}
	return back(c, "/settings?saved=1")
}

// saveMoodle takes email and password once and keeps neither readable. A first
// sync starts right away, which is what the user wants after connecting.
func (h *Handler) saveMoodle(c *fiber.Ctx) error {
	err := h.Account.Save(c.FormValue("base_url"), c.FormValue("email"), c.FormValue("password"))
	if err != nil {
		return c.Redirect("/settings?error="+url.QueryEscape(err.Error()), fiber.StatusSeeOther)
	}
	if err := h.Sync.Start("manual"); err != nil {
		slog.Info("first sync not started", "reason", err)
	}
	return c.Redirect("/settings?saved=1", fiber.StatusSeeOther)
}

func (h *Handler) disconnectMoodle(c *fiber.Ctx) error {
	if err := h.Account.Clear(); err != nil {
		return fail(err)
	}
	return c.Redirect("/settings", fiber.StatusSeeOther)
}
