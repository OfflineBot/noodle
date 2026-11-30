package web

import (
	"fmt"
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

func (h *Handler) createContent(c *fiber.Ctx) error {
	moduleID, err := id(c)
	if err != nil {
		return err
	}
	area := c.FormValue("area", areas.Own)
	if _, err := h.Content.Create(content.Input{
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
	if err := h.Content.DeleteFile(fileID); err != nil {
		return fail(err)
	}
	return back(c, "/")
}

func (h *Handler) deleteContent(c *fiber.Ctx) error {
	contentID, err := id(c)
	if err != nil {
		return err
	}
	if err := h.Content.Delete(contentID); err != nil {
		return fail(err)
	}
	return back(c, "/")
}

func (h *Handler) runSync(c *fiber.Ctx) error {
	if _, err := h.Sync.Run("manual"); err != nil {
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
	return back(c, "/")
}
