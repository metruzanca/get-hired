package main

import (
	"context"
	"fmt"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/metruzanca/cathedral"
	"github.com/metruzanca/cathedral/gothicest"
	"github.com/metruzanca/get-hired/internal/app"
	"github.com/metruzanca/get-hired/internal/browser"
	"github.com/metruzanca/get-hired/internal/pluginhost"
	"github.com/metruzanca/get-hired/internal/rating"
	"github.com/metruzanca/get-hired/internal/store"
	"github.com/metruzanca/gothic"
)

func TestRecruitersAndManualPostingUI(t *testing.T) {
	if _, err := exec.LookPath("google-chrome"); err != nil {
		t.Skip("google-chrome is not installed")
	}
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SaveSettings(context.Background(), store.Settings{
		OpenRouterKey: "test-key", OpenRouterModel: "test/model",
		ResumeJSON: `{"basics":{"name":"Ada"}}`,
	}); err != nil {
		t.Fatal(err)
	}
	reg := pluginhost.Load(t.TempDir(), http.DefaultClient, pluginhost.NewCooldown())
	defer reg.Close()
	worker := rating.New(st, func(context.Context) (store.Settings, error) {
		return st.LoadSettings(context.Background())
	}, 1)
	application := app.New(st, reg, worker, "")
	defer application.CloseApplications()

	server := cathedral.NewServer()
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
	if err := ui.Click(`button:has-text("Paste job for this recruiter")`); err != nil {
		t.Fatal(err)
	}
	paste := `textarea[placeholder^="Paste the whole job post"]`
	if err := ui.WaitForSelector(paste, 30000); err != nil {
		t.Fatal(err)
	}
	if err := page.Fill(paste, "Acme is hiring a Staff Engineer. Remote."); err != nil {
		t.Fatal(err)
	}
	if err := ui.Click(`button.btn.primary:has-text("Create posting")`); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector(`text=AI is filling in the fields.`, 30000); err != nil {
		t.Fatal(err)
	}

	backlog, err := st.ListPostings(context.Background(), 100)
	if err != nil {
		t.Fatal(err)
	}
	var postingID int64
	for _, posting := range backlog {
		if posting.RecruiterID == 0 {
			continue
		}
		postingID = posting.ID
		if posting.RecruiterName != "Jane Doe" || !posting.TitlePlaceholder || !strings.HasPrefix(posting.Title, "Pasted posting - ") {
			t.Fatalf("posting recruiter = %+v", posting)
		}
	}
	if postingID == 0 {
		t.Fatal("pasted posting was not created")
	}
	if _, err := page.Goto(ts.URL + fmt.Sprintf("/postings/%d", postingID)); err != nil {
		t.Fatal(err)
	}
	if err := ui.Click(`button:has-text("Edit")`); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector(`label:has-text("Recruiter") button:has-text("None")`, 30000); err != nil {
		t.Fatal(err)
	}
	if err := ui.Click(`label:has-text("Recruiter") button:has-text("None")`); err != nil {
		t.Fatal(err)
	}
	if err := ui.Click(`button:has-text("Save posting")`); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector(`text=Posting saved.`, 30000); err != nil {
		t.Fatal(err)
	}
	posting, err := st.GetPosting(context.Background(), postingID)
	if err != nil {
		t.Fatal(err)
	}
	if posting.RecruiterID != 0 {
		t.Fatalf("recruiter was not cleared: %+v", posting)
	}
}
