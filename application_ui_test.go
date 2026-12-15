package main

import (
	"context"
	"fmt"
	"net/http"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/metruzanca/cathedral"
	"github.com/metruzanca/cathedral/gothicest"
	"github.com/metruzanca/get-hired/internal/app"
	"github.com/metruzanca/get-hired/internal/browser"
	"github.com/metruzanca/get-hired/internal/domain"
	"github.com/metruzanca/get-hired/internal/pluginhost"
	"github.com/metruzanca/get-hired/internal/rating"
	"github.com/metruzanca/get-hired/internal/store"
	"github.com/metruzanca/gothic"
)

func TestApplicationPageMeetingsAndNotes(t *testing.T) {
	if _, err := exec.LookPath("google-chrome"); err != nil {
		t.Skip("google-chrome is not installed")
	}
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	reg := pluginhost.Load(t.TempDir(), http.DefaultClient, pluginhost.NewCooldown())
	defer reg.Close()
	worker := rating.New(st, func(context.Context) (store.Settings, error) {
		return st.LoadSettings(context.Background())
	}, 1)
	application := app.New(st, reg, worker, "")
	defer application.CloseApplications()

	src, err := st.AddSource(ctx, "test", "https://example.com/jobs", "Example")
	if err != nil {
		t.Fatal(err)
	}
	upserted, err := st.UpsertPostings(ctx, src.ID, []domain.PostingInput{{
		ExternalID: "1",
		Title:      "Acme | Backend Engineer",
		Company:    "Acme",
		Role:       "Backend Engineer",
	}})
	if err != nil {
		t.Fatal(err)
	}
	appRecord, _, err := st.EnsureApplication(ctx, upserted.NewIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := st.MoveApplication(ctx, appRecord.ID, domain.StageApplied); err != nil {
		t.Fatal(err)
	}

	server := cathedral.NewServer()
	RegisterProcedures(server, procedures{app: application})
	server.MountApp("/", gothic.NewAppFunc(func(r *http.Request) Model {
		return NewModel(application, r.URL.Path)
	}))
	ts := gothicest.NewTestServer(t, server)

	ui, err := browser.Launch(ctx, browser.Options{
		Headless:   true,
		ProfileDir: filepath.Join(t.TempDir(), "ui"),
		Timeout:    20 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ui.Close()
	page := ui.Page()
	if _, err := page.Goto(ts.URL + fmt.Sprintf("/applications/%d", appRecord.ID)); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector(`button:has-text("Schedule a meeting")`, 30000); err != nil {
		t.Fatal(err)
	}
	if err := ui.Click(`button:has-text("Schedule a meeting")`); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector(`input[type="datetime-local"]`, 30000); err != nil {
		t.Fatal(err)
	}
	if err := page.Fill(`input[type="datetime-local"]`, "2030-01-02T10:00"); err != nil {
		t.Fatal(err)
	}
	if err := page.Fill(`input[placeholder="Jane Doe, Hiring Manager"]`, "Hiring manager"); err != nil {
		t.Fatal(err)
	}
	if err := page.Fill(`textarea[placeholder="What to prepare, who to ask for, how it went."]`, "Prepare system design."); err != nil {
		t.Fatal(err)
	}
	if err := ui.Click(`button:has-text("Schedule meeting")`); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector(`text=Prepare system design.`, 30000); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetApplication(ctx, appRecord.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Stage != domain.StageInterviewing {
		t.Fatalf("stage = %q", got.Stage)
	}

	if err := page.Fill(`textarea[placeholder="What happened, what to prepare, what they said."]`, "Recruiter called."); err != nil {
		t.Fatal(err)
	}
	if err := ui.Click(`button:has-text("Add note")`); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector(`text=Recruiter called.`, 30000); err != nil {
		t.Fatal(err)
	}
	detail, err := st.GetApplicationDetail(ctx, appRecord.ID)
	if err != nil {
		t.Fatal(err)
	}
	foundNote := false
	foundMeeting := false
	for _, event := range detail.Events {
		if event.Kind == domain.EventNote && event.Body == "Recruiter called." {
			foundNote = true
		}
	}
	for _, meeting := range detail.Meetings {
		if meeting.Notes == "Prepare system design." {
			foundMeeting = true
		}
	}
	if !foundNote || !foundMeeting {
		t.Fatalf("note=%t meeting=%t", foundNote, foundMeeting)
	}
}
