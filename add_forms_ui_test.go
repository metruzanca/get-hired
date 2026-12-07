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
	"github.com/metruzanca/get-hired/internal/pluginhost"
	"github.com/metruzanca/get-hired/internal/rating"
	"github.com/metruzanca/get-hired/internal/store"
	"github.com/metruzanca/gothic"
	"github.com/metruzanca/gothic/gothicest"
	playwright "github.com/mxschmitt/playwright-go"
)

func TestAddFormModalBackdrop(t *testing.T) {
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

	clickBackdrop := func() error {
		return page.Mouse().Click(12, 12)
	}
	waitClosed := func() error {
		_, err := page.WaitForSelector(`[role="dialog"]`, playwright.PageWaitForSelectorOptions{
			State: playwright.WaitForSelectorStateDetached,
		})
		return err
	}
	value := func(selector string) string {
		t.Helper()
		got, err := page.InputValue(selector)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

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
	if err := clickBackdrop(); err != nil {
		t.Fatal(err)
	}
	if err := waitClosed(); err != nil {
		t.Fatalf("clean recruiter modal did not close: %v", err)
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
	if err := clickBackdrop(); err != nil {
		t.Fatal(err)
	}
	if visible, err := page.IsVisible(`[role="dialog"]`); err != nil {
		t.Fatal(err)
	} else if !visible {
		t.Fatal("backdrop closed a dirty recruiter modal")
	}
	if got := value(`input[placeholder="Jane Doe"]`); got != "Jane Doe" {
		t.Fatalf("recruiter name = %q, want Jane Doe", got)
	}
	if err := ui.Click(`button.btn.ghost:has-text("Close")`); err != nil {
		t.Fatal(err)
	}
	if err := waitClosed(); err != nil {
		t.Fatal(err)
	}

	if _, err := page.Goto(ts.URL + "/postings"); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector(`button:has-text("New posting")`, 30000); err != nil {
		t.Fatal(err)
	}
	if err := ui.Click(`button:has-text("New posting")`); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector(`input[placeholder="Staff Backend Engineer"]`, 30000); err != nil {
		t.Fatal(err)
	}
	if err := page.Fill(`input[placeholder="Staff Backend Engineer"]`, "Staff Engineer"); err != nil {
		t.Fatal(err)
	}
	if err := clickBackdrop(); err != nil {
		t.Fatal(err)
	}
	if visible, err := page.IsVisible(`[role="dialog"]`); err != nil {
		t.Fatal(err)
	} else if !visible {
		t.Fatal("backdrop closed a dirty posting modal")
	}
	if got := value(`input[placeholder="Staff Backend Engineer"]`); got != "Staff Engineer" {
		t.Fatalf("posting title = %q, want Staff Engineer", got)
	}
	if err := ui.Click(`button.btn.ghost:has-text("Close")`); err != nil {
		t.Fatal(err)
	}
	if err := waitClosed(); err != nil {
		t.Fatal(err)
	}

	if _, err := page.Goto(ts.URL + "/companies"); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector(`button:has-text("Add company")`, 30000); err != nil {
		t.Fatal(err)
	}
	if err := ui.Click(`button:has-text("Add company")`); err != nil {
		t.Fatal(err)
	}
	if err := ui.WaitForSelector(`input[placeholder="Acme"]`, 30000); err != nil {
		t.Fatal(err)
	}
	if err := page.Fill(`input[placeholder="Acme"]`, "Acme"); err != nil {
		t.Fatal(err)
	}
	if err := clickBackdrop(); err != nil {
		t.Fatal(err)
	}
	if visible, err := page.IsVisible(`[role="dialog"]`); err != nil {
		t.Fatal(err)
	} else if !visible {
		t.Fatal("backdrop closed a dirty company modal")
	}
	if got := value(`input[placeholder="Acme"]`); got != "Acme" {
		t.Fatalf("company name = %q, want Acme", got)
	}
}
