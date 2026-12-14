package mcp

import (
	"context"

	"github.com/metruzanca/get-hired/internal/app"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const matchingNotesDescription = "Matching notes are candidate-supplied freeform context, such as side projects, skills, or experience missing from the resume, that get-hired sends to the model alongside the resume when rating jobs. Changes affect future ratings only. Existing ratings are not re-run and no OpenRouter call is made by this tool."

type matchingNotesResult struct {
	MatchingNotes string `json:"matching_notes"`
	IsSet         bool   `json:"is_set"`
	MaxBytes      int    `json:"max_bytes"`
}

func matchingNotesResultFrom(notes string) matchingNotesResult {
	return matchingNotesResult{
		MatchingNotes: notes,
		IsSet:         notes != "",
		MaxBytes:      app.MaxMatchingNotesBytes,
	}
}

func registerMatchingNotesReadTool(server *sdk.Server, application *app.App) {
	addReadTool(server, &sdk.Tool{
		Name:        "get_matching_notes",
		Title:       "Get matching notes",
		Description: "Read the freeform matching notes used alongside the master resume when rating jobs. " + matchingNotesDescription,
	}, func(ctx context.Context, _ *sdk.CallToolRequest, _ struct{}) (*sdk.CallToolResult, matchingNotesResult, error) {
		return toolResult(getMatchingNotes(ctx, application))
	})
}

func registerMatchingNotesWriteTools(server *sdk.Server, application *app.App) {
	addWriteTool(server, &sdk.Tool{
		Name:  "set_matching_notes",
		Title: "Set matching notes",
		Description: "Replace the entire matching notes field. Use an empty string to clear it. Read the current notes first if you need to preserve them, or use append_matching_notes to add without replacing. " +
			matchingNotesDescription,
	}, true, func(ctx context.Context, _ *sdk.CallToolRequest, in setMatchingNotesInput) (*sdk.CallToolResult, matchingNotesResult, error) {
		return toolResult(setMatchingNotes(ctx, application, in))
	})

	addWriteTool(server, &sdk.Tool{
		Name:  "append_matching_notes",
		Title: "Append matching notes",
		Description: "Append a paragraph to the existing matching notes without replacing them, separated by a blank line. The combined notes must stay within the size limit. " +
			matchingNotesDescription,
	}, false, func(ctx context.Context, _ *sdk.CallToolRequest, in appendMatchingNotesInput) (*sdk.CallToolResult, matchingNotesResult, error) {
		return toolResult(appendMatchingNotes(ctx, application, in))
	})
}

type setMatchingNotesInput struct {
	Notes string `json:"notes" jsonschema:"the complete matching notes text; empty clears it"`
}

type appendMatchingNotesInput struct {
	Notes string `json:"notes" jsonschema:"text to append as a new paragraph"`
}

func getMatchingNotes(ctx context.Context, application *app.App) (matchingNotesResult, error) {
	notes, err := application.GetMatchingNotes(ctx)
	if err != nil {
		return matchingNotesResult{}, err
	}
	return matchingNotesResultFrom(notes), nil
}

func setMatchingNotes(ctx context.Context, application *app.App, in setMatchingNotesInput) (matchingNotesResult, error) {
	notes, err := application.SetMatchingNotes(ctx, in.Notes)
	if err != nil {
		return matchingNotesResult{}, err
	}
	return matchingNotesResultFrom(notes), nil
}

func appendMatchingNotes(ctx context.Context, application *app.App, in appendMatchingNotesInput) (matchingNotesResult, error) {
	notes, err := application.AppendMatchingNotes(ctx, in.Notes)
	if err != nil {
		return matchingNotesResult{}, err
	}
	return matchingNotesResultFrom(notes), nil
}
