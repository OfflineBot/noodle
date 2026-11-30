package api

import (
	"github.com/gofiber/fiber/v2"

	"github.com/OfflineBot/noodle/backend/service/areas"
	"github.com/OfflineBot/noodle/backend/service/content"
	"github.com/OfflineBot/noodle/backend/store"
)

func (h *Handler) listAreas(c *fiber.Ctx) error {
	out := make([]fiber.Map, 0, len(areas.All()))
	for _, a := range areas.All() {
		out = append(out, fiber.Map{
			"key":          a.Key(),
			"title":        a.Title(),
			"read_only":    a.ReadOnly(),
			"kinds":        a.Kinds(),
			"allows_files": a.AllowsFiles(),
		})
	}
	return c.JSON(out)
}

func (h *Handler) listModules(c *fiber.Ctx) error {
	modules, err := store.ListModules(h.DB)
	if err != nil {
		return fail(err)
	}
	return c.JSON(modules)
}

func (h *Handler) getModule(c *fiber.Ctx) error {
	moduleID, err := id(c)
	if err != nil {
		return err
	}
	module, err := store.GetModule(h.DB, moduleID)
	if err != nil {
		return fail(err)
	}
	return c.JSON(module)
}

func (h *Handler) putDescription(c *fiber.Ctx) error {
	moduleID, err := id(c)
	if err != nil {
		return err
	}
	var body struct {
		Markdown string `json:"markdown"`
	}
	if err := c.BodyParser(&body); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid body")
	}
	if err := store.UpdateModuleDescription(h.DB, moduleID, body.Markdown); err != nil {
		return fail(err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *Handler) listFiles(c *fiber.Ctx) error {
	moduleID, err := id(c)
	if err != nil {
		return err
	}
	files, err := store.ListFiles(h.DB, moduleID, c.Query("area"))
	if err != nil {
		return fail(err)
	}
	return c.JSON(files)
}

func (h *Handler) getFile(c *fiber.Ctx) error {
	fileID, err := id(c)
	if err != nil {
		return err
	}
	file, err := store.GetFile(h.DB, fileID)
	if err != nil {
		return fail(err)
	}
	return c.JSON(file)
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
	if file.Mime != "" {
		c.Type("")
		c.Set(fiber.HeaderContentType, file.Mime)
	}
	return c.SendFile(path)
}

func (h *Handler) fileText(c *fiber.Ctx) error {
	fileID, err := id(c)
	if err != nil {
		return err
	}
	text, err := store.GetExtraction(h.DB, fileID)
	if err != nil {
		return fail(err)
	}
	return c.JSON(fiber.Map{"file_id": fileID, "text": text})
}

func (h *Handler) uploadFile(c *fiber.Ctx) error {
	moduleID, err := id(c)
	if err != nil {
		return err
	}
	header, err := c.FormFile("file")
	if err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "form field 'file' required")
	}
	upload, err := header.Open()
	if err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "upload not readable")
	}
	defer upload.Close()

	area := c.FormValue("area", areas.Own)
	fileID, err := h.Content.Upload(moduleID, area, c.FormValue("kind"),
		header.Filename, header.Header.Get("Content-Type"), upload)
	if err != nil {
		return fail(err)
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"id": fileID})
}

func (h *Handler) deleteFile(c *fiber.Ctx) error {
	fileID, err := id(c)
	if err != nil {
		return err
	}
	if err := h.Content.DeleteFile(fileID); err != nil {
		return fail(err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *Handler) listContents(c *fiber.Ctx) error {
	moduleID, err := id(c)
	if err != nil {
		return err
	}
	contents, err := store.ListContents(h.DB, moduleID, c.Query("area"))
	if err != nil {
		return fail(err)
	}
	return c.JSON(contents)
}

func (h *Handler) getContent(c *fiber.Ctx) error {
	contentID, err := id(c)
	if err != nil {
		return err
	}
	item, err := store.GetContent(h.DB, contentID)
	if err != nil {
		return fail(err)
	}
	return c.JSON(item)
}

func (h *Handler) createContent(c *fiber.Ctx) error {
	moduleID, err := id(c)
	if err != nil {
		return err
	}
	var body struct {
		Area        string `json:"area"`
		Kind        string `json:"kind"`
		Title       string `json:"title"`
		BodyMD      string `json:"body_md"`
		GeneratedBy string `json:"generated_by"`
		IsAI        bool   `json:"is_ai"`
		SourceFiles []int  `json:"source_files"`
	}
	if err := c.BodyParser(&body); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid body")
	}
	contentID, err := h.Content.Create(content.Input{
		ModuleID:    moduleID,
		Area:        body.Area,
		Kind:        body.Kind,
		Title:       body.Title,
		BodyMD:      body.BodyMD,
		GeneratedBy: body.GeneratedBy,
		IsAI:        body.IsAI,
		SourceFiles: body.SourceFiles,
	})
	if err != nil {
		return fail(err)
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"id": contentID})
}

func (h *Handler) updateContent(c *fiber.Ctx) error {
	contentID, err := id(c)
	if err != nil {
		return err
	}
	var body struct {
		Title       string `json:"title"`
		BodyMD      string `json:"body_md"`
		GeneratedBy string `json:"generated_by"`
		SourceFiles []int  `json:"source_files"`
	}
	if err := c.BodyParser(&body); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid body")
	}
	if err := h.Content.Update(contentID, body.Title, body.BodyMD, body.GeneratedBy, body.SourceFiles); err != nil {
		return fail(err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *Handler) deleteContent(c *fiber.Ctx) error {
	contentID, err := id(c)
	if err != nil {
		return err
	}
	if err := h.Content.Delete(contentID); err != nil {
		return fail(err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *Handler) search(c *fiber.Ctx) error {
	hits, err := store.Search(h.DB, c.Query("q"), c.QueryInt("module"), c.QueryInt("limit"))
	if err != nil {
		return fail(err)
	}
	return c.JSON(hits)
}

func (h *Handler) syncStatus(c *fiber.Ctx) error {
	out := fiber.Map{"running": h.Sync.Running(), "interval_minutes": int(h.Sync.Interval(h.DefaultInterval).Minutes())}
	run, ok, err := h.Sync.LastRun()
	if err != nil {
		return fail(err)
	}
	if ok {
		out["last_run"] = run
	}
	return c.JSON(out)
}

func (h *Handler) runSync(c *fiber.Ctx) error {
	stats, err := h.Sync.Run("manual")
	if err != nil {
		return fail(err)
	}
	return c.JSON(stats)
}

func (h *Handler) setInterval(c *fiber.Ctx) error {
	var body struct {
		Minutes int `json:"minutes"`
	}
	if err := c.BodyParser(&body); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid body")
	}
	if err := h.Sync.SetInterval(body.Minutes); err != nil {
		return fail(err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}
