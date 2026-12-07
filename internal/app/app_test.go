package app

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/metruzanca/get-hired/internal/ats"
	"github.com/metruzanca/get-hired/internal/domain"
	"github.com/metruzanca/get-hired/internal/pluginhost"
	"github.com/metruzanca/get-hired/internal/rating"
	"github.com/metruzanca/get-hired/internal/store"
	"github.com/metruzanca/get-hired/pluginapi"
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

func TestSyncDueSkipsFreshSources(t *testing.T) {
	a, st := testApp(t)
	ctx := context.Background()
	src, err := st.AddSource(ctx, "test", "https://example.com/jobs", "Example")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.MarkSourceSync(ctx, src.ID, "Example", "", time.Now()); err != nil {
		t.Fatal(err)
	}

	summary := a.SyncDue(ctx, time.Hour)
	if summary.Message != "No sources are due." {
		t.Fatalf("summary = %+v", summary)
	}
	summary = a.SyncDue(ctx, 0)
	if summary.Message != "Auto sync is off." {
		t.Fatalf("summary = %+v", summary)
	}
}

func TestSnapshotAndMove(t *testing.T) {
	a, st := testApp(t)
	ctx := context.Background()
	src, err := st.AddSource(ctx, "test", "https://example.com/jobs", "Example")
	if err != nil {
		t.Fatal(err)
	}
	res, err := st.UpsertPostings(ctx, src.ID, []domain.PostingInput{{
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

	postingID := res.NewIDs[0]
	if err := a.MovePosting(ctx, postingID, domain.StageShortlist); err != nil {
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
	detail, err := a.GetPosting(ctx, postingID)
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

func TestSaveSettingsRedditSession(t *testing.T) {
	a, st := testApp(t)
	ctx := context.Background()
	base := SettingsInput{
		Model:       "test/model",
		Threshold:   "70",
		ResumeJSON:  `{"basics":{"name":"Ada"}}`,
		Preferences: "Remote",
	}
	base.RedditSession = "session-one"
	if err := a.SaveSettings(ctx, base); err != nil {
		t.Fatal(err)
	}
	if got, err := st.PluginSetting(ctx, "reddit", "session"); err != nil || got != "session-one" {
		t.Fatalf("session = %q, %v", got, err)
	}

	// An empty input keeps the stored session.
	base.RedditSession = ""
	if err := a.SaveSettings(ctx, base); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.PluginSetting(ctx, "reddit", "session"); got != "session-one" {
		t.Fatalf("session after empty save = %q", got)
	}

	base.ClearRedditSession = true
	if err := a.SaveSettings(ctx, base); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.PluginSetting(ctx, "reddit", "session"); got != "" {
		t.Fatalf("session after clear = %q", got)
	}
}

func TestEnsureSourcesSeedsDeclaredSources(t *testing.T) {
	a, st := testApp(t)
	ctx := context.Background()
	info := pluginhost.Info{
		Name:  "hn",
		Title: "Hacker News",
		Sources: []pluginapi.Source{
			{Title: "Who is hiring?", URL: "https://example.com/hiring"},
			{Title: "Bad", URL: "not-a-url"},
		},
	}
	if err := a.ensureSources(ctx, []pluginhost.Info{info}); err != nil {
		t.Fatal(err)
	}
	sources, err := st.ListSources(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var source domain.Source
	for _, candidate := range sources {
		if candidate.Plugin == "hn" {
			source = candidate
		}
	}
	if source.ID == 0 {
		t.Fatalf("hn source missing: %#v", sources)
	}
	if source.Label != "Who is hiring?" || source.URL != "https://example.com/hiring" {
		t.Fatalf("source = %+v", source)
	}
	if err := st.SetSourceEnabled(ctx, source.ID, false); err != nil {
		t.Fatal(err)
	}
	info.Sources[0].Title = "Hiring"
	if err := a.ensureSources(ctx, []pluginhost.Info{info}); err != nil {
		t.Fatal(err)
	}
	sources, err = st.ListSources(ctx)
	if err != nil {
		t.Fatal(err)
	}
	source = domain.Source{}
	for _, candidate := range sources {
		if candidate.Plugin == "hn" {
			source = candidate
		}
	}
	if source.ID == 0 || source.Label != "Hiring" || source.Enabled {
		t.Fatalf("source after reseed = %+v", sources)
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

func TestCompanyCreateSaveAndApply(t *testing.T) {
	a, _ := testApp(t)
	ctx := context.Background()
	created, err := a.CreateCompany(ctx, "Acme, Inc.", "https://acme.example", "Met at a meetup.", "2026-01-15")
	if err != nil {
		t.Fatal(err)
	}
	if !created.Created {
		t.Fatal("expected a new company")
	}
	again, err := a.CreateCompany(ctx, "Acme", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if again.Created || again.ID != created.ID {
		t.Fatalf("again = %+v, created = %+v", again, created)
	}

	detail, err := a.GetCompany(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Name != "Acme, Inc." || detail.AppliedOn != "2026-01-15" || !detail.Applied {
		t.Fatalf("detail = %+v", detail)
	}
	if err := a.SaveCompany(ctx, created.ID, "https://acme.example/jobs", "Updated note.", ""); err != nil {
		t.Fatal(err)
	}
	detail, _ = a.GetCompany(ctx, created.ID)
	if detail.Notes != "Updated note." || detail.Applied || detail.Website != "https://acme.example/jobs" {
		t.Fatalf("detail after save = %+v", detail)
	}
	detail, err = a.MarkCompanyApplied(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !detail.Applied || detail.AppliedOn == "" {
		t.Fatalf("applied detail = %+v", detail)
	}
	detail, err = a.ClearCompanyApplied(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Applied || detail.AppliedOn != "" {
		t.Fatalf("cleared detail = %+v", detail)
	}
}

func TestCompanyValidation(t *testing.T) {
	a, _ := testApp(t)
	ctx := context.Background()
	if _, err := a.CreateCompany(ctx, "Acme", "not-a-url", "", ""); err == nil {
		t.Fatal("expected a website error")
	}
	if _, err := a.CreateCompany(ctx, "Acme", "", "", "01/15/2026"); err == nil {
		t.Fatal("expected a date error")
	}
}

func TestCompanyRenameMerge(t *testing.T) {
	a, _ := testApp(t)
	ctx := context.Background()
	first, _ := a.CreateCompany(ctx, "Globex", "", "", "")
	second, _ := a.CreateCompany(ctx, "Globex Labs", "", "", "")
	result, err := a.RenameCompany(ctx, second.ID, "Globex")
	if err != nil {
		t.Fatal(err)
	}
	if result != first.ID {
		t.Fatalf("result = %d, want %d", result, first.ID)
	}
	detail, err := a.GetCompany(ctx, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, alias := range detail.Aliases {
		if alias == "Globex Labs" {
			found = true
		}
	}
	if !found {
		t.Fatalf("aliases = %#v", detail.Aliases)
	}
}

type appStaticChecker struct {
	posting domain.ATSPosting
}

func (s appStaticChecker) CheckPosting(context.Context, domain.Posting) (domain.ATSPosting, error) {
	return s.posting, nil
}

func TestATSCheckEnrichesPosting(t *testing.T) {
	a, st := testApp(t)
	ctx := context.Background()
	src, err := st.AddSource(ctx, "test", "https://example.com/jobs", "Example")
	if err != nil {
		t.Fatal(err)
	}
	res, err := st.UpsertPostings(ctx, src.ID, []domain.PostingInput{{
		ExternalID: "1",
		Title:      "Acme | Backend Engineer",
		Company:    "Acme",
		Role:       "Backend Engineer",
		Links:      []string{"https://jobs.ashbyhq.com/acme/abc"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	worker := ats.New(st, appStaticChecker{posting: domain.ATSPosting{
		Provider:    domain.ATSAshby,
		JobID:       "abc",
		URL:         "https://jobs.ashbyhq.com/acme/abc",
		ApplyURL:    "https://jobs.ashbyhq.com/acme/abc/application",
		Status:      domain.ATSOpen,
		Title:       "Senior Backend Engineer",
		Company:     "Acme Inc",
		Location:    "Remote - EU",
		Workplace:   "remote",
		Salary:      "€120K",
		Description: "Build the API.",
	}})
	a.SetATSWorker(worker)
	if err := worker.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	detail, err := a.GetPosting(ctx, res.NewIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	if detail.Company != "Acme Inc" || detail.Role != "Senior Backend Engineer" {
		t.Fatalf("detail = %+v", detail)
	}
	if detail.Location != "Remote - EU" || detail.Workplace != "remote" || detail.Salary != "€120K" {
		t.Fatalf("detail = %+v", detail)
	}
	if !detail.ATSHas || detail.ATSStatus != domain.ATSOpen || detail.ATSLabel != "Ashby" {
		t.Fatalf("ats = %+v", detail)
	}
	if detail.ATSDescription != "Build the API." {
		t.Fatalf("description = %q", detail.ATSDescription)
	}
	snap, err := a.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Stats.ATSOpen != 1 {
		t.Fatalf("stats = %+v", snap.Stats)
	}
	if len(snap.Backlog) != 1 || snap.Backlog[0].ATSLabel != "Ashby" {
		t.Fatalf("backlog = %+v", snap.Backlog)
	}
	if snap.Backlog[0].Company != "Acme Inc" {
		t.Fatalf("card = %+v", snap.Backlog[0])
	}
}

func TestManualPostingAndRecruiter(t *testing.T) {
	a, _ := testApp(t)
	ctx := context.Background()
	recruiter, err := a.CreateRecruiter(ctx, domain.RecruiterInput{
		Name: "Alex Recruiter", Agency: "Talent Co", Email: "alex@example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !recruiter.Created {
		t.Fatal("recruiter was not created")
	}
	postingID, err := a.CreateManualPosting(ctx, domain.ManualPostingInput{
		Title:       "Staff Engineer",
		Company:     "Acme",
		Role:        "Staff Engineer",
		Location:    "Remote",
		Workplace:   "remote",
		URL:         "https://jobs.ashbyhq.com/acme/abc",
		Body:        "Build the platform.",
		RecruiterID: recruiter.ID,
		Stage:       domain.StageApplied,
		Priority:    domain.PriorityActive,
	})
	if err != nil {
		t.Fatal(err)
	}
	detail, err := a.GetPosting(ctx, postingID)
	if err != nil {
		t.Fatal(err)
	}
	if !detail.HasRecruiter || detail.RecruiterID != recruiter.ID || detail.RecruiterName != "Alex Recruiter" {
		t.Fatalf("detail recruiter = %+v", detail)
	}
	if detail.SourceLabel != domain.ManualSourceLabel || detail.WorkplaceLabel != "Remote" {
		t.Fatalf("detail = %+v", detail)
	}
	snap, err := a.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if snap.RecruiterStats.Total != 1 || snap.RecruiterStats.WithPostings != 1 || snap.RecruiterStats.Open != 1 {
		t.Fatalf("recruiter stats = %+v", snap.RecruiterStats)
	}
	if len(snap.Recruiters) != 1 || snap.Recruiters[0].PostingCount != 1 {
		t.Fatalf("recruiters = %+v", snap.Recruiters)
	}
	if snap.Board[2].Count != 1 {
		t.Fatalf("applied column = %+v", snap.Board[2])
	}
	card := snap.Board[2].Postings[0]
	if !card.HasRecruiter || card.RecruiterName != "Alex Recruiter" {
		t.Fatalf("card = %+v", card)
	}
	if card.RecruiterLabel != "Alex Recruiter · Talent Co" {
		t.Fatalf("recruiter label = %q", card.RecruiterLabel)
	}
	if !strings.Contains(card.SearchText, "alex recruiter") {
		t.Fatalf("search text = %q", card.SearchText)
	}
	foundManual := false
	for _, source := range snap.Sources {
		if source.Plugin == domain.ManualPlugin {
			foundManual = true
			if !source.Manual || !source.PluginLoaded || source.Enabled {
				t.Fatalf("manual source = %+v", source)
			}
		}
	}
	if !foundManual {
		t.Fatal("manual source missing from snapshot")
	}

	recruiterDetail, err := a.GetRecruiter(ctx, recruiter.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(recruiterDetail.Postings) != 1 || recruiterDetail.Postings[0].PostingID != postingID {
		t.Fatalf("recruiter detail = %+v", recruiterDetail)
	}

	if err := a.SetPostingRecruiter(ctx, postingID, 0); err != nil {
		t.Fatal(err)
	}
	detail, err = a.GetPosting(ctx, postingID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.HasRecruiter {
		t.Fatalf("recruiter was not cleared: %+v", detail)
	}
	if err := a.DeleteRecruiter(ctx, recruiter.ID); err != nil {
		t.Fatal(err)
	}
}

func TestManualPostingValidation(t *testing.T) {
	a, _ := testApp(t)
	ctx := context.Background()
	cases := []domain.ManualPostingInput{
		{Title: ""},
		{Title: "Role", URL: "not-a-url"},
		{Title: "Role", Workplace: "moon"},
		{Title: "Role", Stage: "nope"},
		{Title: "Role", Priority: "nope"},
	}
	for _, in := range cases {
		if _, err := a.CreateManualPosting(ctx, in); err == nil {
			t.Errorf("expected an error for %+v", in)
		}
	}
}

func TestSnapshotIncludesCompanies(t *testing.T) {
	a, _ := testApp(t)
	ctx := context.Background()
	created, err := a.CreateCompany(ctx, "Acme", "", "A note.", "2026-01-15")
	if err != nil {
		t.Fatal(err)
	}
	snap, err := a.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Companies) != 1 || snap.Companies[0].ID != created.ID {
		t.Fatalf("companies = %+v", snap.Companies)
	}
	if snap.CompanyStats.Total != 1 || snap.CompanyStats.Applied != 1 {
		t.Fatalf("stats = %+v", snap.CompanyStats)
	}
	if snap.Companies[0].SearchText == "" {
		t.Fatal("search text is empty")
	}
}
