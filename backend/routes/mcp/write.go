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
		Name: "create_content",
		Description: "Add a prepared content such as a summary, flashcard set, exercise or " +
			"learning path. The original area cannot be written.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		ModuleID      int    `json:"module_id"`
		Area          string `json:"area" jsonschema:"area key from list_areas, for example exercises, exams or ai"`
		Kind          string `json:"kind,omitempty" jsonschema:"free text for most areas; the own area takes prof_hints, old_exam, note or email"`
		Title         string `json:"title"`
		BodyMD        string `json:"body_md" jsonschema:"the content itself, as markdown"`
		SourceFileIDs []int  `json:"source_file_ids,omitempty" jsonschema:"ids of the originals this was derived from"`
		GeneratedBy   string `json:"generated_by,omitempty" jsonschema:"name of the agent, stored as provenance"`
		IsAI          *bool  `json:"is_ai,omitempty" jsonschema:"marks the content as AI generated; defaults to true"`
	}) (*sdk.CallToolResult, struct {
		ContentID int `json:"content_id"`
	}, error) {
		isAI := true
		if in.IsAI != nil {
			isAI = *in.IsAI
		}
		generatedBy := in.GeneratedBy
		if generatedBy == "" {
			generatedBy = "agent"
		}
		contentID, err := d.Content.Create(content.Input{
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
			ContentID int `json:"content_id"`
		}{ContentID: contentID}, err
	})

	sdk.AddTool(server, &sdk.Tool{
		Name:        "update_content",
		Description: "Overwrite a prepared content; its version counts up.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		ContentID     int    `json:"content_id"`
		Title         string `json:"title,omitempty" jsonschema:"empty keeps the current title"`
		BodyMD        string `json:"body_md"`
		SourceFileIDs []int  `json:"source_file_ids,omitempty"`
		GeneratedBy   string `json:"generated_by,omitempty"`
	}) (*sdk.CallToolResult, okOutput, error) {
		generatedBy := in.GeneratedBy
		if generatedBy == "" {
			generatedBy = "agent"
		}
		err := d.Content.Update(in.ContentID, in.Title, in.BodyMD, generatedBy, in.SourceFileIDs)
		return nil, okOutput{OK: err == nil}, err
	})

	sdk.AddTool(server, &sdk.Tool{
		Name:        "delete_content",
		Description: "Delete a prepared or own content. Originals are not touched.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		ContentID int `json:"content_id"`
	}) (*sdk.CallToolResult, okOutput, error) {
		err := d.Content.Delete(in.ContentID)
		return nil, okOutput{OK: err == nil}, err
	})
}
