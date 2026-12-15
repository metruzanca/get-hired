package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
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

func TestPastePostingFillsFieldsAndEdits(t *testing.T) {
	if _, err := exec.LookPath("google-chrome"); err != nil {
		t.Skip("google-chrome is not installed")
	}
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	if err := st.SaveSettings(ctx, store.Settings{
		OpenRouterKey: "test-key", OpenRouterModel: "test/model",
		Threshold: 65, AutoAdd: true,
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
	worker.Start(ctx)
	defer worker.Stop()

	ratingJSON := `{
		"is_job_posting": true,
		"score": 84,
		"verdict": "strong_match",
		"summary": "Strong backend fit.",
		"extracted": {
			"company": "Acme",
			"role": "Senior Backend Engineer",
			"location": "Remote - US",
			"workplace": "remote",
			"salary": "$180k",
			"url": "https://jobs.ashbyhq.com/acme/one",
			"seniority": "senior",
			"tech_stack": ["Go", "Postgres"],
			"visa": "unknown"
		},
		"strengths": ["Go and Postgres"],
		"gaps": [],
		"red_flags": []
	}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		encoded, _ := json.Marshal(ratingJSON)
		_, _ = fmt.Fprintf(w, `{"choices":[{"message":{"content":%s}}]}`, encoded)
	}))
	defer srv.Close()
	t.Setenv("GH_OPENROUTER_BASE_URL", srv.URL)

	server := cathedral.NewServer()
	RegisterProcedures(server, procedures{app: application})
	server.Asset("/style.css", styleCSS)
	server.MountApp("/", gothic.NewAppFunc(func(r *http.Request) Model {
		return NewModel(application, r.URL.Path)
	}), gothic.WithDocument(gothic.Document{Styles: []string{"/style.css"}}))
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

	if _, err := page.Goto(ts.URL + "/postings"); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector(`button:has-text("Paste job")`, 30000); err != nil {
		t.Fatal(err)
	}
	if err := ui.Click(`button:has-text("Paste job")`); err != nil {
		t.Fatal(err)
	}
	paste := `textarea[placeholder^="Paste the whole job post"]`
	if err := ui.WaitForSelector(paste, 30000); err != nil {
		t.Fatal(err)
	}
	if err := page.Fill(paste, "Acme is hiring a Senior Backend Engineer. Remote - US. $180k. Apply at https://jobs.ashbyhq.com/acme/one"); err != nil {
		t.Fatal(err)
	}
	if err := ui.Click(`button.btn.primary:has-text("Create posting")`); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector(`h1:has-text("Senior Backend Engineer")`, 30000); err != nil {
		t.Fatal(err)
	}

	postings, err := st.ListPostings(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(postings) != 1 {
		t.Fatalf("postings = %d", len(postings))
	}
	posting := postings[0]
	if posting.Title != "Acme - Senior Backend Engineer" {
		t.Fatalf("title = %q", posting.Title)
	}
	if posting.TitlePlaceholder || posting.Company != "Acme" || posting.Role != "Senior Backend Engineer" ||
		posting.Location != "Remote - US" || posting.Workplace != "remote" ||
		posting.Salary != "$180k" || posting.URL != "https://jobs.ashbyhq.com/acme/one" {
		t.Fatalf("posting fields = %+v", posting)
	}

	if err := ui.Click(`button:has-text("Edit")`); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector(`button.btn.primary:has-text("Save posting")`, 30000); err != nil {
		t.Fatal(err)
	}
	got, err := page.InputValue(`input[placeholder="Staff Backend Engineer"]`)
	if err != nil {
		t.Fatal(err)
	}
	if got != "Acme - Senior Backend Engineer" {
		t.Fatalf("edit title = %q", got)
	}
	got, err = page.InputValue(`input[placeholder="Leave empty when the company is unknown"]`)
	if err != nil {
		t.Fatal(err)
	}
	if got != "Acme" {
		t.Fatalf("edit company = %q", got)
	}
	if err := page.Fill(`input[placeholder="Leave empty when the company is unknown"]`, "Acme Labs"); err != nil {
		t.Fatal(err)
	}
	if err := ui.Click(`button.btn.primary:has-text("Save posting")`); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector(`text=Posting saved.`, 30000); err != nil {
		t.Fatal(err)
	}
	posting, err = st.GetPosting(ctx, posting.ID)
	if err != nil {
		t.Fatal(err)
	}
	if posting.Company != "Acme Labs" {
		t.Fatalf("edited company = %q", posting.Company)
	}
}
