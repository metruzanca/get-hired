package mcp

import (
	"context"
	"strings"
	"time"

	"github.com/metruzanca/get-hired/internal/app"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type reratePostingsInput struct {
	Source          string  `json:"source,omitempty" jsonschema:"source plugin id such as hn-whoishiring, reddit, or manual; empty means all sources"`
	PostedFrom      *string `json:"posted_from,omitempty" jsonschema:"earliest posting date in YYYY-MM-DD format, inclusive; omit for the first day of the current month, pass an empty string for no lower bound"`
	PostedTo        *string `json:"posted_to,omitempty" jsonschema:"latest posting date in YYYY-MM-DD format, inclusive; omit or pass an empty string for no upper bound"`
	OnlyJobPostings *bool   `json:"only_job_postings,omitempty" jsonschema:"default true; only include postings classified as jobs"`
	IncludeHidden   bool    `json:"include_hidden,omitempty" jsonschema:"default false; include hidden postings"`
}

type rerateFilterView struct {
	Source          string `json:"source"`
	PostedFrom      string `json:"posted_from"`
	PostedTo        string `json:"posted_to"`
	OnlyJobPostings bool   `json:"only_job_postings"`
	IncludeHidden   bool   `json:"include_hidden"`
}

type rerateSampleView struct {
	ID           int64  `json:"id"`
	Title        string `json:"title"`
	Company      string `json:"company,omitempty"`
	Role         string `json:"role,omitempty"`
	Source       string `json:"source,omitempty"`
	PostedAt     string `json:"posted_at,omitempty"`
	RatingStatus string `json:"rating_status"`
}

type reratePreviewResult struct {
	Filter    rerateFilterView   `json:"filter"`
	Total     int                `json:"total"`
	WillQueue int                `json:"will_queue"`
	Pending   int                `json:"pending"`
	Running   int                `json:"running"`
	Sample    []rerateSampleView `json:"sample"`
}

type reratePostingsResult struct {
	Filter rerateFilterView `json:"filter"`
	Queued int              `json:"queued"`
}

func resolveRerateInput(in reratePostingsInput) (app.RerateQuery, rerateFilterView) {
	from := app.DefaultRerateQuery(time.Now()).PostedFrom
	if in.PostedFrom != nil {
		from = *in.PostedFrom
	}
	to := ""
	if in.PostedTo != nil {
		to = *in.PostedTo
	}
	onlyJobs := true
	if in.OnlyJobPostings != nil {
		onlyJobs = *in.OnlyJobPostings
	}
	query := app.RerateQuery{
		Source:          strings.TrimSpace(in.Source),
		PostedFrom:      strings.TrimSpace(from),
		PostedTo:        strings.TrimSpace(to),
		OnlyJobPostings: onlyJobs,
		IncludeHidden:   in.IncludeHidden,
	}
	view := rerateFilterView{
		Source: query.Source, PostedFrom: query.PostedFrom, PostedTo: query.PostedTo,
		OnlyJobPostings: query.OnlyJobPostings, IncludeHidden: query.IncludeHidden,
	}
	return query, view
}

func registerRerateReadTool(server *sdk.Server, application *app.App) {
	addReadTool(server, &sdk.Tool{
		Name:        "preview_rerate_postings",
		Title:       "Preview re-rate postings",
		Description: "Count postings matching a re-rate filter and show a sample of the ones that would be queued. Defaults to postings classified as jobs from the first day of the current month, across all sources and excluding hidden postings. Pending and running postings are counted separately and are not queued again. Does not call OpenRouter. " + untrustedDataNote,
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in reratePostingsInput) (*sdk.CallToolResult, reratePreviewResult, error) {
		return toolResult(previewReratePostings(ctx, application, in))
	})
}

func registerRerateWriteTool(server *sdk.Server, application *app.App) {
	addCostlyWriteTool(server, &sdk.Tool{
		Name:        "rerate_postings",
		Title:       "Re-rate postings",
		Description: "Queue postings matching a filter for rating again. This eventually calls OpenRouter through the background worker, can cost money, and overwrites existing scores. With auto-add enabled it can also create new To apply applications. Only done, failed, or skipped postings are queued; pending and running postings are left alone. Call preview_rerate_postings first to check the selection and count.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in reratePostingsInput) (*sdk.CallToolResult, reratePostingsResult, error) {
		return toolResult(reratePostings(ctx, application, in))
	})
}

func previewReratePostings(ctx context.Context, application *app.App, in reratePostingsInput) (reratePreviewResult, error) {
	query, view := resolveRerateInput(in)
	preview, err := application.PreviewRerate(ctx, query)
	if err != nil {
		return reratePreviewResult{}, err
	}
	out := reratePreviewResult{
		Filter: view, Total: preview.Total, WillQueue: preview.WillQueue,
		Pending: preview.Pending, Running: preview.Running,
		Sample: make([]rerateSampleView, 0, len(preview.Sample)),
	}
	for _, sample := range preview.Sample {
		out.Sample = append(out.Sample, rerateSampleView{
			ID: sample.ID, Title: sample.Title, Company: sample.Company,
			Role: sample.Role, Source: sample.Source,
			PostedAt: timeString(sample.PostedAt), RatingStatus: sample.RatingStatus,
		})
	}
	return out, nil
}

func reratePostings(ctx context.Context, application *app.App, in reratePostingsInput) (reratePostingsResult, error) {
	query, view := resolveRerateInput(in)
	queued, err := application.RerateMatching(ctx, query)
	if err != nil {
		return reratePostingsResult{}, err
	}
	return reratePostingsResult{Filter: view, Queued: queued}, nil
}
