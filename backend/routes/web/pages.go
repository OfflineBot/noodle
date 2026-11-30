package web

import (
	"github.com/gofiber/fiber/v2"

	"github.com/OfflineBot/noodle/backend/service/areas"
	"github.com/OfflineBot/noodle/backend/store"
)

type areaTab struct {
	Key         string
	Title       string
	ReadOnly    bool
	AllowsFiles bool
	Kinds       []string
	Count       int
}

// shell collects the data every page needs: the module list and the sync state.
func (h *Handler) shell(c *fiber.Ctx) (fiber.Map, error) {
	modules, err := store.ListModules(h.DB)
	if err != nil {
		return nil, fail(err)
	}
	status, err := h.Sync.Status(h.DefaultInterval)
	if err != nil {
		return nil, fail(err)
	}
	return fiber.Map{
		"Modules": modules,
		"Sync":    status,
		"Path":    c.Path(),
	}, nil
}

func (h *Handler) index(c *fiber.Ctx) error {
	data, err := h.shell(c)
	if err != nil {
		return err
	}
	return c.Render("index", data, "layouts/main")
}

func (h *Handler) module(c *fiber.Ctx) error {
	moduleID, err := id(c)
	if err != nil {
		return err
	}
	module, err := store.GetModule(h.DB, moduleID)
	if err != nil {
		return fail(err)
	}
	counts, err := store.AreaCounts(h.DB, moduleID)
	if err != nil {
		return fail(err)
	}

	active := c.Query("area", areas.Original)
	area, err := areas.Get(active)
	if err != nil {
		return fail(err)
	}

	tabs := make([]areaTab, 0, len(areas.All()))
	for _, a := range areas.All() {
		tabs = append(tabs, tab(a, counts[a.Key()]))
	}
	files, err := store.ListFiles(h.DB, moduleID, active)
	if err != nil {
		return fail(err)
	}
	archived, err := store.ListArchivedFiles(h.DB, moduleID, active)
	if err != nil {
		return fail(err)
	}

	data, err := h.shell(c)
	if err != nil {
		return err
	}
	data["Module"] = module
	data["Description"] = renderMarkdown(module.DescriptionMD)
	data["Tabs"] = tabs
	data["Area"] = tab(area, counts[area.Key()])
	data["Files"] = files
	data["Archived"] = archived
	data["Edit"] = c.Query("edit") != ""
	return c.Render("module", data, "layouts/main")
}

func tab(a areas.Area, count int) areaTab {
	return areaTab{
		Key:         a.Key(),
		Title:       a.Title(),
		ReadOnly:    a.ReadOnly(),
		AllowsFiles: a.AllowsFiles(),
		Kinds:       a.Kinds(),
		Count:       count,
	}
}

func (h *Handler) fileText(c *fiber.Ctx) error {
	fileID, err := id(c)
	if err != nil {
		return err
	}
	file, err := store.GetFile(h.DB, fileID)
	if err != nil {
		return fail(err)
	}
	text, err := store.GetExtraction(h.DB, fileID)
	if err != nil {
		return fail(err)
	}
	data, err := h.shell(c)
	if err != nil {
		return err
	}
	data["File"] = file
	data["Text"] = text
	data["Rendered"] = renderMarkdown(text)
	data["IsMarkdown"] = file.DocType == "markdown"
	return c.Render("filetext", data, "layouts/main")
}

// editFile opens a markdown file of a writable area in the editor.
func (h *Handler) editFile(c *fiber.Ctx) error {
	fileID, err := id(c)
	if err != nil {
		return err
	}
	file, err := store.GetFile(h.DB, fileID)
	if err != nil {
		return fail(err)
	}
	if _, err := areas.Writable(file.Area); err != nil {
		return fail(err)
	}
	body, err := h.Content.Body(fileID)
	if err != nil {
		return fail(err)
	}

	data, err := h.shell(c)
	if err != nil {
		return err
	}
	data["File"] = file
	data["Body"] = body
	data["Rendered"] = renderMarkdown(body)
	return c.Render("fileedit", data, "layouts/main")
}

func (h *Handler) search(c *fiber.Ctx) error {
	query := c.Query("q")
	hits, err := store.Search(h.DB, query, c.QueryInt("module"), 50)
	if err != nil {
		return fail(err)
	}
	data, err := h.shell(c)
	if err != nil {
		return err
	}
	data["Query"] = query
	data["Hits"] = hits
	return c.Render("search", data, "layouts/main")
}

// settings holds the scheduler interval and the Moodle connection.
func (h *Handler) settings(c *fiber.Ctx) error {
	status, err := h.Account.Status()
	if err != nil {
		return fail(err)
	}
	data, err := h.shell(c)
	if err != nil {
		return err
	}
	baseURL := status.BaseURL
	if baseURL == "" {
		baseURL = h.MoodleBaseURL
	}
	data["Moodle"] = status
	data["MaxFileMB"] = h.Sync.MaxFileMB()
	data["MoodleBaseURL"] = baseURL
	data["MoodleMock"] = h.MoodleMock
	data["Saved"] = c.Query("saved") != ""
	data["Error"] = c.Query("error")
	return c.Render("settings", data, "layouts/main")
}

// syncStatus is polled by the frontend while Moodle is being read.
func (h *Handler) syncStatus(c *fiber.Ctx) error {
	status, err := h.Sync.Status(h.DefaultInterval)
	if err != nil {
		return fail(err)
	}
	return c.Render("fragments/sync", fiber.Map{"Sync": status})
}

// preview renders the markdown of an editor; the textarea posts it while typing.
func (h *Handler) preview(c *fiber.Ctx) error {
	c.Set(fiber.HeaderContentType, fiber.MIMETextHTMLCharsetUTF8)
	return c.SendString(string(renderMarkdown(c.FormValue("markdown"))))
}
