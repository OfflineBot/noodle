package mcp

import (
	"context"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/OfflineBot/noodle/backend/service/content"
	"github.com/OfflineBot/noodle/backend/store"
)

type okOutput struct {
	OK bool `json:"ok"`
}

func addWriteTools(server *sdk.Server, d Deps) {
	sdk.AddTool(server, &sdk.Tool{
		Name:        "update_module_description",
		Description: "Replace the markdown description of a module (exam format, topics, notes).",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		ModuleID int    `json:"module_id"`
		Markdown string `json:"markdown"`
	}) (*sdk.CallToolResult, okOutput, error) {
		err := store.UpdateModuleDescription(d.DB, in.ModuleID, in.Markdown)
		return nil, okOutput{OK: err == nil}, err
	})

	sdk.AddTool(server, &sdk.Tool{
		Name: "write_markdown_file",
		Description: "Write a markdown file into an area: a summary, topic overview, flashcard " +
			"set, exercise, practice exam or learning path. An existing file of the same title " +
			"is overwritten and its version counts up. The original area cannot be written.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		ModuleID      int    `json:"module_id"`
		Area          string `json:"area" jsonschema:"area key from list_areas, for example exercises, exams or ai"`
		Title         string `json:"title" jsonschema:"also becomes the file name"`
		BodyMD        string `json:"body_md" jsonschema:"the file content, as markdown"`
		Kind          string `json:"kind,omitempty" jsonschema:"free text for most areas; the own area takes prof_hints, old_exam, note or email"`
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

	sdk.AddTool(server, &sdk.Tool{
		Name:        "delete_file",
		Description: "Delete a file of a writable area. Originals belong to the sync and stay.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		FileID int `json:"file_id"`
	}) (*sdk.CallToolResult, okOutput, error) {
		err := d.Content.Delete(in.FileID)
		return nil, okOutput{OK: err == nil}, err
	})
}
