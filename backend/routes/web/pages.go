package web

import (
	"errors"
	"fmt"
	"slices"

	"github.com/gofiber/fiber/v2"

	"github.com/OfflineBot/noodle/backend/service/areas"
	"github.com/OfflineBot/noodle/backend/service/moodle"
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
// Running and past courses are separate, so a long list of old courses does not
// bury the ones in use.
func (h *Handler) shell(c *fiber.Ctx) (fiber.Map, error) {
	modules, err := store.ListModules(h.DB)
	if err != nil {
		return nil, fail(err)
	}
	status, err := h.Sync.Status(h.DefaultInterval)
	if err != nil {
		return nil, fail(err)
	}
	active := make([]store.Module, 0, len(modules))
	var past []store.Module
	pastOpen := false
	for _, m := range modules {
		if m.Active {
			active = append(active, m)
			continue
		}
		past = append(past, m)
		// A past course that is open keeps its group unfolded.
		if c.Path() == fmt.Sprintf("/modules/%d", m.ID) {
			pastOpen = true
		}
	}
	return fiber.Map{
		"Modules":  active,
		"Past":     past,
		"PastOpen": pastOpen,
		"Sync":     status,
		"Path":     c.Path(),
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
	// Big files work like any other, they only sit in their own section so they
	// do not clutter the list of what is normally read.
	normal := make([]store.File, 0, len(files))
	var big []store.File
	for _, f := range files {
		if f.Big {
			big = append(big, f)
			continue
		}
		normal = append(normal, f)
	}
	data, err := h.shell(c)
	if err != nil {
		return err
	}
	data["Module"] = module
	data["Description"] = renderMarkdown(module.DescriptionMD)
	data["Tabs"] = tabs
	data["Area"] = tab(area, counts[area.Key()])
	data["Files"] = normal
	data["Big"] = big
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
	// An image has no text unless OCR was asked for, and a file can be opened
	// before its text is there.
	text, err := store.GetExtraction(h.DB, fileID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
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
	data["IsImage"] = file.DocType == "image"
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
	modules, err := store.ListModules(h.DB)
	if err != nil {
		return fail(err)
	}
	data["Query"] = query
	data["Groups"] = groupHits(hits, modules)
	data["Hits"] = hits
	return c.Render("search", data, "layouts/main")
}

// hitGroup collects the hits of one module, so a search over every course does
// not mix them up.
type hitGroup struct {
	Module store.Module
	Hits   []store.SearchHit
}

func groupHits(hits []store.SearchHit, modules []store.Module) []hitGroup {
	byID := make(map[int]store.Module, len(modules))
	for _, m := range modules {
		byID[m.ID] = m
	}
	var groups []hitGroup
	index := make(map[int]int, len(modules))
	for _, hit := range hits {
		at, ok := index[hit.ModuleID]
		if !ok {
			groups = append(groups, hitGroup{Module: byID[hit.ModuleID]})
			at = len(groups) - 1
			index[hit.ModuleID] = at
		}
		groups[at].Hits = append(groups[at].Hits, hit)
	}
	return groups
}

// general is the one markdown document that counts for all modules.
func (h *Handler) general(c *fiber.Ctx) error {
	body, err := store.GeneralInfo(h.DB)
	if err != nil {
		return fail(err)
	}
	data, err := h.shell(c)
	if err != nil {
		return err
	}
	data["Body"] = body
	data["Rendered"] = renderMarkdown(body)
	data["Edit"] = c.Query("edit") != "" || body == ""
	return c.Render("general", data, "layouts/main")
}

// settings holds the scheduler interval, the big file limit, the Moodle
// connection and the log.
func (h *Handler) settings(c *fiber.Ctx) error {
	data, err := h.settingsData(c, nil)
	if err != nil {
		return err
	}
	return c.Render("settings", data, "layouts/main")
}

// checkMoodle tests the connection step by step and shows which step fails. It
// sits in the same form as Save, so what is typed is tested and stays in the
// fields; a password that was only typed is used once and not stored.
func (h *Handler) checkMoodle(c *fiber.Ctx) error {
	baseURL, username := c.FormValue("base_url"), c.FormValue("username")
	password := c.FormValue("password")

	checks := h.Moodle.Diagnose()
	if baseURL != "" && password != "" {
		checks = h.Account.Probe(baseURL, username, password)
	}
	data, err := h.settingsData(c, checks)
	if err != nil {
		return err
	}
	if baseURL != "" {
		data["MoodleBaseURL"] = baseURL
	}
	return c.Render("settings", data, "layouts/main")
}

func (h *Handler) settingsData(c *fiber.Ctx, checks []moodle.Check) (fiber.Map, error) {
	status, err := h.Account.Status()
	if err != nil {
		return nil, fail(err)
	}
	data, err := h.shell(c)
	if err != nil {
		return nil, err
	}
	baseURL := status.BaseURL
	if baseURL == "" {
		baseURL = h.MoodleBaseURL
	}
	entries, err := store.ListLogs(h.DB, 200)
	if err != nil {
		return nil, fail(err)
	}
	data["Moodle"] = status
	data["Checks"] = checks
	data["Logs"] = entries
	data["MaxFileMB"] = h.Sync.MaxFileMB()
	data["Intervals"] = intervalOptions(int(h.Sync.Interval(h.DefaultInterval).Minutes()))
	data["MoodleBaseURL"] = baseURL
	data["Saved"] = c.Query("saved") != ""
	data["Error"] = c.Query("error")
	return data, nil
}

type intervalOption struct {
	Minutes int
	Label   string
	Active  bool
}

// intervalPresets are the intervals worth one click; a value set over the API
// still shows up as its own option.
var intervalPresets = []int{15, 30, 60, 180, 360, 720, 1440}

func intervalOptions(current int) []intervalOption {
	minutes := slices.Clone(intervalPresets)
	if !slices.Contains(minutes, current) && current > 0 {
		minutes = append(minutes, current)
		slices.Sort(minutes)
	}
	options := make([]intervalOption, 0, len(minutes))
	for _, m := range minutes {
		options = append(options, intervalOption{Minutes: m, Label: intervalLabel(m), Active: m == current})
	}
	return options
}

func intervalLabel(minutes int) string {
	switch {
	case minutes%1440 == 0:
		return fmt.Sprintf("%dd", minutes/1440)
	case minutes%60 == 0:
		return fmt.Sprintf("%dh", minutes/60)
	default:
		return fmt.Sprintf("%dm", minutes)
	}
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
