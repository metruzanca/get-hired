package main

import (
	"context"
	"net/http"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/metruzanca/get-hired/internal/app"
	"github.com/metruzanca/get-hired/internal/browser"
	"github.com/metruzanca/get-hired/internal/domain"
	"github.com/metruzanca/get-hired/internal/pluginhost"
	"github.com/metruzanca/get-hired/internal/rating"
	"github.com/metruzanca/get-hired/internal/store"
	"github.com/metruzanca/gothic"
	"github.com/metruzanca/gothic/gothicest"
)

func TestRecruitersAndManualLeadUI(t *testing.T) {
	if _, err := exec.LookPath("google-chrome"); err != nil {
		t.Skip("google-chrome is not installed")
	}
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	reg := pluginhost.Load(t.TempDir(), http.DefaultClient, pluginhost.NewCooldown())
	defer reg.Close()
	worker := rating.New(st, func(context.Context) (store.Settings, error) {
		return st.LoadSettings(context.Background())
	}, 1)
	application := app.New(st, reg, worker, "")
	defer application.CloseApplications()

	server := gothic.NewServer()
	RegisterProcedures(server, procedures{app: application})
	server.MountApp("/", gothic.NewAppFunc(func(r *http.Request) Model {
		return NewModel(application, r.URL.Path)
	}))
	ts := gothicest.NewTestServer(t, server)

	ui, err := browser.Launch(context.Background(), browser.Options{
		Headless:   true,
		ProfileDir: filepath.Join(t.TempDir(), "ui"),
		Timeout:    20 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ui.Close()
	page := ui.Page()
	if _, err := page.Goto(ts.URL + "/recruiters"); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector(`button:has-text("Add recruiter")`, 30000); err != nil {
		t.Fatal(err)
	}
	if err := ui.Click(`button:has-text("Add recruiter")`); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector(`input[placeholder="Jane Doe"]`, 30000); err != nil {
		t.Fatal(err)
	}
	if err := page.Fill(`input[placeholder="Jane Doe"]`, "Jane Doe"); err != nil {
		t.Fatal(err)
	}
	if err := page.Fill(`input[placeholder="Acme Staffing"]`, "Acme Staffing"); err != nil {
		t.Fatal(err)
	}
	if err := page.Fill(`input[placeholder="jane@example.com"]`, "jane@example.com"); err != nil {
		t.Fatal(err)
	}
	if err := ui.Click(`button.btn.primary:has-text("Add recruiter")`); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector(`text=Recruiter detail`, 30000); err != nil {
		t.Fatal(err)
	}
	if err := ui.Click(`button:has-text("New lead from this recruiter")`); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector(`input[placeholder="Staff Backend Engineer"]`, 30000); err != nil {
		t.Fatal(err)
	}
	if err := page.Fill(`input[placeholder="Staff Backend Engineer"]`, "Staff Engineer"); err != nil {
		t.Fatal(err)
	}
	if err := page.Fill(`input[placeholder="Acme"]`, "Acme"); err != nil {
		t.Fatal(err)
	}
	if err := page.Fill(`input[placeholder="Backend Engineer"]`, "Staff Engineer"); err != nil {
		t.Fatal(err)
	}
	if err := ui.Click(`button.btn.primary:has-text("Add lead")`); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector(`text=Lead added.`, 30000); err != nil {
		t.Fatal(err)
	}

	backlog, err := st.ListBacklog(context.Background(), 100)
	if err != nil {
		t.Fatal(err)
	}
	var leadID int64
	for _, lead := range backlog {
		if lead.Title != "Staff Engineer" {
			continue
		}
		leadID = lead.ID
		if lead.RecruiterName != "Jane Doe" || lead.RecruiterID == 0 {
			t.Fatalf("lead recruiter = %+v", lead)
		}
		if lead.Stage != domain.StageLead || lead.Priority != domain.PriorityBacklog || !lead.PriorityLocked {
			t.Fatalf("lead = %+v", lead)
		}
	}
	if leadID == 0 {
		t.Fatal("manual lead was not created")
	}

	if err := ui.Click(`button:has-text("None")`); err != nil {
		t.Fatal(err)
	}
	if err := ui.Click(`button:has-text("Save recruiter")`); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector(`text=No recruiter assigned.`, 30000); err != nil {
		t.Fatal(err)
	}
	lead, err := st.GetLead(context.Background(), leadID)
	if err != nil {
		t.Fatal(err)
	}
	if lead.RecruiterID != 0 {
		t.Fatalf("recruiter was not cleared: %+v", lead)
	}
}
