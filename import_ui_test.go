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

func TestImportMessageAndEditPostingUI(t *testing.T) {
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

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		payload := `{"is_job_post":true,"reason":"specific role","recruiter":{"name":"Stephanie Blaszkowiak","agency":"Blackhawk Talent","email":"stephanie@blackhawktalent.com","phone":"912-406-2874","url":"https://www.blackhawktalent.com","notes":"CEO"},"posting":{"title":"Founding Engineer","company":"","role":"Founding Engineer","location":"","workplace":"unknown","salary":"$175K-$250K + Equity","url":""}}`
		encoded, _ := json.Marshal(payload)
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

	if _, err := page.Goto(ts.URL + "/postings"); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector(`button:has-text("Paste message")`, 30000); err != nil {
		t.Fatal(err)
	}
	if err := ui.Click(`button:has-text("Paste message")`); err != nil {
		t.Fatal(err)
	}
	textarea := `textarea[placeholder="Paste the whole message, including the signature."]`
	if err := ui.WaitForSelector(textarea, 30000); err != nil {
		t.Fatal(err)
	}
	if err := page.Fill(textarea, "Hi Sam, I have a Founding Engineer role. Best, Stephanie"); err != nil {
		t.Fatal(err)
	}
	if err := ui.Click(`button.btn.primary:has-text("Import message")`); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector(`h1:has-text("Founding Engineer")`, 30000); err != nil {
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
	if posting.Company != "" || posting.CompanyID != 0 {
		t.Fatalf("unknown company was stored: %+v", posting)
	}
	if posting.RecruiterName != "Stephanie Blaszkowiak" {
		t.Fatalf("recruiter = %+v", posting)
	}

	if err := ui.Click(`button:has-text("Edit")`); err != nil {
		t.Fatal(err)
	}
	companyInput := `input[placeholder="Leave empty when the company is unknown"]`
	if err := ui.WaitForSelector(companyInput, 30000); err != nil {
		t.Fatal(err)
	}
	if err := page.Fill(companyInput, "Acme"); err != nil {
		t.Fatal(err)
	}
	bodyInput := `textarea[placeholder="Paste the job description or add notes."]`
	if err := page.Fill(bodyInput, "A filled-in description."); err != nil {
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
	if posting.Company != "Acme" || posting.CompanyID == 0 {
		t.Fatalf("company was not saved: %+v", posting)
	}
	if posting.Body != "A filled-in description." {
		t.Fatalf("body = %q", posting.Body)
	}
}
