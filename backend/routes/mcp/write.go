package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/OfflineBot/noodle/backend/service/content"
	"github.com/OfflineBot/noodle/backend/service/moodle"
	"github.com/OfflineBot/noodle/backend/store"
)

// maxUploadBytes keeps a base64 payload in a JSON-RPC message reasonable.
const maxUploadBytes = 10 * 1024 * 1024

type okOutput struct {
	OK bool `json:"ok"`
}

func addWriteTools(server *sdk.Server, d Deps) {
	writeTool(server, &sdk.Tool{
		Name: "set_general_info",
		Description: "Replace the general information that counts for every module. Read it " +
			"first and keep what the user wrote there.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		Markdown string `json:"markdown"`
	}) (*sdk.CallToolResult, okOutput, error) {
		err := store.SetGeneralInfo(d.DB, in.Markdown)
		return nil, okOutput{OK: err == nil}, err
	})

	writeTool(server, &sdk.Tool{
		Name: "set_user_info",
		Description: "Write one person's markdown document, which replaces it and creates " +
			"that user if the name is new. Read it first and send it back whole. Any name is " +
			"allowed, matched without case; it belongs to the person, so keep what they wrote.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		Username string `json:"username"`
		Markdown string `json:"markdown"`
	}) (*sdk.CallToolResult, store.User, error) {
		user, err := store.SetUser(d.DB, in.Username, in.Markdown)
		return nil, user, err
	})

	writeTool(server, &sdk.Tool{
		Name:        "delete_user",
		Description: "Remove a person with their document.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		Username string `json:"username"`
	}) (*sdk.CallToolResult, okOutput, error) {
		err := store.DeleteUser(d.DB, in.Username)
		return nil, okOutput{OK: err == nil}, err
	})

	writeTool(server, &sdk.Tool{
		Name:        "update_module_description",
		Description: "Replace the markdown description of a module (exam format, topics, notes).",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		ModuleID int    `json:"module_id"`
		Markdown string `json:"markdown"`
	}) (*sdk.CallToolResult, okOutput, error) {
		err := store.UpdateModuleDescription(d.DB, in.ModuleID, in.Markdown)
		return nil, okOutput{OK: err == nil}, err
	})

	writeTool(server, &sdk.Tool{
		Name: "write_markdown_file",
		Description: "Write a markdown file into an area: a summary, topic overview, flashcard " +
			"set, exercise, practice exam or learning path. An existing file of the same title " +
			"is overwritten and its version counts up. The original area cannot be written.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		ModuleID      int    `json:"module_id"`
		Area          string `json:"area" jsonschema:"area key from list_areas, for example exercises, exams or ai"`
		Title         string `json:"title" jsonschema:"also becomes the file name"`
		BodyMD        string `json:"body_md" jsonschema:"the file content, as markdown"`
		Kind          string `json:"kind,omitempty" jsonschema:"free text for most areas. The own area takes four: note for what the user wrote down themselves, email for a mail from the course, prof_hints for the exam_information.md every module has, old_exam for an exam of an earlier year. Writing note or email is what an agent does here; the exam information is updated by writing prof_hints over exam_information.md"`
		SourceFileIDs []int  `json:"source_file_ids,omitempty" jsonschema:"ids of the originals this was derived from"`
		GeneratedBy   string `json:"generated_by,omitempty" jsonschema:"name of the agent, stored as provenance"`
		IsAI          *bool  `json:"is_ai,omitempty" jsonschema:"marks the file as AI generated; defaults to true"`
	}) (*sdk.CallToolResult, struct {
		FileID int `json:"file_id"`
	}, error) {
		isAI := true
		if in.IsAI != nil {
			isAI = *in.IsAI
		}
		generatedBy := in.GeneratedBy
		if generatedBy == "" {
			generatedBy = "agent"
		}
		fileID, err := d.Content.WriteMarkdown(content.Markdown{
			ModuleID:    in.ModuleID,
			Area:        in.Area,
			Kind:        in.Kind,
			Title:       in.Title,
			BodyMD:      in.BodyMD,
			GeneratedBy: generatedBy,
			IsAI:        isAI,
			SourceFiles: in.SourceFileIDs,
		})
		return nil, struct {
			FileID int `json:"file_id"`
		}{FileID: fileID}, err
	})

	writeTool(server, &sdk.Tool{
		Name: "upload_file",
		Description: "Upload a file into an area, content base64 encoded. For text use " +
			"write_markdown_file; this is for anything else, up to 10 MB.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		ModuleID      int    `json:"module_id"`
		Area          string `json:"area"`
		Filename      string `json:"filename"`
		ContentBase64 string `json:"content_base64"`
		Mime          string `json:"mime,omitempty"`
		Kind          string `json:"kind,omitempty"`
	}) (*sdk.CallToolResult, struct {
		FileID int `json:"file_id"`
	}, error) {
		type out = struct {
			FileID int `json:"file_id"`
		}
		raw, err := base64.StdEncoding.DecodeString(in.ContentBase64)
		if err != nil {
			return nil, out{}, fmt.Errorf("content_base64 is not valid base64: %w", err)
		}
		if len(raw) > maxUploadBytes {
			return nil, out{}, fmt.Errorf("upload is larger than %d MB; use the frontend for that",
				maxUploadBytes/(1024*1024))
		}
		fileID, err := d.Content.Upload(in.ModuleID, in.Area, in.Kind, in.Filename, in.Mime,
			bytes.NewReader(raw))
		return nil, out{FileID: fileID}, err
	})

	writeTool(server, &sdk.Tool{
		Name:        "update_file",
		Description: "Change a file: its title, its kind, and the originals it came from.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		FileID        int    `json:"file_id"`
		Title         string `json:"title,omitempty" jsonschema:"empty keeps the current title"`
		Kind          string `json:"kind,omitempty" jsonschema:"empty keeps the current kind"`
		SourceFileIDs []int  `json:"source_file_ids,omitempty"`
	}) (*sdk.CallToolResult, okOutput, error) {
		if in.Title != "" || in.Kind != "" {
			if err := d.Content.UpdateMeta(in.FileID, in.Title, in.Kind); err != nil {
				return nil, okOutput{}, err
			}
		}
		if in.SourceFileIDs != nil {
			if err := store.SetFileSources(d.DB, in.FileID, in.SourceFileIDs); err != nil {
				return nil, okOutput{}, err
			}
		}
		return nil, okOutput{OK: true}, nil
	})

	writeTool(server, &sdk.Tool{
		Name: "extract_text",
		Description: "Pull the text out of an original - pdf, docx, pptx, a text file, or a " +
			"picture through OCR - and keep it as a markdown file in the ai area, derived " +
			"from that original. Originals are stored as they came from Moodle and carry no " +
			"text until this is called, so this is the way to read one. Writing it again " +
			"refreshes that file. A recording or an archive has no text to pull. A pdf that " +
			"asks for a password says so, and is read by calling this again with it.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		FileID      int    `json:"file_id"`
		GeneratedBy string `json:"generated_by,omitempty" jsonschema:"name of the agent, stored as provenance"`
		Password    string `json:"password,omitempty" jsonschema:"the password of an encrypted pdf; a course often notes it on its Moodle page"`
	}) (*sdk.CallToolResult, struct {
		FileID       int    `json:"file_id" jsonschema:"the markdown file that now holds the text"`
		SourceFileID int    `json:"source_file_id"`
		Text         string `json:"text"`
	}, error) {
		type out = struct {
			FileID       int    `json:"file_id" jsonschema:"the markdown file that now holds the text"`
			SourceFileID int    `json:"source_file_id"`
			Text         string `json:"text"`
		}
		generatedBy := in.GeneratedBy
		if generatedBy == "" {
			generatedBy = "agent"
		}
		newID, text, err := d.Content.ExtractText(in.FileID, generatedBy, in.Password)
		if err != nil {
			return nil, out{}, err
		}
		return nil, out{FileID: newID, SourceFileID: in.FileID, Text: text}, nil
	})

	writeTool(server, &sdk.Tool{
		Name:        "create_module",
		Description: "Add a module by hand, for a subject that has no Moodle course.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		Name      string `json:"name"`
		Shortname string `json:"shortname,omitempty"`
		Semester  string `json:"semester,omitempty"`
	}) (*sdk.CallToolResult, struct {
		ModuleID int `json:"module_id"`
	}, error) {
		moduleID, err := d.Content.CreateModule(in.Name, in.Shortname, in.Semester)
		return nil, struct {
			ModuleID int `json:"module_id"`
		}{ModuleID: moduleID}, err
	})

	writeTool(server, &sdk.Tool{
		Name: "delete_module",
		Description: "Delete a module with all its files. A Moodle course that still exists " +
			"comes back with the next sync, so this clears out modules of courses that are " +
			"gone.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		ModuleID int `json:"module_id"`
	}) (*sdk.CallToolResult, okOutput, error) {
		err := d.Content.DeleteModule(in.ModuleID)
		return nil, okOutput{OK: err == nil}, err
	})

	writeTool(server, &sdk.Tool{
		Name: "set_settings",
		Description: "Change the sync interval, and the size from which a file is marked as " +
			"big (0 turns the mark off).",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		SyncIntervalMinutes *int `json:"sync_interval_minutes,omitempty"`
		MaxFileMB           *int `json:"max_file_mb,omitempty"`
	}) (*sdk.CallToolResult, okOutput, error) {
		if in.SyncIntervalMinutes != nil {
			if err := d.Sync.SetInterval(*in.SyncIntervalMinutes); err != nil {
				return nil, okOutput{}, err
			}
		}
		if in.MaxFileMB != nil {
			if err := d.Sync.SetMaxFileMB(*in.MaxFileMB); err != nil {
				return nil, okOutput{}, err
			}
		}
		return nil, okOutput{OK: true}, nil
	})

	writeTool(server, &sdk.Tool{
		Name: "start_sync",
		Description: "Pull the newest material from Moodle. Returns at once, the run takes " +
			"minutes; follow it with get_sync_status. Refused while one is already running, " +
			"and refused for five minutes after the last run - the schedule keeps the " +
			"material current anyway, so read get_sync_status instead of pulling again.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, _ emptyInput) (*sdk.CallToolResult, okOutput, error) {
		err := d.Sync.Start("manual")
		return nil, okOutput{OK: err == nil}, err
	})

	writeTool(server, &sdk.Tool{
		Name: "check_moodle_connection",
		Description: "Test the stored Moodle connection step by step - saved, site reachable, " +
			"login, courses - and report the step that fails. Uses the stored password, which " +
			"stays where it is.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, _ emptyInput) (*sdk.CallToolResult, struct {
		Checks []moodle.Check `json:"checks"`
	}, error) {
		return nil, struct {
			Checks []moodle.Check `json:"checks"`
		}{Checks: d.Moodle.Diagnose()}, nil
	})

	writeTool(server, &sdk.Tool{
		Name:        "delete_file",
		Description: "Delete a file of a writable area. Originals belong to the sync and stay.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		FileID int `json:"file_id"`
	}) (*sdk.CallToolResult, okOutput, error) {
		err := d.Content.Delete(in.FileID)
		return nil, okOutput{OK: err == nil}, err
	})
}
