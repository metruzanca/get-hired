package mcp

import (
	"context"
	"fmt"

	"github.com/metruzanca/get-hired/internal/app"
	"github.com/metruzanca/get-hired/internal/domain"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type interviewQuestionView struct {
	ID              int64    `json:"id"`
	Text            string   `json:"text"`
	Why             string   `json:"why"`
	Audience        string   `json:"audience"`
	MeetingKinds    []string `json:"meeting_kinds"`
	Origin          string   `json:"origin"`
	Status          string   `json:"status"`
	Answer          string   `json:"answer,omitempty"`
	SupersedeReason string   `json:"supersede_reason,omitempty"`
	AskedAt         string   `json:"asked_at,omitempty"`
	CreatedAt       string   `json:"created_at,omitempty"`
	UpdatedAt       string   `json:"updated_at,omitempty"`
}

type applicationQuestionsResult struct {
	ApplicationID int64                   `json:"application_id"`
	Questions     []interviewQuestionView `json:"questions"`
	Stale         bool                    `json:"stale"`
	Busy          bool                    `json:"busy"`
	HasGenerated  bool                    `json:"has_generated"`
	RunStatus     string                  `json:"run_status,omitempty"`
	RunError      string                  `json:"run_error,omitempty"`
	LastGenerated string                  `json:"last_generated_at,omitempty"`
}

func questionViewsFrom(questions []domain.InterviewQuestion) []interviewQuestionView {
	out := make([]interviewQuestionView, 0, len(questions))
	for _, item := range questions {
		out = append(out, interviewQuestionView{
			ID: item.ID, Text: item.Text, Why: item.Why, Audience: item.Audience,
			MeetingKinds: item.MeetingKinds, Origin: item.Origin, Status: item.Status,
			Answer: item.Answer, SupersedeReason: item.SupersedeReason,
			AskedAt: timeString(item.AskedAt), CreatedAt: timeString(item.CreatedAt),
			UpdatedAt: timeString(item.UpdatedAt),
		})
	}
	return out
}

func questionsResultFromState(applicationID int64, state domain.InterviewQuestionState) applicationQuestionsResult {
	return applicationQuestionsResult{
		ApplicationID: applicationID,
		Questions:     questionViewsFrom(state.Questions),
		Stale:         state.Stale,
		Busy:          state.Busy,
		HasGenerated:  state.HasGenerated,
		RunStatus:     state.LatestRun.Status,
		RunError:      state.LatestRun.Error,
		LastGenerated: timeString(state.LastGeneratedAt),
	}
}

func loadQuestionsResult(ctx context.Context, application *app.App, applicationID int64) (applicationQuestionsResult, error) {
	state, err := application.Store.GetInterviewQuestionState(ctx, applicationID)
	if err != nil {
		return applicationQuestionsResult{}, notFound("application", applicationID, err)
	}
	return questionsResultFromState(applicationID, state), nil
}

func registerQuestionWriteTools(server *sdk.Server, application *app.App) {
	addCostlyWriteTool(server, &sdk.Tool{
		Name:        "generate_interview_questions",
		Title:       "Generate interview questions",
		Description: "Queue an AI pass that adds interview questions to ask a recruiter or interviewer. It reads this application's posting, verified role data, resume context, notes, meetings, submission answers, and existing questions, and sends them to OpenRouter, which can cost money. Existing questions and answers are preserved. Read the result with get_application.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in questionApplicationInput) (*sdk.CallToolResult, generateQuestionsResult, error) {
		return toolResult(generateInterviewQuestions(ctx, application, in.ApplicationID))
	})

	addWriteTool(server, &sdk.Tool{
		Name:        "update_interview_question_text",
		Title:       "Edit interview question",
		Description: "Edit the wording of an interview question. The status, answer, and history stay unchanged.",
	}, false, func(ctx context.Context, _ *sdk.CallToolRequest, in updateInterviewQuestionInput) (*sdk.CallToolResult, applicationQuestionsResult, error) {
		return toolResult(updateInterviewQuestionText(ctx, application, in))
	})

	addWriteTool(server, &sdk.Tool{
		Name:        "ask_interview_question",
		Title:       "Mark interview question asked",
		Description: "Mark a planned or already asked interview question as asked and optionally save what the user learned. Saving a changed answer marks the question set stale so a later generation can build follow-up questions.",
	}, false, func(ctx context.Context, _ *sdk.CallToolRequest, in askInterviewQuestionInput) (*sdk.CallToolResult, applicationQuestionsResult, error) {
		return toolResult(askInterviewQuestion(ctx, application, in))
	})

	addWriteTool(server, &sdk.Tool{
		Name:        "dismiss_interview_question",
		Title:       "Dismiss interview question",
		Description: "Dismiss a planned interview question without deleting it. It can be restored later.",
	}, true, func(ctx context.Context, _ *sdk.CallToolRequest, in questionActionInput) (*sdk.CallToolResult, applicationQuestionsResult, error) {
		return toolResult(dismissInterviewQuestion(ctx, application, in))
	})

	addWriteTool(server, &sdk.Tool{
		Name:        "restore_interview_question",
		Title:       "Restore interview question",
		Description: "Restore a dismissed or superseded interview question to planned.",
	}, true, func(ctx context.Context, _ *sdk.CallToolRequest, in questionActionInput) (*sdk.CallToolResult, applicationQuestionsResult, error) {
		return toolResult(restoreInterviewQuestion(ctx, application, in))
	})
}

type questionApplicationInput struct {
	ApplicationID int64 `json:"application_id" jsonschema:"the application id"`
}

type generateQuestionsResult struct {
	Queued bool  `json:"queued"`
	RunID  int64 `json:"run_id"`
}

func generateInterviewQuestions(ctx context.Context, application *app.App, applicationID int64) (generateQuestionsResult, error) {
	if applicationID <= 0 {
		return generateQuestionsResult{}, fmt.Errorf("application_id must be positive")
	}
	runID, err := application.GenerateInterviewQuestions(ctx, applicationID)
	if err != nil {
		return generateQuestionsResult{}, err
	}
	return generateQuestionsResult{Queued: true, RunID: runID}, nil
}

type updateInterviewQuestionInput struct {
	ApplicationID int64  `json:"application_id" jsonschema:"the application id"`
	QuestionID    int64  `json:"question_id" jsonschema:"the interview question id"`
	Text          string `json:"text" jsonschema:"new question wording"`
}

func updateInterviewQuestionText(ctx context.Context, application *app.App, in updateInterviewQuestionInput) (applicationQuestionsResult, error) {
	if in.ApplicationID <= 0 || in.QuestionID <= 0 {
		return applicationQuestionsResult{}, fmt.Errorf("application_id and question_id must be positive")
	}
	if _, err := application.UpdateInterviewQuestionText(ctx, in.ApplicationID, in.QuestionID, in.Text); err != nil {
		return applicationQuestionsResult{}, err
	}
	return loadQuestionsResult(ctx, application, in.ApplicationID)
}

type askInterviewQuestionInput struct {
	ApplicationID int64  `json:"application_id" jsonschema:"the application id"`
	QuestionID    int64  `json:"question_id" jsonschema:"the interview question id"`
	Answer        string `json:"answer,omitempty" jsonschema:"what the user learned, optional, up to 32 KB"`
}

func askInterviewQuestion(ctx context.Context, application *app.App, in askInterviewQuestionInput) (applicationQuestionsResult, error) {
	if in.ApplicationID <= 0 || in.QuestionID <= 0 {
		return applicationQuestionsResult{}, fmt.Errorf("application_id and question_id must be positive")
	}
	if _, err := application.AskInterviewQuestion(ctx, in.ApplicationID, in.QuestionID, in.Answer); err != nil {
		return applicationQuestionsResult{}, err
	}
	return loadQuestionsResult(ctx, application, in.ApplicationID)
}

type questionActionInput struct {
	ApplicationID int64 `json:"application_id" jsonschema:"the application id"`
	QuestionID    int64 `json:"question_id" jsonschema:"the interview question id"`
}

func dismissInterviewQuestion(ctx context.Context, application *app.App, in questionActionInput) (applicationQuestionsResult, error) {
	if in.ApplicationID <= 0 || in.QuestionID <= 0 {
		return applicationQuestionsResult{}, fmt.Errorf("application_id and question_id must be positive")
	}
	if _, err := application.DismissInterviewQuestion(ctx, in.ApplicationID, in.QuestionID); err != nil {
		return applicationQuestionsResult{}, err
	}
	return loadQuestionsResult(ctx, application, in.ApplicationID)
}

func restoreInterviewQuestion(ctx context.Context, application *app.App, in questionActionInput) (applicationQuestionsResult, error) {
	if in.ApplicationID <= 0 || in.QuestionID <= 0 {
		return applicationQuestionsResult{}, fmt.Errorf("application_id and question_id must be positive")
	}
	if _, err := application.RestoreInterviewQuestion(ctx, in.ApplicationID, in.QuestionID); err != nil {
		return applicationQuestionsResult{}, err
	}
	return loadQuestionsResult(ctx, application, in.ApplicationID)
}
