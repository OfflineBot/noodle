package api

import (
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/OfflineBot/noodle/backend/service/areas"
	"github.com/OfflineBot/noodle/backend/service/content"
	syncsvc "github.com/OfflineBot/noodle/backend/service/sync"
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

// getGeneral returns the markdown that counts for all modules.
func (h *Handler) getGeneral(c *fiber.Ctx) error {
	body, err := store.GeneralInfo(h.DB)
	if err != nil {
		return fail(err)
	}
	return c.JSON(fiber.Map{"markdown": body})
}

func (h *Handler) putGeneral(c *fiber.Ctx) error {
	var body struct {
		Markdown string `json:"markdown"`
	}
	if err := c.BodyParser(&body); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid body")
	}
	if err := store.SetGeneralInfo(h.DB, body.Markdown); err != nil {
		return fail(err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// listUsers names everyone who has a document here, with its size.
func (h *Handler) listUsers(c *fiber.Ctx) error {
	users, err := store.ListUsers(h.DB)
	if err != nil {
		return fail(err)
	}
	return c.JSON(users)
}

// getUser returns one person's document; an unknown name is a 404, so a caller
// can tell "nothing written yet" from "no such user".
func (h *Handler) getUser(c *fiber.Ctx) error {
	user, err := store.GetUser(h.DB, c.Params("username"))
	if err != nil {
		return fail(err)
	}
	return c.JSON(user)
}

// putUser writes that document and creates the user on the way.
func (h *Handler) putUser(c *fiber.Ctx) error {
	var body struct {
		Markdown string `json:"markdown"`
	}
	if err := c.BodyParser(&body); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid body")
	}
	user, err := store.SetUser(h.DB, c.Params("username"), body.Markdown)
	if err != nil {
		return fail(err)
	}
	return c.JSON(user)
}

func (h *Handler) deleteUser(c *fiber.Ctx) error {
	if err := store.DeleteUser(h.DB, c.Params("username")); err != nil {
		return fail(err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *Handler) listLogs(c *fiber.Ctx) error {
	entries, err := store.ListLogs(h.DB, c.QueryInt("limit"))
	if err != nil {
		return fail(err)
	}
	return c.JSON(entries)
}

func (h *Handler) listModules(c *fiber.Ctx) error {
	modules, err := store.ListModules(h.DB)
	if err != nil {
		return fail(err)
	}
	return c.JSON(modules)
}

// listModuleAreas gives a frontend the areas with the file count per area.
func (h *Handler) listModuleAreas(c *fiber.Ctx) error {
	moduleID, err := id(c)
	if err != nil {
		return err
	}
	counts, err := store.AreaCounts(h.DB, moduleID)
	if err != nil {
		return fail(err)
	}
	out := make([]fiber.Map, 0, len(areas.All()))
	for _, a := range areas.All() {
		out = append(out, fiber.Map{
			"key":          a.Key(),
			"title":        a.Title(),
			"read_only":    a.ReadOnly(),
			"kinds":        a.Kinds(),
			"allows_files": a.AllowsFiles(),
			"count":        counts[a.Key()],
		})
	}
	return c.JSON(out)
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

func (h *Handler) putArchived(c *fiber.Ctx) error {
	moduleID, err := id(c)
	if err != nil {
		return err
	}
	var body struct {
		Archived bool `json:"archived"`
	}
	if err := c.BodyParser(&body); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid body")
	}
	if err := store.SetModuleArchived(h.DB, moduleID, body.Archived); err != nil {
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

// findFiles lists across modules, filtered by module, area and kind, which is
// how one reads the same file of every course at once.
func (h *Handler) findFiles(c *fiber.Ctx) error {
	files, err := store.FindFiles(h.DB, store.FileFilter{
		ModuleID: c.QueryInt("module"),
		Area:     c.Query("area"),
		Kind:     c.Query("kind"),
	})
	if err != nil {
		return fail(err)
	}
	return c.JSON(files)
}

func (h *Handler) createModule(c *fiber.Ctx) error {
	var body struct {
		Name      string `json:"name"`
		Shortname string `json:"shortname"`
		Semester  string `json:"semester"`
	}
	if err := c.BodyParser(&body); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid body")
	}
	moduleID, err := h.Content.CreateModule(body.Name, body.Shortname, body.Semester)
	if err != nil {
		return fail(err)
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"id": moduleID})
}

func (h *Handler) deleteModule(c *fiber.Ctx) error {
	moduleID, err := id(c)
	if err != nil {
		return err
	}
	if err := h.Content.DeleteModule(moduleID); err != nil {
		return fail(err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// putFileBody overwrites the markdown of a file and may rename it.
func (h *Handler) putFileBody(c *fiber.Ctx) error {
	fileID, err := id(c)
	if err != nil {
		return err
	}
	var body struct {
		Title  string `json:"title"`
		BodyMD string `json:"body_md"`
	}
	if err := c.BodyParser(&body); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid body")
	}
	newID, err := h.Content.SaveMarkdown(fileID, body.Title, body.BodyMD)
	if err != nil {
		return fail(err)
	}
	return c.JSON(fiber.Map{"id": newID})
}

// getFileBody returns the raw markdown of a file, for an editor.
func (h *Handler) getFileBody(c *fiber.Ctx) error {
	fileID, err := id(c)
	if err != nil {
		return err
	}
	body, err := h.Content.Body(fileID)
	if err != nil {
		return fail(err)
	}
	return c.JSON(fiber.Map{"file_id": fileID, "body_md": body})
}

func (h *Handler) updateFile(c *fiber.Ctx) error {
	fileID, err := id(c)
	if err != nil {
		return err
	}
	var body struct {
		Title string `json:"title"`
		Kind  string `json:"kind"`
	}
	if err := c.BodyParser(&body); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid body")
	}
	if err := h.Content.UpdateMeta(fileID, body.Title, body.Kind); err != nil {
		return fail(err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// extractText pulls the text out of a file on request; the result is a markdown
// file in the ai area, the original stays as it is.
func (h *Handler) extractText(c *fiber.Ctx) error {
	fileID, err := id(c)
	if err != nil {
		return err
	}
	newID, text, err := h.Content.ExtractText(fileID, "user")
	if err != nil {
		return fail(err)
	}
	return c.JSON(fiber.Map{"source_file_id": fileID, "file_id": newID, "text": text})
}

func (h *Handler) getSettings(c *fiber.Ctx) error {
	return c.JSON(fiber.Map{
		"sync_interval_minutes": int(h.Sync.Interval(h.DefaultInterval).Minutes()),
		"min_interval_minutes":  int(syncsvc.MinInterval.Minutes()),
		"max_file_mb":           h.Sync.MaxFileMB(),
	})
}

// putSettings changes the scheduler interval and the size from which a file is
// marked as big.
func (h *Handler) putSettings(c *fiber.Ctx) error {
	var body struct {
		SyncIntervalMinutes *int `json:"sync_interval_minutes"`
		MaxFileMB           *int `json:"max_file_mb"`
	}
	if err := c.BodyParser(&body); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid body")
	}
	if body.SyncIntervalMinutes != nil {
		if err := h.Sync.SetInterval(*body.SyncIntervalMinutes); err != nil {
			return fail(err)
		}
	}
	if body.MaxFileMB != nil {
		if err := h.Sync.SetMaxFileMB(*body.MaxFileMB); err != nil {
			return fail(err)
		}
	}
	return c.SendStatus(fiber.StatusNoContent)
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
	if err := h.Content.Delete(fileID); err != nil {
		return fail(err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// writeMarkdown creates or overwrites a markdown file of a writable area.
func (h *Handler) writeMarkdown(c *fiber.Ctx) error {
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
	fileID, err := h.Content.WriteMarkdown(content.Markdown{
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
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"id": fileID})
}

func (h *Handler) moodleStatus(c *fiber.Ctx) error {
	status, err := h.Account.Status()
	if err != nil {
		return fail(err)
	}
	return c.JSON(status)
}

// saveMoodle takes the credentials once; the password is never returned again.
func (h *Handler) saveMoodle(c *fiber.Ctx) error {
	var body struct {
		BaseURL  string `json:"base_url"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := c.BodyParser(&body); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid body")
	}
	if err := h.Account.Save(body.BaseURL, body.Username, body.Password); err != nil {
		return fail(err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// checkMoodle reports which part of the connection works and which does not. A
// body with credentials tests those instead of the stored ones, without saving.
func (h *Handler) checkMoodle(c *fiber.Ctx) error {
	var body struct {
		BaseURL  string `json:"base_url"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := c.BodyParser(&body); err == nil &&
		body.BaseURL != "" && body.Username != "" && body.Password != "" {
		return c.JSON(fiber.Map{"checks": h.Account.Probe(body.BaseURL, body.Username, body.Password)})
	}
	return c.JSON(fiber.Map{"checks": h.Moodle.Diagnose()})
}

func (h *Handler) clearMoodle(c *fiber.Ctx) error {
	if err := h.Account.Clear(); err != nil {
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
	status, err := h.Sync.Status(h.DefaultInterval)
	if err != nil {
		return fail(err)
	}
	return c.JSON(status)
}

func (h *Handler) dismissSyncError(c *fiber.Ctx) error {
	if err := h.Sync.DismissError(); err != nil {
		return fail(err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// runSync starts the sync and returns at once; a Moodle run takes a while.
func (h *Handler) runSync(c *fiber.Ctx) error {
	if err := h.Sync.Start("manual"); err != nil {
		return fail(err)
	}
	return c.Status(fiber.StatusAccepted).JSON(fiber.Map{"started": true})
}

// stats is the bookkeeping: how often each MCP tool was called, and how many
// people looked at this. Only for a caller that holds the token.
func (h *Handler) stats(c *fiber.Ctx) error {
	if full, _ := c.Locals(FullAccess).(bool); !full {
		return fiber.NewError(fiber.StatusForbidden, "needs the token")
	}
	tools, err := store.ToolCalls(h.DB)
	if err != nil {
		return fail(err)
	}
	calls := 0
	for _, t := range tools {
		calls += t.Calls
	}
	visitors, hits, err := store.Visitors(h.DB)
	if err != nil {
		return fail(err)
	}
	return c.JSON(fiber.Map{
		"mcp_calls": calls,
		"tools":     tools,
		"visitors":  visitors,
		"hits":      hits,
	})
}

// mcpTokens lets the settings page show a ready MCP setup. Only a caller that
// already holds the token gets it back; reading alone is not enough.
func (h *Handler) mcpTokens(c *fiber.Ctx) error {
	if full, _ := c.Locals(FullAccess).(bool); !full {
		return fiber.NewError(fiber.StatusForbidden, "needs the token")
	}
	read, write := h.ToolNames()
	until, err := store.MCPOpenUntil(h.DB)
	if err != nil {
		return fail(err)
	}
	open := time.Now().Before(until)
	body := fiber.Map{"token": h.Token, "read_tools": read, "write_tools": write, "open": open}
	if open {
		body["open_until"] = until.UTC().Format(time.DateTime)
	}
	return c.JSON(body)
}

// lockMCP shuts the agents out again at once, without waiting for the unlock to
// run out: the one button for "that was not me".
func (h *Handler) lockMCP(c *fiber.Ctx) error {
	if err := store.SetMCPOpenUntil(h.DB, time.Time{}); err != nil {
		return fail(err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}
