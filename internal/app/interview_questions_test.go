package app

import (
	"context"
	"testing"
	"time"

	"github.com/metruzanca/get-hired/internal/domain"
	"github.com/metruzanca/get-hired/internal/store"
)

func TestApplicationViewBuildsQuestionPanelAndMeetingMatches(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	src, err := st.AddSource(ctx, "test", "https://example.com/jobs", "Example")
	if err != nil {
		t.Fatal(err)
	}
	res, err := st.UpsertPostings(ctx, src.ID, []domain.PostingInput{{
		ExternalID: "view-questions", Title: "Acme | Backend Engineer",
		Company: "Acme", Role: "Backend Engineer", Body: "Build Go services.",
	}})
	if err != nil {
		t.Fatal(err)
	}
	posting, err := st.GetPosting(ctx, res.NewIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	record, _, err := st.EnsureApplication(ctx, posting.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.QueueManualInterviewQuestionRun(ctx, record.ID); err != nil {
		t.Fatal(err)
	}
	run, _, err := st.ClaimQueuedInterviewQuestionRun(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CompleteInterviewQuestionRun(ctx, run, domain.InterviewQuestionResult{
		NewQuestions: []domain.InterviewQuestionCandidate{
			{
				Text: "How does the team plan its roadmap?", Why: "Shows interest in ownership.",
				Audience: domain.QuestionHiringManager, MeetingKinds: []string{domain.MeetingTechnical},
				Origin: "The posting mentions quarterly planning.",
			},
			{
				Text: "What does success look like after six months?", Why: "Clarifies expectations.",
				Audience: domain.QuestionHiringManager, MeetingKinds: []string{domain.MeetingOnsite},
				Origin: "The role is new.",
			},
		},
	}, domain.Usage{}, "test/model"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddMeeting(ctx, record.ID, domain.MeetingInput{
		Kind: domain.MeetingTechnical, StartsAt: time.Now().Add(48 * time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	application := New(st, nil, nil, "")
	detail, err := application.GetApplication(ctx, record.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.QuestionCount != 2 || detail.QuestionPlanned != 2 || detail.QuestionAsked != 0 {
		t.Fatalf("question counts = %+v", detail)
	}
	if !detail.QuestionBusy || detail.QuestionActionLabel != "Generate new questions" || detail.QuestionCanGenerate {
		t.Fatalf("question state = busy %t label %q can %t", detail.QuestionBusy, detail.QuestionActionLabel, detail.QuestionCanGenerate)
	}
	if len(detail.Questions) != 2 || detail.Questions[0].AudienceLabel == "" || detail.Questions[0].MeetingKindsLabel == "" {
		t.Fatalf("question views = %+v", detail.Questions)
	}
	if len(detail.UpcomingMeetings) != 1 {
		t.Fatalf("upcoming meetings = %+v", detail.UpcomingMeetings)
	}
	meeting := detail.UpcomingMeetings[0]
	if !meeting.HasQuestions || len(meeting.Questions) != 1 || meeting.Questions[0].Text != "How does the team plan its roadmap?" {
		t.Fatalf("meeting questions = %+v", meeting.Questions)
	}
}
