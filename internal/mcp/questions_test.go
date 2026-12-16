package mcp

import (
	"context"
	"testing"

	"github.com/metruzanca/get-hired/internal/domain"
)

func TestMCPInterviewQuestionTools(t *testing.T) {
	application, st, first, _ := testApp(t)
	session := testSession(t, application, "secret-token")
	ctx := context.Background()

	var created createApplicationResult
	callTool(t, session, "create_application", map[string]any{"posting_id": first}, &created)
	appID := created.ApplicationID

	var generated generateQuestionsResult
	callTool(t, session, "generate_interview_questions", map[string]any{"application_id": appID}, &generated)
	if !generated.Queued || generated.RunID == 0 {
		t.Fatalf("generated = %+v", generated)
	}
	run, ok, err := st.ClaimQueuedInterviewQuestionRun(ctx)
	if err != nil || !ok {
		t.Fatalf("claim = %+v, %t, %v", run, ok, err)
	}
	if err := st.CompleteInterviewQuestionRun(ctx, run, domain.InterviewQuestionResult{
		NewQuestions: []domain.InterviewQuestionCandidate{{
			Text: "How does the team plan its roadmap?", Why: "Shows interest in ownership.",
			Audience: domain.QuestionHiringManager, MeetingKinds: []string{domain.MeetingTechnical},
			Origin: "The posting mentions quarterly planning.",
		}},
	}, domain.Usage{}, "test/model"); err != nil {
		t.Fatal(err)
	}

	var detail applicationDetailResult
	callTool(t, session, "get_application", map[string]any{"application_id": appID}, &detail)
	if len(detail.Questions) != 1 || detail.Questions[0].Text == "" {
		t.Fatalf("application questions = %+v", detail.Questions)
	}
	questionID := detail.Questions[0].ID

	var edited applicationQuestionsResult
	callTool(t, session, "update_interview_question_text", map[string]any{
		"application_id": appID, "question_id": questionID, "text": "How does the team choose quarterly priorities?",
	}, &edited)
	if len(edited.Questions) != 1 || edited.Questions[0].Text != "How does the team choose quarterly priorities?" {
		t.Fatalf("edited = %+v", edited)
	}
	var asked applicationQuestionsResult
	callTool(t, session, "ask_interview_question", map[string]any{
		"application_id": appID, "question_id": questionID, "answer": "They use a quarterly roadmap.",
	}, &asked)
	if len(asked.Questions) != 1 || asked.Questions[0].Status != domain.QuestionAsked || !asked.Stale {
		t.Fatalf("asked = %+v", asked)
	}

	callTool(t, session, "generate_interview_questions", map[string]any{"application_id": appID}, &generated)
	run, _, _ = st.ClaimQueuedInterviewQuestionRun(ctx)
	if err := st.CompleteInterviewQuestionRun(ctx, run, domain.InterviewQuestionResult{
		NewQuestions: []domain.InterviewQuestionCandidate{{
			Text: "How often does the roadmap change mid-quarter?", Why: "Follows up on the saved answer.",
			Audience: domain.QuestionHiringManager, MeetingKinds: []string{domain.MeetingTechnical},
			Origin: "The saved answer mentioned a quarterly roadmap.",
		}},
	}, domain.Usage{}, "test/model"); err != nil {
		t.Fatal(err)
	}
	callTool(t, session, "get_application", map[string]any{"application_id": appID}, &detail)
	if len(detail.Questions) != 2 {
		t.Fatalf("questions after follow-up = %+v", detail.Questions)
	}
	plannedID := detail.Questions[1].ID
	var dismissed applicationQuestionsResult
	callTool(t, session, "dismiss_interview_question", map[string]any{
		"application_id": appID, "question_id": plannedID,
	}, &dismissed)
	if dismissed.Questions[1].Status != domain.QuestionDismissed {
		t.Fatalf("dismissed = %+v", dismissed.Questions)
	}
	var restored applicationQuestionsResult
	callTool(t, session, "restore_interview_question", map[string]any{
		"application_id": appID, "question_id": plannedID,
	}, &restored)
	if restored.Questions[1].Status != domain.QuestionPlanned {
		t.Fatalf("restored = %+v", restored.Questions)
	}
}
