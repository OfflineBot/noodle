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
		Name: "list_modules",
		Description: "List all modules with their file and content counts. Modules of a " +
			"course Moodle has ended come with active=false and are listed last.",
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
			"archived=true for the archived ones, which are downloaded and readable but " +
			"marked as not worth the context.",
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
		Description: "Read the sync interval and the size from which new originals arrive " +
			"archived.",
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
			"extracted from an original. The file itself is never changed. An archived file " +
			"is refused unless include_archived is set, because its text is long and was " +
			"marked as not worth reading.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		FileID          int  `json:"file_id"`
		IncludeArchived bool `json:"include_archived,omitempty" jsonschema:"read an archived file anyway"`
	}) (*sdk.CallToolResult, struct {
		FileID   int    `json:"file_id"`
		Filename string `json:"filename"`
		Text     string `json:"text"`
		Archived bool   `json:"archived,omitempty"`
	}, error) {
		type out = struct {
			FileID   int    `json:"file_id"`
			Filename string `json:"filename"`
			Text     string `json:"text"`
			Archived bool   `json:"archived,omitempty"`
		}
		file, err := store.GetFile(d.DB, in.FileID)
		if err != nil {
			return nil, out{}, err
		}
		if file.Archived && !in.IncludeArchived {
			return nil, out{}, fmt.Errorf("%q is archived (%s, %s) and reading it would cost "+
				"a lot of context; pass include_archived=true to read it anyway",
				file.Filename, file.ArchivedReason, humanSize(file.Size))
		}
		text, err := store.GetExtraction(d.DB, in.FileID)
		if err != nil {
			return nil, out{}, fmt.Errorf("no extracted text for %q: %w", file.Filename, err)
		}
		return nil, out{FileID: file.ID, Filename: file.Filename, Text: text, Archived: file.Archived}, nil
	})

	sdk.AddTool(server, &sdk.Tool{
		Name: "search",
		Description: "Full text search over the text of all active files. Archived files are " +
			"left out unless include_archived is set.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		Query           string `json:"query"`
		ModuleID        int    `json:"module_id,omitempty" jsonschema:"limit the search to one module"`
		Limit           int    `json:"limit,omitempty"`
		IncludeArchived bool   `json:"include_archived,omitempty" jsonschema:"also search the archive"`
	}) (*sdk.CallToolResult, struct {
		Hits []store.SearchHit `json:"hits"`
	}, error) {
		hits, err := store.Search(d.DB, in.Query, in.ModuleID, in.Limit, in.IncludeArchived)
		return nil, struct {
			Hits []store.SearchHit `json:"hits"`
		}{Hits: hits}, err
	})
}

// humanSize keeps the refusal of an archived file short and readable.
func humanSize(bytes int64) string {
	switch {
	case bytes >= 1024*1024:
		return fmt.Sprintf("%d MB", bytes/(1024*1024))
	case bytes >= 1024:
		return fmt.Sprintf("%d KB", bytes/1024)
	default:
		return fmt.Sprintf("%d B", bytes)
	}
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
