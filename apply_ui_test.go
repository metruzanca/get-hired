package main

import (
	"context"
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
	"github.com/metruzanca/get-hired/internal/domain"
	"github.com/metruzanca/get-hired/internal/pluginhost"
	"github.com/metruzanca/get-hired/internal/rating"
	"github.com/metruzanca/get-hired/internal/store"
	"github.com/metruzanca/gothic"
	playwright "github.com/mxschmitt/playwright-go"
)

func TestApplyDrawerEndToEnd(t *testing.T) {
	if _, err := exec.LookPath("google-chrome"); err != nil {
		t.Skip("google-chrome is not installed")
	}
	t.Setenv("GH_APPLY_HEADLESS", "1")
	t.Setenv("GH_BROWSER_DATA_DIR", t.TempDir())

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/submit" {
			fmt.Fprint(w, `<html><body><h1>Application submitted</h1></body></html>`)
			return
		}
		fmt.Fprint(w, `<html><body>
			<form method="POST" action="/submit">
				<label for="first_name">First Name*</label><input id="first_name" name="first_name" required>
				<label for="email">Email*</label><input id="email" name="email" type="email" required>
				<label for="source">How did you hear?*</label><select id="source" name="source" required>
					<option value="">Choose</option>
					<option value="jobboard">Job board</option>
					<option value="linkedin">LinkedIn</option>
				</select>
				<label for="question_1">Why this role?*</label><textarea id="question_1" name="question_1" required></textarea>
				<label for="resume">Resume*</label><input id="resume" name="resume" type="file" required>
				<button type="submit">Submit application</button>
			</form>
		</body></html>`)
	})
	formServer := httptest.NewServer(mux)
	defer formServer.Close()

	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	if err := st.SaveSettings(ctx, store.Settings{
		OpenRouterModel: "fake",
		Threshold:       65,
		AutoAdd:         true,
		ResumeJSON:      `{"basics":{"name":"Ada Lovelace","email":"ada@example.com"}}`,
	}); err != nil {
		t.Fatal(err)
	}
	src, err := st.AddSource(ctx, "test", "https://example.com/jobs", "Example")
	if err != nil {
		t.Fatal(err)
	}
	upserted, err := st.UpsertPostings(ctx, src.ID, []domain.PostingInput{{
		ExternalID: "1",
		Title:      "Acme | Engineer",
		Company:    "Acme",
		Role:       "Engineer",
	}})
	if err != nil {
		t.Fatal(err)
	}
	postingID := upserted.NewIDs[0]
	if err := st.CompleteATSCheck(ctx, postingID, domain.ATSPosting{
		Provider: domain.ATSGreenhouse,
		JobID:    "1",
		URL:      formServer.URL,
		ApplyURL: formServer.URL,
		Status:   domain.ATSOpen,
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
	page.On("pageerror", func(err error) { fmt.Println("PAGEERROR", err.Error()) })
	if _, err := page.Goto(ts.URL + "/postings"); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector("a.backlog-title", 30000); err != nil {
		t.Fatal(err)
	}
	if err := ui.Click("a.backlog-title"); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector(`button:has-text("Start application")`, 30000); err != nil {
		t.Fatal(err)
	}
	if err := ui.Click(`button:has-text("Start application")`); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector(`h2:has-text("Apply to")`, 30000); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector("input[type=email]", 30000); err != nil {
		t.Fatal(err)
	}
	email, err := page.InputValue("input[type=email]")
	if err != nil {
		t.Fatal(err)
	}
	if email != "ada@example.com" {
		t.Fatalf("email = %q", email)
	}
	sourceValues := []string{"jobboard"}
	if _, err := page.SelectOption("select", playwright.SelectOptionValues{Values: &sourceValues}); err != nil {
		t.Fatal(err)
	}
	if err := page.Fill("textarea", "Because the mission matters."); err != nil {
		t.Fatal(err)
	}
	if err := ui.Click(`button:has-text("Save answers and check")`); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector(`button:has-text("Submit application")`, 30000); err != nil {
		t.Fatal(err)
	}
	if err := ui.Click(`button:has-text("Submit application")`); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector(`text=Application submitted`, 30000); err != nil {
		t.Fatal(err)
	}
	app, ok, err := st.OpenApplicationForPosting(ctx, postingID)
	if err != nil || !ok {
		t.Fatalf("application = %+v ok=%t err=%v", app, ok, err)
	}
	if app.Stage != domain.StageApplied {
		t.Fatalf("stage = %q", app.Stage)
	}
}
