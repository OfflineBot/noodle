package mcp

import (
	"context"
	"fmt"
	"net/url"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/OfflineBot/noodle/backend/service/areas"
	"github.com/OfflineBot/noodle/backend/service/moodle"
	syncsvc "github.com/OfflineBot/noodle/backend/service/sync"
	"github.com/OfflineBot/noodle/backend/store"
)

type emptyInput struct{}

type moduleInput struct {
	ModuleID int `json:"module_id"`
}

type areaInput struct {
	ModuleID int    `json:"module_id"`
	Area     string `json:"area,omitempty" jsonschema:"one of the area keys from list_areas; empty returns every area"`
}

type filesInput struct {
	ModuleID int    `json:"module_id,omitempty" jsonschema:"the module to list; 0 or left out lists every module"`
	Area     string `json:"area,omitempty" jsonschema:"one of the area keys from list_areas; empty returns every area"`
	Kind     string `json:"kind,omitempty" jsonschema:"one of the kinds the area allows, for example prof_hints or old_exam; empty returns every kind"`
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
	readTool(server, &sdk.Tool{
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

	readTool(server, &sdk.Tool{
		Name: "get_general_info",
		Description: "Read the general information: one markdown document that counts for " +
			"every module - exam phase, dates, priorities, how the user wants to work. Read " +
			"this first.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, _ emptyInput) (*sdk.CallToolResult, struct {
		Markdown string `json:"markdown"`
	}, error) {
		body, err := store.GeneralInfo(d.DB)
		return nil, struct {
			Markdown string `json:"markdown"`
		}{Markdown: body}, err
	})

	readTool(server, &sdk.Tool{
		Name: "list_users",
		Description: "The people who share this instance, with the size of each one's " +
			"document. Names are matched without case.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, _ emptyInput) (*sdk.CallToolResult, struct {
		Users []store.User `json:"users"`
	}, error) {
		users, err := store.ListUsers(d.DB)
		return nil, struct {
			Users []store.User `json:"users"`
		}{Users: users}, err
	})

	readTool(server, &sdk.Tool{
		Name: "get_user_info",
		Description: "One person's markdown document: what holds for them and not for " +
			"everyone - their semester, their weak spots, how they want to be helped. The " +
			"general information holds for all of them.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		Username string `json:"username"`
	}) (*sdk.CallToolResult, store.User, error) {
		user, err := store.GetUser(d.DB, in.Username)
		return nil, user, err
	})

	readTool(server, &sdk.Tool{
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

	readTool(server, &sdk.Tool{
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

	readTool(server, &sdk.Tool{
		Name: "list_files",
		Description: "List files, filtered by module, area and kind, each of them optional. " +
			"Without a module it lists across all of them, which is how one reads the same " +
			"file of every course: area=own with kind=prof_hints gives every " +
			"exam_information.md, kind=old_exam every old exam. Every area holds files: the " +
			"originals from Moodle, and the markdown files and uploads of the other areas. " +
			"Each file carries its module_id, and list_modules says which course that is. A " +
			"file with big=true is above the size limit, so check its size before reading it.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in filesInput) (*sdk.CallToolResult, struct {
		Files []store.File `json:"files"`
	}, error) {
		files, err := store.FindFiles(d.DB, store.FileFilter{
			ModuleID: in.ModuleID, Area: in.Area, Kind: in.Kind,
		})
		return nil, struct {
			Files []store.File `json:"files"`
		}{Files: files}, err
	})

	readTool(server, &sdk.Tool{
		Name: "get_sync_status",
		Description: "Is a sync running, what is it doing right now, when does the next one " +
			"start, and how did the last one go. A Moodle run takes minutes, so check this " +
			"instead of waiting.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, _ emptyInput) (*sdk.CallToolResult, syncsvc.Status, error) {
		status, err := d.Sync.Status(d.DefaultInterval)
		return nil, status, err
	})

	readTool(server, &sdk.Tool{
		Name: "get_moodle_status",
		Description: "Whether a Moodle connection is set up and where it points, plus the " +
			"last error it ran into. Never the username or the password: those are entered " +
			"by the user, not here.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, _ emptyInput) (*sdk.CallToolResult, moodle.Status, error) {
		status, err := d.Account.Status()
		return nil, status, err
	})

	readTool(server, &sdk.Tool{
		Name: "get_logs",
		Description: "The application log, newest first: what the syncs did and what went " +
			"wrong. Use it when something is missing and the reason is not obvious.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		Limit int `json:"limit,omitempty" jsonschema:"how many entries, 200 by default"`
	}) (*sdk.CallToolResult, struct {
		Logs []store.LogEntry `json:"logs"`
	}, error) {
		entries, err := store.ListLogs(d.DB, in.Limit)
		return nil, struct {
			Logs []store.LogEntry `json:"logs"`
		}{Logs: entries}, err
	})

	readTool(server, &sdk.Tool{
		Name:        "get_settings",
		Description: "Read the sync interval and the size from which a file is marked as big.",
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

	readTool(server, &sdk.Tool{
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

	readTool(server, &sdk.Tool{
		Name: "get_file_text",
		Description: "Read the text of a prepared file: markdown, an uploaded text, or the " +
			"text of an original that was extracted earlier. Originals themselves carry no " +
			"text - use extract_text for those, or get_file_image for a picture. A long " +
			"document comes back in pieces: next_offset says where the next one starts, and " +
			"get_file_pages reads a single page or slide of the original instead.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		FileID int `json:"file_id"`
		Offset int `json:"offset,omitempty" jsonschema:"start at this character instead of the beginning: the next_offset of the piece before"`
		Limit  int `json:"limit,omitempty" jsonschema:"how many characters at most; 30000 by default"`
	}) (*sdk.CallToolResult, textOutput, error) {
		file, err := store.GetFile(d.DB, in.FileID)
		if err != nil {
			return nil, textOutput{}, err
		}
		text, err := store.GetExtraction(d.DB, in.FileID)
		if err != nil {
			if file.DocType == "image" {
				return nil, textOutput{}, fmt.Errorf("%q is an image; look at it with get_file_image, "+
					"or run extract_text to read it with OCR", file.Filename)
			}
			return nil, textOutput{}, fmt.Errorf("%q has no text yet; run extract_text on it first",
				file.Filename)
		}
		piece, offset, next := slice(text, in.Offset, in.Limit)
		return nil, textOutput{FileID: file.ID, Filename: file.Filename, Size: file.Size,
			Big: file.Big, Chars: len([]rune(text)), Offset: offset, NextOffset: next,
			Text: piece}, nil
	})

	readTool(server, &sdk.Tool{
		Name: "get_file_pages",
		Description: "Read single pages of a pdf or single slides of a deck, by number: " +
			`"7", a span like "12-18", or a list like "3,7,12-14". Nothing is written and ` +
			"nothing is extracted first, so this reads an original straight away, a file " +
			"over the size limit as well, and it is the way through a document that is too " +
			"long to take in at once: get_module and the ai summaries say which chapter sits " +
			"where, then read those pages. Every page comes back under its own number, so a " +
			"summary can say where it got something. A span that runs past the end stops at " +
			"the last page.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		FileID   int    `json:"file_id"`
		Pages    string `json:"pages" jsonschema:"the pages or slides to read, counted from 1"`
		Password string `json:"password,omitempty" jsonschema:"the password of an encrypted pdf; a course often notes it on its Moodle page"`
	}) (*sdk.CallToolResult, struct {
		FileID   int    `json:"file_id"`
		Filename string `json:"filename"`
		Unit     string `json:"unit" jsonschema:"page for a pdf, slide for a deck"`
		Total    int    `json:"total" jsonschema:"how many the document has in all"`
		Pages    string `json:"pages" jsonschema:"what was asked for"`
		Text     string `json:"text"`
	}, error) {
		type out = struct {
			FileID   int    `json:"file_id"`
			Filename string `json:"filename"`
			Unit     string `json:"unit" jsonschema:"page for a pdf, slide for a deck"`
			Total    int    `json:"total" jsonschema:"how many the document has in all"`
			Pages    string `json:"pages" jsonschema:"what was asked for"`
			Text     string `json:"text"`
		}
		pages, err := d.Content.Pages(in.FileID, in.Pages, in.Password)
		if err != nil {
			return nil, out{}, err
		}
		return nil, out{FileID: pages.FileID, Filename: pages.Filename, Unit: pages.Unit,
			Total: pages.Total, Pages: in.Pages, Text: pages.Text}, nil
	})

	readTool(server, &sdk.Tool{
		Name: "get_file_image",
		Description: "Read a picture: a photographed old exam, a scan, a diagram. The image " +
			"comes back as image content to look at, which beats any text extraction. Up to " +
			"8 MB.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		FileID int `json:"file_id"`
	}) (*sdk.CallToolResult, any, error) {
		file, err := store.GetFile(d.DB, in.FileID)
		if err != nil {
			return nil, nil, err
		}
		if file.DocType != "image" {
			return nil, nil, fmt.Errorf("%q is not an image; use get_file_text", file.Filename)
		}
		if file.Size > maxImageBytes {
			return nil, nil, fmt.Errorf("%q is %s, larger than the %d MB an image may have here",
				file.Filename, humanSize(file.Size), maxImageBytes/(1024*1024))
		}
		raw, err := d.Files.Read(file.RelPath)
		if err != nil {
			return nil, nil, err
		}
		mime := file.Mime
		if mime == "" {
			mime = "image/png"
		}
		return &sdk.CallToolResult{Content: []sdk.Content{
			&sdk.TextContent{Text: file.Filename},
			&sdk.ImageContent{Data: raw, MIMEType: mime},
		}}, nil, nil
	})

	readTool(server, &sdk.Tool{
		Name: "download_file",
		Description: "Download a file exactly as it is stored - a pdf, a slide deck, a " +
			"spreadsheet, a recording - to save it or hand it on. It comes back as an embedded " +
			"resource with the original bytes, up to 10 MB. A larger file is fetched over HTTP " +
			"from the path the error names.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		FileID int `json:"file_id"`
	}) (*sdk.CallToolResult, any, error) {
		file, err := store.GetFile(d.DB, in.FileID)
		if err != nil {
			return nil, nil, err
		}
		raw := fmt.Sprintf("/api/files/%d/raw", file.ID)
		if file.Size > maxUploadBytes {
			return nil, nil, fmt.Errorf("%q is %s, larger than the %d MB a download may have here; "+
				"fetch it from %s on this server instead",
				file.Filename, humanSize(file.Size), maxUploadBytes/(1024*1024), raw)
		}
		body, err := d.Files.Read(file.RelPath)
		if err != nil {
			return nil, nil, err
		}
		mime := file.Mime
		if mime == "" {
			mime = "application/octet-stream"
		}
		return &sdk.CallToolResult{Content: []sdk.Content{
			&sdk.TextContent{Text: fmt.Sprintf("%s (%s), also at %s", file.Filename, humanSize(file.Size), raw)},
			&sdk.EmbeddedResource{Resource: &sdk.ResourceContents{
				URI:      fmt.Sprintf("noodle://files/%d/%s", file.ID, url.PathEscape(file.Filename)),
				MIMEType: mime,
				Blob:     body,
			}},
		}}, nil, nil
	})

	readTool(server, &sdk.Tool{
		Name: "search",
		Description: "Searches the names of the files, their titles and the name of their " +
			"course, and the text of everything that has text: prepared files, uploads and " +
			"the originals that were run through extract_text. Every hit says which of the " +
			"two it was, match=name or match=text, and a text hit carries a snippet. An " +
			"original nobody has extracted yet is found by its name only.",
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

// maxImageBytes keeps a base64 image inside a reasonable JSON-RPC message.
const maxImageBytes = 8 * 1024 * 1024

// humanSize keeps a message about a file size short and readable.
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

type textOutput struct {
	FileID   int    `json:"file_id"`
	Filename string `json:"filename"`
	Size     int64  `json:"size"`
	Big      bool   `json:"big,omitempty"`
	Chars    int    `json:"chars" jsonschema:"how long the whole text is"`
	Offset   int    `json:"offset"`
	// NextOffset is left out once the end is reached, which is how a client
	// knows it has the whole text.
	NextOffset int    `json:"next_offset,omitempty"`
	Text       string `json:"text"`
}

// defaultTextChars is one comfortable piece of a long document: enough to work
// with, short enough that no client refuses the answer.
const defaultTextChars = 30000

// slice cuts one piece out of a text, counting in characters and not in bytes
// so no word is broken in half. It stops on a line end when there is one in the
// lower half of the piece, so a piece does not break mid-sentence.
func slice(text string, offset, limit int) (string, int, int) {
	runes := []rune(text)
	if offset < 0 {
		offset = 0
	}
	if offset > len(runes) {
		offset = len(runes)
	}
	if limit <= 0 {
		limit = defaultTextChars
	}
	end := offset + limit
	if end >= len(runes) {
		return string(runes[offset:]), offset, 0
	}
	for i := end - 1; i > offset+limit/2; i-- {
		if runes[i] == '\n' {
			end = i + 1
			break
		}
	}
	return string(runes[offset:end]), offset, end
}
