package mcp

import (
	"context"
	"fmt"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/OfflineBot/noodle/backend/service/areas"
	"github.com/OfflineBot/noodle/backend/store"
)

type emptyInput struct{}

type moduleInput struct {
	ModuleID int `json:"module_id"`
}

type areaInput struct {
	ModuleID int    `json:"module_id"`
	Area     string `json:"area,omitempty" jsonschema:"one of the area keys from list_areas; empty returns every area"`
	Archived bool   `json:"archived,omitempty" jsonschema:"true lists the archived files instead of the active ones"`
}

type areaInfo struct {
	Key         string   `json:"key"`
	Title       string   `json:"title"`
	ReadOnly    bool     `json:"read_only"`
	AllowsFiles bool     `json:"allows_files"`
	Kinds       []string `json:"kinds,omitempty"`
	Count       int      `json:"count"`
}

func addReadTools(server *sdk.Server, d Deps) {
	sdk.AddTool(server, &sdk.Tool{
		Name:        "list_areas",
		Description: "List the content areas every module is split into.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, _ emptyInput) (*sdk.CallToolResult, struct {
		Areas []areaInfo `json:"areas"`
	}, error) {
		out := struct {
			Areas []areaInfo `json:"areas"`
		}{Areas: areaInfos(nil)}
		return nil, out, nil
	})

	sdk.AddTool(server, &sdk.Tool{
		Name:        "list_modules",
		Description: "List all modules with their file and content counts.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, _ emptyInput) (*sdk.CallToolResult, struct {
		Modules []store.Module `json:"modules"`
	}, error) {
		modules, err := store.ListModules(d.DB)
		return nil, struct {
			Modules []store.Module `json:"modules"`
		}{Modules: modules}, err
	})

	sdk.AddTool(server, &sdk.Tool{
		Name:        "get_module",
		Description: "Read one module: its markdown description and the item count per area.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in moduleInput) (*sdk.CallToolResult, struct {
		Module store.Module `json:"module"`
		Areas  []areaInfo   `json:"areas"`
	}, error) {
		type out = struct {
			Module store.Module `json:"module"`
			Areas  []areaInfo   `json:"areas"`
		}
		module, err := store.GetModule(d.DB, in.ModuleID)
		if err != nil {
			return nil, out{}, err
		}
		counts, err := store.AreaCounts(d.DB, in.ModuleID)
		if err != nil {
			return nil, out{}, err
		}
		return nil, out{Module: module, Areas: areaInfos(counts)}, nil
	})

	sdk.AddTool(server, &sdk.Tool{
		Name: "list_files",
		Description: "List the active files of a module. Every area holds files: the originals " +
			"from Moodle, and the markdown files and uploads of the other areas. Pass " +
			"archived=true to see the files that are kept but not used.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in areaInput) (*sdk.CallToolResult, struct {
		Files []store.File `json:"files"`
	}, error) {
		list := store.ListFiles
		if in.Archived {
			list = store.ListArchivedFiles
		}
		files, err := list(d.DB, in.ModuleID, in.Area)
		return nil, struct {
			Files []store.File `json:"files"`
		}{Files: files}, err
	})

	sdk.AddTool(server, &sdk.Tool{
		Name: "get_settings",
		Description: "Read the sync interval and the size from which new originals are " +
			"archived instead of downloaded.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, _ emptyInput) (*sdk.CallToolResult, struct {
		SyncIntervalMinutes int `json:"sync_interval_minutes"`
		MaxFileMB           int `json:"max_file_mb"`
	}, error) {
		return nil, struct {
			SyncIntervalMinutes int `json:"sync_interval_minutes"`
			MaxFileMB           int `json:"max_file_mb"`
		}{
			SyncIntervalMinutes: int(d.Sync.Interval(d.DefaultInterval).Minutes()),
			MaxFileMB:           d.Sync.MaxFileMB(),
		}, nil
	})

	sdk.AddTool(server, &sdk.Tool{
		Name:        "get_file",
		Description: "Read one file's metadata, including the originals it was derived from.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		FileID int `json:"file_id"`
	}) (*sdk.CallToolResult, struct {
		File store.File `json:"file"`
	}, error) {
		file, err := store.GetFile(d.DB, in.FileID)
		return nil, struct {
			File store.File `json:"file"`
		}{File: file}, err
	})

	sdk.AddTool(server, &sdk.Tool{
		Name: "get_file_text",
		Description: "Read the text of a file: the markdown of a prepared file, or the text " +
			"extracted from an original. The file itself is never changed.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		FileID int `json:"file_id"`
	}) (*sdk.CallToolResult, struct {
		FileID   int    `json:"file_id"`
		Filename string `json:"filename"`
		Text     string `json:"text"`
	}, error) {
		type out = struct {
			FileID   int    `json:"file_id"`
			Filename string `json:"filename"`
			Text     string `json:"text"`
		}
		file, err := store.GetFile(d.DB, in.FileID)
		if err != nil {
			return nil, out{}, err
		}
		text, err := store.GetExtraction(d.DB, in.FileID)
		if err != nil {
			return nil, out{}, fmt.Errorf("no extracted text for %q: %w", file.Filename, err)
		}
		return nil, out{FileID: file.ID, Filename: file.Filename, Text: text}, nil
	})

	sdk.AddTool(server, &sdk.Tool{
		Name:        "search",
		Description: "Full text search over extracted file text and prepared contents.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		Query    string `json:"query"`
		ModuleID int    `json:"module_id,omitempty" jsonschema:"limit the search to one module"`
		Limit    int    `json:"limit,omitempty"`
	}) (*sdk.CallToolResult, struct {
		Hits []store.SearchHit `json:"hits"`
	}, error) {
		hits, err := store.Search(d.DB, in.Query, in.ModuleID, in.Limit)
		return nil, struct {
			Hits []store.SearchHit `json:"hits"`
		}{Hits: hits}, err
	})
}

func areaInfos(counts map[string]int) []areaInfo {
	out := make([]areaInfo, 0, len(areas.All()))
	for _, a := range areas.All() {
		out = append(out, areaInfo{
			Key:         a.Key(),
			Title:       a.Title(),
			ReadOnly:    a.ReadOnly(),
			AllowsFiles: a.AllowsFiles(),
			Kinds:       a.Kinds(),
			Count:       counts[a.Key()],
		})
	}
	return out
}
