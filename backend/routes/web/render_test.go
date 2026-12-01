package web

import (
	"io"
	"testing"

	"github.com/gofiber/template/html/v2"

	"github.com/OfflineBot/noodle/backend/service/moodle"
	syncsvc "github.com/OfflineBot/noodle/backend/service/sync"
	"github.com/OfflineBot/noodle/backend/store"
)

// TestTemplatesRender renders every page with representative data, so a typo in
// a branch that is rarely hit does not reach the browser.
func TestTemplatesRender(t *testing.T) {
	engine := html.New("../../../frontend/views", ".html")
	engine.AddFunc("md", Markdown)
	engine.AddFunc("size", Size)
	engine.AddFunc("when", When)
	engine.AddFunc("mark", Mark)
	if err := engine.Load(); err != nil {
		t.Fatal(err)
	}

	run := store.SyncRun{ID: 1, Trigger: "manual", Status: "ok", StartedAt: "2026-11-30 10:00:00"}
	module := store.Module{ID: 1, CourseID: 42, Source: "moodle", Name: "Datenbanken",
		Shortname: "DB", Semester: "WiSe 2026/2027", Active: true,
		DescriptionMD: "# Exam\n90 min", FileCount: 2, PreparedCount: 1}
	manual := module
	manual.Source = "manual"
	past := module
	past.ID = 2
	past.Name = "Analysis 1"
	past.Active = false
	bigFile := store.File{ID: 8, ModuleID: 1, Area: "original", Filename: "vorlesung.mp4",
		DocType: "other", Size: 900 << 20, Version: 1, Big: true}
	image := store.File{ID: 9, ModuleID: 1, Area: "own", Kind: "old_exam", Filename: "klausur.jpg",
		DocType: "image", Size: 1 << 20, Version: 1}
	logEntries := []store.LogEntry{
		{ID: 2, At: "2026-11-30 10:00:00", Level: "info", Message: "sync finished", Detail: "added=2"},
		{ID: 1, At: "2026-11-30 09:00:00", Level: "error", Message: "sync failed", Detail: "err=timeout"},
	}
	file := store.File{ID: 7, ModuleID: 1, Area: "ai", Kind: "summary", Filename: "overview.md",
		Title: "Overview", DocType: "markdown", Size: 2048, Version: 2, IsAI: true,
		GeneratedBy: "agent", HasText: true}
	tabs := []areaTab{
		{Key: "original", Title: "Original", ReadOnly: true, AllowsFiles: true, Count: 2},
		{Key: "own", Title: "Own content", AllowsFiles: true, Kinds: []string{"note"}, Count: 1},
	}

	shell := func(status syncsvc.Status) map[string]any {
		return map[string]any{
			"Modules": []store.Module{module, past},
			"Sync":    status,
			"Path":    "/modules/1",
		}
	}
	running := syncsvc.Status{Running: true, Step: "course 1/2: Datenbanken", Interval: 30}
	idle := syncsvc.Status{Interval: 30, LastRun: &run}

	pages := []struct {
		name   string
		layout bool
		data   map[string]any
	}{
		{name: "index", layout: true, data: shell(idle)},
		{name: "index", layout: true, data: shell(running)},
		{name: "search", layout: true, data: merge(shell(idle), map[string]any{
			"Query": "dea",
			"Hits": []store.SearchHit{
				{ModuleID: 1, Area: "ai", FileID: 7, Filename: "overview.md", Snippet: "dea in text"},
				{ModuleID: 1, Area: "original", FileID: 8, Filename: "vorlesung.mp4", Snippet: "…", Big: true},
			},
			"Groups": []hitGroup{{Module: module, Hits: []store.SearchHit{
				{ModuleID: 1, Area: "ai", FileID: 7, Filename: "overview.md", Snippet: "dea in <text>"},
			}}},
		})},
		{name: "settings", layout: true, data: merge(shell(idle), map[string]any{
			"Moodle": moodle.Status{Configured: true, BaseURL: "https://moodle.example.de",
				Connected: true, LastError: "", UpdatedAt: "2026-11-30 10:00:00"},
			"MaxFileMB":     50,
			"Logs":          logEntries,
			"Intervals":     intervalOptions(30),
			"MoodleBaseURL": "https://moodle.example.de",
			"Saved":         true,
			"Error":         "",
			"Checks": []moodle.Check{
				{Name: "connection saved", OK: true, Detail: "s12345 at https://moodle.example.de"},
				{Name: "login", Detail: "Moodle rejected the username or password"},
			},
		})},
		{name: "settings", layout: true, data: merge(shell(idle), map[string]any{
			"Moodle":        moodle.Status{},
			"MaxFileMB":     0,
			"Logs":          []store.LogEntry{},
			"Intervals":     intervalOptions(45),
			"MoodleBaseURL": "",
			"Saved":         false,
			"Error":         "Moodle is not reachable",
		})},
		{name: "module", layout: true, data: merge(shell(idle), map[string]any{
			"Module": module, "Description": Markdown(module.DescriptionMD),
			"Tabs": tabs, "Area": tabs[0], "Files": []store.File{file, image},
			"Big": []store.File{bigFile}, "Edit": false,
		})},
		{name: "module", layout: true, data: merge(shell(idle), map[string]any{
			"Module": past, "Description": Markdown(""),
			"Tabs": tabs, "Area": tabs[0], "Files": []store.File{}, "Big": []store.File{},
			"Edit": false,
		})},
		{name: "module", layout: true, data: merge(shell(idle), map[string]any{
			"Module": manual, "Description": Markdown(module.DescriptionMD),
			"Tabs": tabs, "Area": tabs[1], "Files": []store.File{file},
			"Big": []store.File{}, "Edit": true,
		})},
		{name: "filetext", layout: true, data: merge(shell(idle), map[string]any{
			"File": file, "Text": "## Topics", "Rendered": Markdown("## Topics"), "IsMarkdown": true,
		})},
		{name: "filetext", layout: true, data: merge(shell(idle), map[string]any{
			"File": image, "Text": "", "IsImage": true,
		})},
		{name: "filetext", layout: true, data: merge(shell(idle), map[string]any{
			"File": bigFile, "Text": "", "IsMarkdown": false,
		})},
		{name: "overview", layout: true, data: merge(shell(idle), map[string]any{
			"Body": "# Plan", "Rendered": Markdown("# Plan"), "Edit": false,
		})},
		{name: "overview", layout: true, data: merge(shell(idle), map[string]any{
			"Body": "", "Rendered": Markdown(""), "Edit": true,
		})},
		{name: "fileedit", layout: true, data: merge(shell(idle), map[string]any{
			"File": file, "Body": "## Topics", "Rendered": Markdown("## Topics"),
		})},
		{name: "fragments/sync", data: map[string]any{"Sync": running}},
		{name: "fragments/sync", data: map[string]any{"Sync": idle}},
		{name: "login", data: map[string]any{"Error": "wrong password"}},
		{name: "error", data: map[string]any{"Code": 404, "Message": "not found"}},
	}

	for _, page := range pages {
		layouts := []string{}
		if page.layout {
			layouts = append(layouts, "layouts/main")
		}
		if err := engine.Render(io.Discard, page.name, page.data, layouts...); err != nil {
			t.Errorf("render %s: %v", page.name, err)
		}
	}
}

func merge(base, extra map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range base {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}
