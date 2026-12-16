package main

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/metruzanca/cathedral"
	"github.com/metruzanca/cathedral/gothicest"
	"github.com/metruzanca/get-hired/internal/app"
	"github.com/metruzanca/get-hired/internal/browser"
	"github.com/metruzanca/get-hired/internal/domain"
	"github.com/metruzanca/get-hired/internal/pluginhost"
	"github.com/metruzanca/get-hired/internal/store"
	"github.com/metruzanca/gothic"
)

func TestApplicationPageInterviewQuestions(t *testing.T) {
	requireChrome(t)
	ctx := context.Background()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	reg := pluginhost.Load(t.TempDir(), http.DefaultClient, pluginhost.NewCooldown())
	defer reg.Close()
	application := app.New(st, reg, nil, "")
	defer application.CloseApplications()

	src, err := st.AddSource(ctx, "test", "https://example.com/jobs", "Example")
	if err != nil {
		t.Fatal(err)
	}
	upserted, err := st.UpsertPostings(ctx, src.ID, []domain.PostingInput{{
		ExternalID: "questions-ui", Title: "Acme | Backend Engineer",
		Company: "Acme", Role: "Backend Engineer", Body: "Build Go services.",
	}})
	if err != nil {
		t.Fatal(err)
	}
	record, _, err := st.EnsureApplication(ctx, upserted.NewIDs[0])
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
		NewQuestions: []domain.InterviewQuestionCandidate{{
			Text: "How does the team plan its roadmap?", Why: "Shows interest in ownership.",
			Audience: domain.QuestionHiringManager, MeetingKinds: []string{domain.MeetingTechnical},
			Origin: "The posting mentions quarterly planning.",
		}},
	}, domain.Usage{}, "test/model"); err != nil {
		t.Fatal(err)
	}

	server := cathedral.NewServer()
	RegisterProcedures(server, procedures{app: application})
	server.MountApp("/", gothic.NewAppFunc(func(r *http.Request) Model {
		return NewModel(application, r.URL.Path)
	}))
	ts := gothicest.NewTestServer(t, server)
	ui, err := browser.Launch(ctx, browser.Options{
		Headless: true, ProfileDir: filepath.Join(t.TempDir(), "ui"), Timeout: 20 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ui.Close()
	page := ui.Page()
	if _, err := page.Goto(ts.URL + fmt.Sprintf("/applications/%d", record.ID)); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector(`text=How does the team plan its roadmap?`, 30000); err != nil {
		t.Fatal(err)
	}
	if err := ui.Click(`.question-card button:has-text("Mark asked")`); err != nil {
		t.Fatal(err)
	}
	if err := page.Fill(`.question-answer-form textarea`, "They use a quarterly roadmap."); err != nil {
		t.Fatal(err)
	}
	if err := ui.Click(`.question-answer-form button:has-text("Mark asked")`); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector(`text=They use a quarterly roadmap.`, 30000); err != nil {
		t.Fatal(err)
	}
	state, err := st.GetInterviewQuestionState(ctx, record.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Questions) != 1 || state.Questions[0].Status != domain.QuestionAsked || state.Questions[0].Answer != "They use a quarterly roadmap." {
		t.Fatalf("question after UI ask = %+v", state.Questions)
	}
}
