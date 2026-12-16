package store

import (
	"context"
	"testing"
	"time"

	"github.com/metruzanca/get-hired/internal/domain"
)

func TestInterviewQuestionLifecycleAndCoalescing(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	src := testSource(t, st)
	posting := testPosting(t, st, src, "question-lifecycle")
	app := testApplication(t, st, posting)

	state, err := st.GetInterviewQuestionState(ctx, app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if state.ContextVersion != 0 || state.Busy || state.HasGenerated {
		t.Fatalf("initial state = %+v", state)
	}

	if _, err := st.AddNote(ctx, app.ID, "Recruiter said the team is growing."); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddNote(ctx, app.ID, "They use Go and Postgres."); err != nil {
		t.Fatal(err)
	}
	state, _ = st.GetInterviewQuestionState(ctx, app.ID)
	if state.ContextVersion != 2 || state.LatestRun.Status != domain.QuestionRunQueued || !state.Busy {
		t.Fatalf("state after notes = %+v", state)
	}
	run, ok, err := st.ClaimQueuedInterviewQuestionRun(ctx)
	if err != nil || !ok {
		t.Fatalf("claim = %+v, %t, %v", run, ok, err)
	}
	if run.ContextVersion != 2 || run.Trigger != domain.QuestionTriggerAuto {
		t.Fatalf("run = %+v", run)
	}
	if _, ok, err := st.ClaimQueuedInterviewQuestionRun(ctx); err != nil || ok {
		t.Fatalf("second claim = %t, %v", ok, err)
	}
	result := domain.InterviewQuestionResult{
		NewQuestions: []domain.InterviewQuestionCandidate{
			{
				Text: "How does the team decide what to build next?", Why: "Shows interest in product ownership.",
				Audience: domain.QuestionHiringManager, MeetingKinds: []string{domain.MeetingTechnical},
				Origin: "Recruiter said the team is growing.",
			},
			{
				Text: "Invalid audience is skipped.", Why: "Invalid.", Audience: "peer",
				MeetingKinds: []string{domain.MeetingTechnical}, Origin: "Test.",
			},
		},
	}
	if err := st.CompleteInterviewQuestionRun(ctx, run, result, domain.Usage{PromptTokens: 10, CompletionTokens: 20, CostUSD: 0.01}, "test/model"); err != nil {
		t.Fatal(err)
	}
	state, _ = st.GetInterviewQuestionState(ctx, app.ID)
	if !state.HasGenerated || state.Stale || state.Busy || len(state.Questions) != 1 {
		t.Fatalf("state after completion = %+v", state)
	}
	question := state.Questions[0]
	if question.Status != domain.QuestionPlanned || len(question.MeetingKinds) != 1 || question.MeetingKinds[0] != domain.MeetingTechnical {
		t.Fatalf("question = %+v", question)
	}
	if state.LatestRun.PromptTokens != 10 || state.LatestRun.CompletionTokens != 20 || state.LatestRun.CostUSD != 0.01 || state.LatestRun.Model != "test/model" {
		t.Fatalf("run usage = %+v", state.LatestRun)
	}

	if err := st.AskInterviewQuestion(ctx, app.ID, question.ID, "They use a quarterly roadmap."); err != nil {
		t.Fatal(err)
	}
	state, _ = st.GetInterviewQuestionState(ctx, app.ID)
	if !state.Stale || state.Busy || state.Questions[0].Status != domain.QuestionAsked || state.Questions[0].Answer == "" {
		t.Fatalf("state after answer = %+v", state)
	}
	if state.ContextVersion != 3 {
		t.Fatalf("context version = %d", state.ContextVersion)
	}

	runID, err := st.QueueManualInterviewQuestionRun(ctx, app.ID)
	if err != nil {
		t.Fatal(err)
	}
	run, ok, err = st.ClaimQueuedInterviewQuestionRun(ctx)
	if err != nil || !ok || run.ID != runID || run.Trigger != domain.QuestionTriggerManual || run.ContextVersion != 3 {
		t.Fatalf("manual claim = %+v, %t, %v", run, ok, err)
	}
	second := domain.InterviewQuestionResult{
		NewQuestions: []domain.InterviewQuestionCandidate{
			{
				Text: "How does the team decide what to build next?", Why: "Duplicate wording is rejected.",
				Audience: domain.QuestionHiringManager, MeetingKinds: []string{domain.MeetingTechnical},
				Origin: "Duplicate test.",
			},
			{
				Text: "How often does the roadmap change mid-quarter?", Why: "Follows up on the saved answer.",
				Audience: domain.QuestionHiringManager, MeetingKinds: []string{domain.MeetingTechnical},
				Origin: "Saved answer mentioned a quarterly roadmap.",
			},
		},
		Superseded: []domain.InterviewQuestionSupersede{
			{ID: question.ID, Reason: "Already asked."},
		},
	}
	if err := st.CompleteInterviewQuestionRun(ctx, run, second, domain.Usage{}, "test/model"); err != nil {
		t.Fatal(err)
	}
	state, _ = st.GetInterviewQuestionState(ctx, app.ID)
	if len(state.Questions) != 2 || state.Stale || state.Questions[0].Status != domain.QuestionAsked || state.Questions[0].Answer == "" {
		t.Fatalf("state after follow-up = %+v", state)
	}
	if state.Questions[0].SupersedeReason != "" || state.Questions[1].Status != domain.QuestionPlanned {
		t.Fatalf("asked question was superseded or duplicate added: %+v", state.Questions)
	}

	// A planned question can be dismissed and restored. A later run may supersede it.
	planned := state.Questions[1]
	if err := st.DismissInterviewQuestion(ctx, app.ID, planned.ID); err != nil {
		t.Fatal(err)
	}
	state, _ = st.GetInterviewQuestionState(ctx, app.ID)
	if state.Questions[1].Status != domain.QuestionDismissed {
		t.Fatalf("not dismissed: %+v", state.Questions[1])
	}
	if err := st.RestoreInterviewQuestion(ctx, app.ID, planned.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.QueueManualInterviewQuestionRun(ctx, app.ID); err != nil {
		t.Fatal(err)
	}
	run, _, _ = st.ClaimQueuedInterviewQuestionRun(ctx)
	if err := st.CompleteInterviewQuestionRun(ctx, run, domain.InterviewQuestionResult{
		Superseded: []domain.InterviewQuestionSupersede{{ID: planned.ID, Reason: "The role closed."}},
	}, domain.Usage{}, "test/model"); err != nil {
		t.Fatal(err)
	}
	state, _ = st.GetInterviewQuestionState(ctx, app.ID)
	if len(state.Questions) != 2 || state.Questions[1].Status != domain.QuestionSuperseded || state.Questions[1].SupersedeReason == "" {
		t.Fatalf("planned question superseded = %+v", state.Questions)
	}
	if err := st.RestoreInterviewQuestion(ctx, app.ID, planned.ID); err != nil {
		t.Fatal(err)
	}

	// A failed manual run preserves every question and surfaces the error.
	if _, err := st.QueueManualInterviewQuestionRun(ctx, app.ID); err != nil {
		t.Fatal(err)
	}
	run, _, _ = st.ClaimQueuedInterviewQuestionRun(ctx)
	if err := st.FailInterviewQuestionRun(ctx, run.ID, "upstream down"); err != nil {
		t.Fatal(err)
	}
	state, _ = st.GetInterviewQuestionState(ctx, app.ID)
	if len(state.Questions) != 2 || state.LatestRun.Status != domain.QuestionRunError || state.LatestRun.Error != "upstream down" || state.Busy {
		t.Fatalf("state after failure = %+v", state)
	}
}

func TestClosedApplicationDoesNotAutoGenerate(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	src := testSource(t, st)
	posting := testPosting(t, st, src, "closed-questions")
	app := testApplication(t, st, posting)
	if err := st.MoveApplication(ctx, app.ID, domain.StageClosed); err != nil {
		t.Fatal(err)
	}
	before, _ := st.GetInterviewQuestionState(ctx, app.ID)
	if _, err := st.AddNote(ctx, app.ID, "Rejected after screening."); err != nil {
		t.Fatal(err)
	}
	after, _ := st.GetInterviewQuestionState(ctx, app.ID)
	if after.ContextVersion != before.ContextVersion+1 {
		t.Fatalf("context version did not advance: %+v", after)
	}
	if after.LatestRun.Status == domain.QuestionRunQueued || after.Busy {
		t.Fatalf("closed application queued a run: %+v", after)
	}
}

func TestMeetingContentChangeQueuesQuestions(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	src := testSource(t, st)
	posting := testPosting(t, st, src, "meeting-questions")
	app := testApplication(t, st, posting)
	meeting, err := st.AddMeeting(ctx, app.ID, domain.MeetingInput{
		Kind: domain.MeetingScreening, StartsAt: time.Now(), Notes: "Recruiter screen.",
	})
	if err != nil {
		t.Fatal(err)
	}
	run, ok, err := st.ClaimQueuedInterviewQuestionRun(ctx)
	if err != nil || !ok || run.ContextVersion != 1 {
		t.Fatalf("meeting run = %+v, %t, %v", run, ok, err)
	}
	if err := st.CompleteInterviewQuestionRun(ctx, run, domain.InterviewQuestionResult{}, domain.Usage{}, "test/model"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateMeeting(ctx, meeting.ID, domain.MeetingInput{
		Kind: domain.MeetingScreening, StartsAt: meeting.StartsAt, Notes: "Recruiter screen.",
		Status: domain.MeetingCancelled,
	}); err != nil {
		t.Fatal(err)
	}
	state, _ := st.GetInterviewQuestionState(ctx, app.ID)
	if state.Busy || state.LatestRun.Status == domain.QuestionRunQueued {
		t.Fatalf("cancellation queued a run: %+v", state)
	}
	if !state.Stale {
		t.Fatalf("cancellation did not mark stale: %+v", state)
	}
}
