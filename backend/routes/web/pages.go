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
	data := fiber.Map{
		"Modules":  modules,
		"Running":  h.Sync.Running(),
		"Interval": int(h.Sync.Interval(h.DefaultInterval).Minutes()),
		"Path":     c.Path(),
	}
	if run, ok, err := h.Sync.LastRun(); err != nil {
		return nil, fail(err)
	} else if ok {
		data["LastRun"] = run
	}
	return data, nil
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
		tabs = append(tabs, areaTab{
			Key:         a.Key(),
			Title:       a.Title(),
			ReadOnly:    a.ReadOnly(),
			AllowsFiles: a.AllowsFiles(),
			Kinds:       a.Kinds(),
			Count:       counts[a.Key()],
		})
	}

	files, err := store.ListFiles(h.DB, moduleID, active)
	if err != nil {
		return fail(err)
	}
	contents, err := store.ListContents(h.DB, moduleID, active)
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
	data["Area"] = areaTab{Key: area.Key(), Title: area.Title(), ReadOnly: area.ReadOnly(),
		AllowsFiles: area.AllowsFiles(), Kinds: area.Kinds(), Count: counts[area.Key()]}
	data["Files"] = files
	data["Contents"] = contents
	data["Edit"] = c.Query("edit") != ""
	return c.Render("module", data, "layouts/main")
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
	return c.Render("filetext", data, "layouts/main")
}

// preview renders the markdown of the editor; the textarea posts it while typing.
func (h *Handler) preview(c *fiber.Ctx) error {
	c.Set(fiber.HeaderContentType, fiber.MIMETextHTMLCharsetUTF8)
	return c.SendString(string(renderMarkdown(c.FormValue("markdown"))))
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
