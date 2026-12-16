package questions

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/metruzanca/get-hired/internal/domain"
	"github.com/metruzanca/get-hired/internal/openrouter"
	"github.com/metruzanca/get-hired/internal/store"
)

type fakeGenerator struct {
	input  openrouter.QuestionInput
	result openrouter.QuestionResult
	err    error
}

func (f *fakeGenerator) GenerateInterviewQuestions(_ context.Context, in openrouter.QuestionInput) (openrouter.QuestionResult, error) {
	f.input = in
	return f.result, f.err
}

func TestWorkerGeneratesQuestionsAndKeepsThemOnFailure(t *testing.T) {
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
		ExternalID: "worker-questions", Title: "Acme | Backend Engineer",
		Company: "Acme", Role: "Backend Engineer", Body: "Build the platform in Go.",
	}})
	if err != nil {
		t.Fatal(err)
	}
	posting, err := st.GetPosting(ctx, res.NewIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	app, _, err := st.EnsureApplication(ctx, posting.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddNote(ctx, app.ID, "Recruiter said the team is growing."); err != nil {
		t.Fatal(err)
	}

	cfg := store.Settings{
		OpenRouterKey: "key", OpenRouterModel: "test/model",
		ResumeJSON: `{"basics":{"name":"Sam"}}`, MatchingNotes: "Side projects: homelab",
	}
	fake := &fakeGenerator{}
	w := New(st, func(context.Context) (store.Settings, error) { return cfg, nil })
	w.newGenerator = func(store.Settings) Generator { return fake }
	fake.result = openrouter.QuestionResult{
		Data: domain.InterviewQuestionResult{NewQuestions: []domain.InterviewQuestionCandidate{{
			Text: "How does the team decide what to build next?", Why: "Signals interest in ownership.",
			Audience: domain.QuestionHiringManager, MeetingKinds: []string{domain.MeetingTechnical},
			Origin: "Recruiter said the team is growing.",
		}}},
		Usage: domain.Usage{PromptTokens: 11, CompletionTokens: 22, CostUSD: 0.02},
	}
	more, err := w.processOne(ctx)
	if err != nil || !more {
		t.Fatalf("processOne = %t, %v", more, err)
	}
	if fake.input.ResumeJSON == "" || fake.input.Dossier.Application.Posting.Body != "Build the platform in Go." {
		t.Fatalf("generator input = %+v", fake.input)
	}
	if len(fake.input.Dossier.Questions) != 0 {
		t.Fatalf("first run saw existing questions: %+v", fake.input.Dossier.Questions)
	}
	state, err := st.GetInterviewQuestionState(ctx, app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Questions) != 1 || state.LatestRun.Status != domain.QuestionRunDone || state.LatestRun.CostUSD != 0.02 {
		t.Fatalf("state = %+v", state)
	}

	if _, err := st.AddNote(ctx, app.ID, "Recruiter mentioned on-call rotation."); err != nil {
		t.Fatal(err)
	}
	fake.result = openrouter.QuestionResult{}
	fake.err = errors.New("upstream down")
	if _, err := w.processOne(ctx); err == nil {
		t.Fatal("expected generation failure")
	}
	state, _ = st.GetInterviewQuestionState(ctx, app.ID)
	if len(state.Questions) != 1 || state.LatestRun.Status != domain.QuestionRunError || !strings.Contains(state.LatestRun.Error, "upstream down") {
		t.Fatalf("state after failure = %+v", state)
	}
}
