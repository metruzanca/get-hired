package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/metruzanca/get-hired/internal/app"
	"github.com/metruzanca/get-hired/internal/domain"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerWriteTools(server *sdk.Server, application *app.App) {
	addWriteTool(server, &sdk.Tool{
		Name:  "add_posting",
		Title: "Add posting",
		Description: "Save a manually entered job posting with fields supplied by the agent. It does not run AI extraction or rating and does not spend OpenRouter credits; the posting is marked not rated and can be rated later in the UI. Repeating the same URL or content returns the existing posting. " +
			untrustedDataNote,
	}, true, func(ctx context.Context, _ *sdk.CallToolRequest, in addPostingInput) (*sdk.CallToolResult, addPostingResult, error) {
		return toolResult(addPosting(ctx, application, in))
	})

	addWriteTool(server, &sdk.Tool{
		Name:        "create_application",
		Title:       "Create application",
		Description: "Start tracking a posting as an application in the To apply stage. Returns the existing open application instead of creating a duplicate. It does not open a browser or submit anything.",
	}, true, func(ctx context.Context, _ *sdk.CallToolRequest, in createApplicationInput) (*sdk.CallToolResult, createApplicationResult, error) {
		return toolResult(createApplication(ctx, application, in))
	})

	addWriteTool(server, &sdk.Tool{
		Name:        "move_application",
		Title:       "Move application",
		Description: "Move an application between to_apply, applied, interviewing, and offer. To close an application use close_application with an outcome. Closed applications cannot be moved.",
	}, true, func(ctx context.Context, _ *sdk.CallToolRequest, in moveApplicationInput) (*sdk.CallToolResult, applicationSummary, error) {
		return toolResult(moveApplication(ctx, application, in))
	})

	addWriteTool(server, &sdk.Tool{
		Name:        "close_application",
		Title:       "Close application",
		Description: "Close an application with an outcome: rejected, withdrew, ghosted, or accepted. Repeating the same close is a no-op.",
	}, true, func(ctx context.Context, _ *sdk.CallToolRequest, in closeApplicationInput) (*sdk.CallToolResult, applicationSummary, error) {
		return toolResult(closeApplication(ctx, application, in))
	})

	addWriteTool(server, &sdk.Tool{
		Name:        "add_application_note",
		Title:       "Add application note",
		Description: "Append a note to an application timeline. Notes are limited to 32 KB and cannot be edited or deleted through this server.",
	}, false, func(ctx context.Context, _ *sdk.CallToolRequest, in addApplicationNoteInput) (*sdk.CallToolResult, addNoteResult, error) {
		return toolResult(addApplicationNote(ctx, application, in))
	})

	addWriteTool(server, &sdk.Tool{
		Name:        "schedule_meeting",
		Title:       "Schedule meeting",
		Description: "Schedule a meeting for an application. Starts_at must be RFC3339 with a timezone. Scheduling on an Applied application advances it to Interviewing, matching the UI behavior.",
	}, false, func(ctx context.Context, _ *sdk.CallToolRequest, in scheduleMeetingInput) (*sdk.CallToolResult, scheduleMeetingResult, error) {
		return toolResult(scheduleMeeting(ctx, application, in))
	})

	addWriteTool(server, &sdk.Tool{
		Name:        "set_posting_hidden",
		Title:       "Hide or restore posting",
		Description: "Hide a posting from the default search and library view, or restore it. This is reversible and does not delete anything.",
	}, true, func(ctx context.Context, _ *sdk.CallToolRequest, in setPostingHiddenInput) (*sdk.CallToolResult, setPostingHiddenResult, error) {
		return toolResult(setPostingHidden(ctx, application, in))
	})

	registerMatchingNotesWriteTools(server, application)
	registerRerateWriteTool(server, application)
	registerRecruiterWriteTools(server, application)
	registerQuestionWriteTools(server, application)
}

type addPostingInput struct {
	Title       string `json:"title" jsonschema:"job title, required"`
	Company     string `json:"company,omitempty" jsonschema:"company name"`
	Role        string `json:"role,omitempty" jsonschema:"role name when it differs from the title"`
	Location    string `json:"location,omitempty" jsonschema:"job location"`
	Workplace   string `json:"workplace,omitempty" jsonschema:"remote, hybrid, or onsite"`
	Salary      string `json:"salary,omitempty" jsonschema:"salary text as shown in the posting"`
	URL         string `json:"url,omitempty" jsonschema:"full http or https job URL"`
	Description string `json:"description,omitempty" jsonschema:"job description or pasted posting text, up to 64 KB"`
	Author      string `json:"author,omitempty" jsonschema:"poster or source author, optional"`
	RecruiterID int64  `json:"recruiter_id,omitempty" jsonschema:"optional recruiter id to attribute the posting to"`
}

type addPostingResult struct {
	PostingID int64          `json:"posting_id"`
	Created   bool           `json:"created"`
	Posting   postingSummary `json:"posting"`
}

func addPosting(ctx context.Context, application *app.App, in addPostingInput) (addPostingResult, error) {
	externalID := manualExternalID(in)
	if id, ok, err := application.Store.FindManualPostingByExternalID(ctx, externalID); err != nil {
		return addPostingResult{}, err
	} else if ok {
		summary, err := postingSummaryByID(ctx, application, id)
		if err != nil {
			return addPostingResult{}, err
		}
		return addPostingResult{PostingID: id, Created: false, Posting: summary}, nil
	}
	id, err := application.CreateManualPosting(ctx, domain.ManualPostingInput{
		ExternalID: externalID, Title: in.Title, Company: in.Company, Role: in.Role,
		Location: in.Location, Workplace: in.Workplace, Salary: in.Salary,
		URL: in.URL, Body: in.Description, Author: in.Author,
		RecruiterID: in.RecruiterID, RatingStatus: domain.RatingSkipped,
	})
	if err != nil {
		return addPostingResult{}, err
	}
	summary, err := postingSummaryByID(ctx, application, id)
	if err != nil {
		return addPostingResult{}, err
	}
	return addPostingResult{PostingID: id, Created: true, Posting: summary}, nil
}

func manualExternalID(in addPostingInput) string {
	basis := strings.TrimSpace(in.URL)
	if basis == "" {
		basis = strings.Join([]string{
			strings.TrimSpace(in.Title), strings.TrimSpace(in.Company),
			strings.TrimSpace(in.Role), strings.TrimSpace(in.Description),
		}, "\x00")
	}
	sum := sha256.Sum256([]byte(basis))
	return "mcp-" + hex.EncodeToString(sum[:])
}

func postingSummaryByID(ctx context.Context, application *app.App, id int64) (postingSummary, error) {
	posting, err := application.Store.GetPosting(ctx, id)
	if err != nil {
		return postingSummary{}, notFound("posting", id, err)
	}
	open, err := application.Store.OpenApplicationsByPostingIDs(ctx, []int64{id})
	if err != nil {
		return postingSummary{}, err
	}
	var current *domain.Application
	if app, ok := open[id]; ok {
		current = &app
	}
	return postingSummaryFrom(posting, current), nil
}

type createApplicationInput struct {
	PostingID int64 `json:"posting_id" jsonschema:"the posting id to track"`
}

type createApplicationResult struct {
	ApplicationID int64  `json:"application_id"`
	PostingID     int64  `json:"posting_id"`
	Stage         string `json:"stage"`
	Created       bool   `json:"created"`
}

func createApplication(ctx context.Context, application *app.App, in createApplicationInput) (createApplicationResult, error) {
	if in.PostingID <= 0 {
		return createApplicationResult{}, fmt.Errorf("posting_id must be positive")
	}
	created, isNew, err := application.Store.EnsureApplication(ctx, in.PostingID)
	if err != nil {
		return createApplicationResult{}, notFound("posting", in.PostingID, err)
	}
	return createApplicationResult{
		ApplicationID: created.ID, PostingID: in.PostingID,
		Stage: created.Stage, Created: isNew,
	}, nil
}

type moveApplicationInput struct {
	ApplicationID int64  `json:"application_id" jsonschema:"the application id"`
	Stage         string `json:"stage" jsonschema:"to_apply, applied, interviewing, or offer"`
}

func moveApplication(ctx context.Context, application *app.App, in moveApplicationInput) (applicationSummary, error) {
	if in.ApplicationID <= 0 {
		return applicationSummary{}, fmt.Errorf("application_id must be positive")
	}
	if !domain.ValidStage(in.Stage) || in.Stage == domain.StageClosed {
		return applicationSummary{}, fmt.Errorf("stage must be to_apply, applied, interviewing, or offer; use close_application for closed")
	}
	current, err := application.Store.GetApplication(ctx, in.ApplicationID)
	if err != nil {
		return applicationSummary{}, notFound("application", in.ApplicationID, err)
	}
	if current.Stage == domain.StageClosed {
		return applicationSummary{}, fmt.Errorf("application %d is closed; create a new application to pursue the posting again", in.ApplicationID)
	}
	if current.Stage != in.Stage {
		if err := application.MoveApplication(ctx, in.ApplicationID, in.Stage); err != nil {
			return applicationSummary{}, err
		}
		if current, err = application.Store.GetApplication(ctx, in.ApplicationID); err != nil {
			return applicationSummary{}, notFound("application", in.ApplicationID, err)
		}
	}
	return applicationSummaryFrom(current), nil
}

type closeApplicationInput struct {
	ApplicationID int64  `json:"application_id" jsonschema:"the application id"`
	Outcome       string `json:"outcome" jsonschema:"rejected, withdrew, ghosted, or accepted"`
}

func closeApplication(ctx context.Context, application *app.App, in closeApplicationInput) (applicationSummary, error) {
	if in.ApplicationID <= 0 {
		return applicationSummary{}, fmt.Errorf("application_id must be positive")
	}
	if in.Outcome == "" || !domain.ValidOutcome(in.Outcome) {
		return applicationSummary{}, fmt.Errorf("outcome must be rejected, withdrew, ghosted, or accepted")
	}
	current, err := application.Store.GetApplication(ctx, in.ApplicationID)
	if err != nil {
		return applicationSummary{}, notFound("application", in.ApplicationID, err)
	}
	if current.Stage == domain.StageClosed && current.Outcome == in.Outcome {
		return applicationSummaryFrom(current), nil
	}
	if current.Stage != domain.StageClosed {
		if err := application.MoveApplication(ctx, in.ApplicationID, domain.StageClosed); err != nil {
			return applicationSummary{}, err
		}
	}
	if current.Outcome != in.Outcome {
		if err := application.SetApplicationOutcome(ctx, in.ApplicationID, in.Outcome); err != nil {
			return applicationSummary{}, err
		}
	}
	if current, err = application.Store.GetApplication(ctx, in.ApplicationID); err != nil {
		return applicationSummary{}, notFound("application", in.ApplicationID, err)
	}
	return applicationSummaryFrom(current), nil
}

type addApplicationNoteInput struct {
	ApplicationID int64  `json:"application_id" jsonschema:"the application id"`
	Body          string `json:"body" jsonschema:"note text, up to 32 KB"`
}

type addNoteResult struct {
	ApplicationID int64     `json:"application_id"`
	Note          eventView `json:"note"`
}

func addApplicationNote(ctx context.Context, application *app.App, in addApplicationNoteInput) (addNoteResult, error) {
	if in.ApplicationID <= 0 {
		return addNoteResult{}, fmt.Errorf("application_id must be positive")
	}
	if _, err := application.Store.GetApplication(ctx, in.ApplicationID); err != nil {
		return addNoteResult{}, notFound("application", in.ApplicationID, err)
	}
	event, err := application.AddApplicationNote(ctx, in.ApplicationID, in.Body)
	if err != nil {
		return addNoteResult{}, err
	}
	return addNoteResult{
		ApplicationID: in.ApplicationID,
		Note: eventView{
			ID: event.ID, Kind: event.Kind, Body: event.Body,
			OccurredAt: timeString(event.OccurredAt),
		},
	}, nil
}

type scheduleMeetingInput struct {
	ApplicationID   int64  `json:"application_id" jsonschema:"the application id"`
	Kind            string `json:"kind" jsonschema:"call, screening, technical, or onsite"`
	StartsAt        string `json:"starts_at" jsonschema:"start time in RFC3339 format with a timezone, for example 2026-12-15T14:00:00-05:00"`
	DurationMinutes int    `json:"duration_minutes,omitempty" jsonschema:"duration in minutes, up to 1440"`
	Attendees       string `json:"attendees,omitempty" jsonschema:"attendee names or emails"`
	Location        string `json:"location,omitempty" jsonschema:"interview location"`
	Link            string `json:"link,omitempty" jsonschema:"full http or https meeting link"`
	Notes           string `json:"notes,omitempty" jsonschema:"meeting notes, up to 32 KB"`
}

type scheduleMeetingResult struct {
	Meeting          meetingView `json:"meeting"`
	ApplicationStage string      `json:"application_stage"`
}

func scheduleMeeting(ctx context.Context, application *app.App, in scheduleMeetingInput) (scheduleMeetingResult, error) {
	if in.ApplicationID <= 0 {
		return scheduleMeetingResult{}, fmt.Errorf("application_id must be positive")
	}
	if !domain.ValidMeetingKind(in.Kind) {
		return scheduleMeetingResult{}, fmt.Errorf("kind must be call, screening, technical, or onsite")
	}
	starts, err := time.Parse(time.RFC3339, strings.TrimSpace(in.StartsAt))
	if err != nil {
		return scheduleMeetingResult{}, fmt.Errorf("starts_at must be an RFC3339 time with a timezone")
	}
	if in.DurationMinutes < 0 || in.DurationMinutes > 24*60 {
		return scheduleMeetingResult{}, fmt.Errorf("duration_minutes must be between 0 and 1440")
	}
	if _, err := application.Store.GetApplication(ctx, in.ApplicationID); err != nil {
		return scheduleMeetingResult{}, notFound("application", in.ApplicationID, err)
	}
	meeting, err := application.ScheduleApplicationMeeting(ctx, in.ApplicationID, domain.MeetingInput{
		Kind: in.Kind, StartsAt: starts, DurationMinutes: in.DurationMinutes,
		Attendees: in.Attendees, Location: in.Location, Link: in.Link, Notes: in.Notes,
	})
	if err != nil {
		return scheduleMeetingResult{}, err
	}
	updated, err := application.Store.GetApplication(ctx, in.ApplicationID)
	if err != nil {
		return scheduleMeetingResult{}, notFound("application", in.ApplicationID, err)
	}
	return scheduleMeetingResult{
		Meeting: meetingViewFrom(meeting, true), ApplicationStage: updated.Stage,
	}, nil
}

type setPostingHiddenInput struct {
	PostingID int64 `json:"posting_id" jsonschema:"the posting id"`
	Hidden    *bool `json:"hidden" jsonschema:"true to hide, false to restore"`
}

type setPostingHiddenResult struct {
	PostingID int64 `json:"posting_id"`
	Hidden    bool  `json:"hidden"`
}

func setPostingHidden(ctx context.Context, application *app.App, in setPostingHiddenInput) (setPostingHiddenResult, error) {
	if in.PostingID <= 0 {
		return setPostingHiddenResult{}, fmt.Errorf("posting_id must be positive")
	}
	if in.Hidden == nil {
		return setPostingHiddenResult{}, fmt.Errorf("hidden is required; use true to hide or false to restore")
	}
	if err := application.SetPostingHidden(ctx, in.PostingID, *in.Hidden); err != nil {
		return setPostingHiddenResult{}, notFound("posting", in.PostingID, err)
	}
	return setPostingHiddenResult{PostingID: in.PostingID, Hidden: *in.Hidden}, nil
}
