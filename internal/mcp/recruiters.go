package mcp

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/metruzanca/get-hired/internal/app"
	"github.com/metruzanca/get-hired/internal/domain"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerRecruiterReadTools(server *sdk.Server, application *app.App) {
	addReadTool(server, &sdk.Tool{
		Name:        "list_recruiter_interactions",
		Title:       "List recruiter interactions",
		Description: "List one recruiter's correspondence timeline, newest first. Returns summaries; use get_recruiter_interaction for full content. " + untrustedDataNote,
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in listInteractionsInput) (*sdk.CallToolResult, listInteractionsResult, error) {
		return toolResult(listRecruiterInteractions(ctx, application, in))
	})

	addReadTool(server, &sdk.Tool{
		Name:        "get_recruiter_interaction",
		Title:       "Get recruiter interaction",
		Description: "Get one recruiter interaction with its full source content and user notes. " + untrustedDataNote,
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in interactionIDInput) (*sdk.CallToolResult, recruiterInteractionDetail, error) {
		return toolResult(getRecruiterInteraction(ctx, application, in.InteractionID))
	})

	addReadTool(server, &sdk.Tool{
		Name:        "get_recruiter_brief",
		Title:       "Get recruiter brief",
		Description: "Read the AI-maintained recruiter brief, including structured cited facts, stale state, refresh error, model, and timestamps.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in recruiterIDInput) (*sdk.CallToolResult, recruiterBriefResult, error) {
		return toolResult(getRecruiterBrief(ctx, application, in.RecruiterID))
	})
}

func registerRecruiterWriteTools(server *sdk.Server, application *app.App) {
	addWriteTool(server, &sdk.Tool{
		Name:        "create_recruiter",
		Title:       "Create recruiter",
		Description: "Create a recruiter or return the existing recruiter with the same normalized name and agency. Create the recruiter before adding interactions.",
	}, true, func(ctx context.Context, _ *sdk.CallToolRequest, in createRecruiterInput) (*sdk.CallToolResult, createRecruiterResult, error) {
		return toolResult(createRecruiterMCP(ctx, application, in))
	})

	addWriteTool(server, &sdk.Tool{
		Name:        "add_recruiter_interaction",
		Title:       "Add recruiter interaction",
		Description: "Add an email, LinkedIn message, call transcript, or meeting note to an existing recruiter. Content is the untouched source text; notes are your separate commentary. Marks the recruiter brief stale.",
	}, false, func(ctx context.Context, _ *sdk.CallToolRequest, in addInteractionInput) (*sdk.CallToolResult, recruiterInteractionDetail, error) {
		return toolResult(addRecruiterInteraction(ctx, application, in))
	})

	addWriteTool(server, &sdk.Tool{
		Name:        "update_recruiter_interaction",
		Title:       "Update recruiter interaction",
		Description: "Edit an existing recruiter interaction. Marks the recruiter brief stale. Deletes are not available through MCP.",
	}, true, func(ctx context.Context, _ *sdk.CallToolRequest, in updateInteractionInput) (*sdk.CallToolResult, recruiterInteractionDetail, error) {
		return toolResult(updateRecruiterInteraction(ctx, application, in))
	})

	addCostlyWriteTool(server, &sdk.Tool{
		Name:        "refresh_recruiter_brief",
		Title:       "Refresh recruiter brief",
		Description: "Queue a rebuild of the recruiter brief from all of this recruiter's interactions. This sends every interaction for the recruiter to OpenRouter and can cost money. The previous brief is kept if the refresh fails. Read the result with get_recruiter_brief.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in recruiterIDInput) (*sdk.CallToolResult, refreshBriefResult, error) {
		return toolResult(refreshRecruiterBriefMCP(ctx, application, in.RecruiterID))
	})
}

type createRecruiterInput struct {
	Name   string `json:"name" jsonschema:"recruiter name, required"`
	Agency string `json:"agency,omitempty" jsonschema:"agency or employer"`
	Email  string `json:"email,omitempty" jsonschema:"email address"`
	Phone  string `json:"phone,omitempty" jsonschema:"phone number"`
	URL    string `json:"url,omitempty" jsonschema:"full http or https profile URL"`
	Notes  string `json:"notes,omitempty" jsonschema:"user-owned general recruiter notes"`
}

type createRecruiterResult struct {
	RecruiterID int64            `json:"recruiter_id"`
	Created     bool             `json:"created"`
	Recruiter   recruiterSummary `json:"recruiter"`
}

func createRecruiterMCP(ctx context.Context, application *app.App, in createRecruiterInput) (createRecruiterResult, error) {
	created, err := application.CreateRecruiter(ctx, domain.RecruiterInput{
		Name: in.Name, Agency: in.Agency, Email: in.Email,
		Phone: in.Phone, URL: in.URL, Notes: in.Notes,
	})
	if err != nil {
		return createRecruiterResult{}, err
	}
	detail, err := application.Store.GetRecruiter(ctx, created.ID)
	if err != nil {
		return createRecruiterResult{}, err
	}
	return createRecruiterResult{
		RecruiterID: created.ID, Created: created.Created,
		Recruiter: recruiterSummaryFrom(detail.Recruiter),
	}, nil
}

type listInteractionsInput struct {
	RecruiterID int64  `json:"recruiter_id" jsonschema:"the recruiter id"`
	Limit       int    `json:"limit,omitempty" jsonschema:"page size from 1 to 100, default 20"`
	Cursor      string `json:"cursor,omitempty" jsonschema:"next_cursor from the previous call"`
}

type recruiterInteractionSummary struct {
	ID          int64  `json:"id"`
	RecruiterID int64  `json:"recruiter_id"`
	Kind        string `json:"kind"`
	Direction   string `json:"direction"`
	OccurredAt  string `json:"occurred_at"`
	Subject     string `json:"subject,omitempty"`
	Preview     string `json:"preview"`
	HasNotes    bool   `json:"has_notes"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

type listInteractionsResult struct {
	Interactions []recruiterInteractionSummary `json:"interactions"`
	HasMore      bool                          `json:"has_more"`
	NextCursor   string                        `json:"next_cursor,omitempty"`
}

func listRecruiterInteractions(ctx context.Context, application *app.App, in listInteractionsInput) (listInteractionsResult, error) {
	if in.RecruiterID <= 0 {
		return listInteractionsResult{}, fmt.Errorf("recruiter_id must be positive")
	}
	limit, offset, err := pageBounds(in.Limit, in.Cursor)
	if err != nil {
		return listInteractionsResult{}, err
	}
	if _, err := application.Store.GetRecruiter(ctx, in.RecruiterID); err != nil {
		return listInteractionsResult{}, notFound("recruiter", in.RecruiterID, err)
	}
	items, err := application.Store.ListRecruiterInteractions(ctx, in.RecruiterID)
	if err != nil {
		return listInteractionsResult{}, err
	}
	if offset >= len(items) {
		return listInteractionsResult{Interactions: []recruiterInteractionSummary{}, HasMore: false}, nil
	}
	end := offset + limit
	hasMore := end < len(items)
	if end > len(items) {
		end = len(items)
	}
	out := listInteractionsResult{
		Interactions: make([]recruiterInteractionSummary, 0, end-offset),
		HasMore:      hasMore,
	}
	for _, item := range items[offset:end] {
		out.Interactions = append(out.Interactions, recruiterInteractionSummary{
			ID: item.ID, RecruiterID: item.RecruiterID, Kind: item.Kind,
			Direction: item.Direction, OccurredAt: timeString(item.OccurredAt),
			Subject: item.Subject, Preview: previewText(item.Content, 300),
			HasNotes:  strings.TrimSpace(item.Notes) != "",
			CreatedAt: timeString(item.CreatedAt), UpdatedAt: timeString(item.UpdatedAt),
		})
	}
	if hasMore {
		out.NextCursor = encodeCursor(end)
	}
	return out, nil
}

func previewText(text string, max int) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) <= max {
		return string(runes)
	}
	return string(runes[:max]) + "…"
}

type interactionIDInput struct {
	InteractionID int64 `json:"interaction_id" jsonschema:"the interaction id"`
}

type recruiterInteractionDetail struct {
	ID          int64  `json:"id"`
	RecruiterID int64  `json:"recruiter_id"`
	Kind        string `json:"kind"`
	Direction   string `json:"direction"`
	OccurredAt  string `json:"occurred_at"`
	Subject     string `json:"subject,omitempty"`
	Content     string `json:"content"`
	Notes       string `json:"notes,omitempty"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

func recruiterInteractionDetailFrom(item domain.RecruiterInteraction) recruiterInteractionDetail {
	return recruiterInteractionDetail{
		ID: item.ID, RecruiterID: item.RecruiterID, Kind: item.Kind,
		Direction: item.Direction, OccurredAt: timeString(item.OccurredAt),
		Subject: item.Subject, Content: item.Content, Notes: item.Notes,
		CreatedAt: timeString(item.CreatedAt), UpdatedAt: timeString(item.UpdatedAt),
	}
}

func getRecruiterInteraction(ctx context.Context, application *app.App, id int64) (recruiterInteractionDetail, error) {
	if id <= 0 {
		return recruiterInteractionDetail{}, fmt.Errorf("interaction_id must be positive")
	}
	item, err := application.Store.GetRecruiterInteraction(ctx, id)
	if err != nil {
		return recruiterInteractionDetail{}, notFound("interaction", id, err)
	}
	return recruiterInteractionDetailFrom(item), nil
}

type addInteractionInput struct {
	RecruiterID int64  `json:"recruiter_id" jsonschema:"the existing recruiter id"`
	Kind        string `json:"kind" jsonschema:"email, linkedin, call, meeting, or other"`
	Direction   string `json:"direction" jsonschema:"inbound or outbound"`
	OccurredAt  string `json:"occurred_at" jsonschema:"when the interaction happened in RFC3339 format with a timezone"`
	Subject     string `json:"subject,omitempty" jsonschema:"optional subject"`
	Content     string `json:"content" jsonschema:"the original pasted email, message, or transcript"`
	Notes       string `json:"notes,omitempty" jsonschema:"optional user commentary separate from content"`
}

func parseInteractionInput(kind, direction, occurredAt, subject, content, notes string) (domain.RecruiterInteractionInput, error) {
	occurred, err := time.Parse(time.RFC3339, strings.TrimSpace(occurredAt))
	if err != nil {
		return domain.RecruiterInteractionInput{}, fmt.Errorf("occurred_at must be an RFC3339 time with a timezone")
	}
	return domain.RecruiterInteractionInput{
		Kind: kind, Direction: direction, OccurredAt: occurred,
		Subject: subject, Content: content, Notes: notes,
	}, nil
}

func addRecruiterInteraction(ctx context.Context, application *app.App, in addInteractionInput) (recruiterInteractionDetail, error) {
	input, err := parseInteractionInput(in.Kind, in.Direction, in.OccurredAt, in.Subject, in.Content, in.Notes)
	if err != nil {
		return recruiterInteractionDetail{}, err
	}
	input.RecruiterID = in.RecruiterID
	item, err := application.CreateRecruiterInteraction(ctx, input)
	if err != nil {
		return recruiterInteractionDetail{}, err
	}
	return recruiterInteractionDetailFrom(item), nil
}

type updateInteractionInput struct {
	InteractionID int64  `json:"interaction_id" jsonschema:"the interaction id"`
	Kind          string `json:"kind" jsonschema:"email, linkedin, call, meeting, or other"`
	Direction     string `json:"direction" jsonschema:"inbound or outbound"`
	OccurredAt    string `json:"occurred_at" jsonschema:"when the interaction happened in RFC3339 format with a timezone"`
	Subject       string `json:"subject,omitempty" jsonschema:"optional subject"`
	Content       string `json:"content" jsonschema:"the original pasted email, message, or transcript"`
	Notes         string `json:"notes,omitempty" jsonschema:"optional user commentary separate from content"`
}

func updateRecruiterInteraction(ctx context.Context, application *app.App, in updateInteractionInput) (recruiterInteractionDetail, error) {
	input, err := parseInteractionInput(in.Kind, in.Direction, in.OccurredAt, in.Subject, in.Content, in.Notes)
	if err != nil {
		return recruiterInteractionDetail{}, err
	}
	item, err := application.UpdateRecruiterInteraction(ctx, in.InteractionID, input)
	if err != nil {
		return recruiterInteractionDetail{}, err
	}
	return recruiterInteractionDetailFrom(item), nil
}

type recruiterBriefFactOutput struct {
	Text           string  `json:"text"`
	InteractionIDs []int64 `json:"interaction_ids"`
}

type recruiterBriefResult struct {
	RecruiterID  int64                      `json:"recruiter_id"`
	Summary      string                     `json:"summary,omitempty"`
	Identity     []recruiterBriefFactOutput `json:"identity"`
	Roles        []recruiterBriefFactOutput `json:"roles"`
	Compensation []recruiterBriefFactOutput `json:"compensation"`
	Preferences  []recruiterBriefFactOutput `json:"preferences"`
	FollowUps    []recruiterBriefFactOutput `json:"follow_ups"`
	Relationship []recruiterBriefFactOutput `json:"relationship"`
	Status       string                     `json:"status,omitempty"`
	Stale        bool                       `json:"stale"`
	Error        string                     `json:"error,omitempty"`
	Model        string                     `json:"model,omitempty"`
	GeneratedAt  string                     `json:"generated_at,omitempty"`
	UpdatedAt    string                     `json:"updated_at,omitempty"`
}

func recruiterBriefResultFrom(brief domain.RecruiterBrief) recruiterBriefResult {
	convert := func(facts []domain.RecruiterBriefFact) []recruiterBriefFactOutput {
		out := make([]recruiterBriefFactOutput, 0, len(facts))
		for _, fact := range facts {
			out = append(out, recruiterBriefFactOutput{Text: fact.Text, InteractionIDs: fact.InteractionIDs})
		}
		return out
	}
	return recruiterBriefResult{
		RecruiterID: brief.RecruiterID, Summary: brief.Data.Summary,
		Identity: convert(brief.Data.Identity), Roles: convert(brief.Data.Roles),
		Compensation: convert(brief.Data.Compensation), Preferences: convert(brief.Data.Preferences),
		FollowUps: convert(brief.Data.FollowUps), Relationship: convert(brief.Data.Relationship),
		Status: brief.Status, Stale: brief.Stale, Error: brief.Error, Model: brief.Model,
		GeneratedAt: timeString(brief.GeneratedAt), UpdatedAt: timeString(brief.UpdatedAt),
	}
}

func getRecruiterBrief(ctx context.Context, application *app.App, recruiterID int64) (recruiterBriefResult, error) {
	if recruiterID <= 0 {
		return recruiterBriefResult{}, fmt.Errorf("recruiter_id must be positive")
	}
	if _, err := application.Store.GetRecruiter(ctx, recruiterID); err != nil {
		return recruiterBriefResult{}, notFound("recruiter", recruiterID, err)
	}
	brief, err := application.Store.GetRecruiterBrief(ctx, recruiterID)
	if err != nil {
		return recruiterBriefResult{}, err
	}
	return recruiterBriefResultFrom(brief), nil
}

type refreshBriefResult struct {
	Queued bool                 `json:"queued"`
	Brief  recruiterBriefResult `json:"brief"`
}

func refreshRecruiterBriefMCP(ctx context.Context, application *app.App, recruiterID int64) (refreshBriefResult, error) {
	brief, err := application.RefreshRecruiterBrief(ctx, recruiterID)
	if err != nil {
		return refreshBriefResult{}, err
	}
	return refreshBriefResult{Queued: true, Brief: recruiterBriefResultFrom(brief)}, nil
}
