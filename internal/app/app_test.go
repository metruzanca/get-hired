package app

import (
	"context"
	"net/http"
	"testing"

	"github.com/metruzanca/get-hired/internal/domain"
	"github.com/metruzanca/get-hired/internal/pluginhost"
	"github.com/metruzanca/get-hired/internal/rating"
	"github.com/metruzanca/get-hired/internal/store"
)

func testApp(t *testing.T) (*App, *store.Store) {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	reg := pluginhost.Load(t.TempDir(), http.DefaultClient, pluginhost.NewCooldown())
	t.Cleanup(reg.Close)
	w := rating.New(st, func(context.Context) (store.Settings, error) {
		return st.LoadSettings(context.Background())
	}, 1)
	return New(st, reg, w, ""), st
}

func TestSnapshotAndMove(t *testing.T) {
	a, st := testApp(t)
	ctx := context.Background()
	src, err := st.AddSource(ctx, "test", "https://example.com/jobs", "Example")
	if err != nil {
		t.Fatal(err)
	}
	res, err := st.UpsertLeads(ctx, src.ID, []domain.LeadInput{{
		ExternalID: "1",
		Title:      "Acme | Backend Engineer",
		Company:    "Acme",
		Role:       "Backend Engineer",
		Body:       "Go and Postgres.",
	}})
	if err != nil {
		t.Fatal(err)
	}
	snap, err := a.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Stats.Total != 1 || snap.Stats.Backlog != 1 || snap.Stats.Active != 0 {
		t.Fatalf("stats = %+v", snap.Stats)
	}
	if len(snap.Backlog) != 1 || snap.Backlog[0].Company != "Acme" {
		t.Fatalf("backlog = %+v", snap.Backlog)
	}
	if len(snap.Board) != 6 {
		t.Fatalf("columns = %d", len(snap.Board))
	}

	leadID := res.NewIDs[0]
	if err := a.MoveLead(ctx, leadID, domain.StageShortlist); err != nil {
		t.Fatal(err)
	}
	snap, err = a.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Stats.Active != 1 || snap.Stats.Backlog != 0 {
		t.Fatalf("stats after move = %+v", snap.Stats)
	}
	if snap.Board[1].Count != 1 {
		t.Fatalf("shortlist count = %d", snap.Board[1].Count)
	}
	detail, err := a.GetLead(ctx, leadID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Stage != domain.StageShortlist || detail.DisplayTitle != "Backend Engineer" {
		t.Fatalf("detail = %+v", detail)
	}
}

func TestSaveSettingsValidatesResume(t *testing.T) {
	a, st := testApp(t)
	ctx := context.Background()
	err := a.SaveSettings(ctx, SettingsInput{
		Model:       "test/model",
		Threshold:   "70",
		AutoPromote: true,
		ResumeJSON:  `{"basics":{}}`,
	})
	if err == nil {
		t.Fatal("expected an invalid resume error")
	}
	if err := a.SaveSettings(ctx, SettingsInput{
		APIKey:      "key",
		Model:       "test/model",
		Threshold:   "70",
		AutoPromote: false,
		ResumeJSON:  `{"basics":{"name":"Ada"},"work":[{"name":"Acme"}]}`,
		Preferences: "Remote",
	}); err != nil {
		t.Fatal(err)
	}
	got, err := st.LoadSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Threshold != 70 || got.AutoPromote || got.OpenRouterKey != "key" || got.Preferences != "Remote" {
		t.Fatalf("settings = %+v", got)
	}
}

func TestAddSourceRejectsUnknownPlugin(t *testing.T) {
	a, _ := testApp(t)
	err := a.AddSource(context.Background(), SourceInput{
		Plugin: "missing",
		URL:    "https://example.com",
	})
	if err == nil {
		t.Fatal("expected an error")
	}
}

func TestSyncAllWithoutSources(t *testing.T) {
	a, _ := testApp(t)
	summary := a.SyncAll(context.Background())
	if len(summary.Errors) != 0 {
		t.Fatalf("errors = %#v", summary.Errors)
	}
	if summary.Message != "No enabled sources to sync." {
		t.Fatalf("message = %q", summary.Message)
	}
}

func TestSyncAllReportsMissingPlugin(t *testing.T) {
	a, st := testApp(t)
	ctx := context.Background()
	if _, err := st.AddSource(ctx, "missing", "https://example.com", "Missing"); err != nil {
		t.Fatal(err)
	}
	summary := a.SyncAll(ctx)
	if len(summary.Errors) != 1 {
		t.Fatalf("errors = %#v", summary.Errors)
	}
}
