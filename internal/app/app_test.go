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

func TestSnapshotAndApplication(t *testing.T) {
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
	if snap.Stats.Postings != 1 || snap.Stats.ToApply != 0 {
		t.Fatalf("stats = %+v", snap.Stats)
	}
	if len(snap.Postings) != 1 || snap.Postings[0].Company != "Acme" {
		t.Fatalf("postings = %+v", snap.Postings)
	}
	if len(snap.Board) != 5 {
		t.Fatalf("columns = %d", len(snap.Board))
	}

	postingID := res.NewIDs[0]
	application, _, err := st.EnsureApplication(ctx, postingID)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.MoveApplication(ctx, application.ID, domain.StageApplied); err != nil {
		t.Fatal(err)
	}
	snap, err = a.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Stats.Applied != 1 || snap.Stats.ToApply != 0 {
		t.Fatalf("stats after move = %+v", snap.Stats)
	}
	if snap.Board[1].Count != 1 {
		t.Fatalf("applied count = %d", snap.Board[1].Count)
	}
	detail, err := a.GetPosting(ctx, postingID)
	if err != nil {
		t.Fatal(err)
	}
	if !detail.HasApplication || detail.ApplicationStage != domain.StageApplied || detail.DisplayTitle != "Backend Engineer" {
		t.Fatalf("detail = %+v", detail)
	}
	appDetail, err := a.GetApplication(ctx, application.ID)
	if err != nil {
		t.Fatal(err)
	}
	if appDetail.StageLabel != "Applied" || len(appDetail.Timeline) != 2 {
		t.Fatalf("application detail = %+v", appDetail)
	}
}

func TestSaveSettingsValidatesResume(t *testing.T) {
	a, st := testApp(t)
	ctx := context.Background()
	err := a.SaveSettings(ctx, SettingsInput{
		Model:      "test/model",
		Threshold:  "70",
		AutoAdd:    true,
		ResumeJSON: `{"basics":{}}`,
	})
	if err == nil {
		t.Fatal("expected an invalid resume error")
	}
	if err := a.SaveSettings(ctx, SettingsInput{
		APIKey:        "key",
		Model:         "test/model",
		Threshold:     "70",
		AutoAdd:       false,
		ResumeJSON:    `{"basics":{"name":"Ada"},"work":[{"name":"Acme"}]}`,
		MatchingNotes: "Side projects: homelab",
		Preferences:   "Remote",
	}); err != nil {
		t.Fatal(err)
	}
	got, err := st.LoadSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Threshold != 70 || got.AutoAdd || got.OpenRouterKey != "key" || got.Preferences != "Remote" || got.MatchingNotes != "Side projects: homelab" {
		t.Fatalf("settings = %+v", got)
	}
}

func TestMatchingNotesMethods(t *testing.T) {
	a, st := testApp(t)
	ctx := context.Background()

	notes, err := a.SetMatchingNotes(ctx, "  Side projects: built a Rust job queue.  ")
	if err != nil {
		t.Fatal(err)
	}
	if notes != "Side projects: built a Rust job queue." {
		t.Fatalf("set notes = %q", notes)
	}
	notes, err = a.AppendMatchingNotes(ctx, "Runs a Kubernetes homelab.")
	if err != nil {
		t.Fatal(err)
	}
	want := "Side projects: built a Rust job queue.\n\nRuns a Kubernetes homelab."
	if notes != want {
		t.Fatalf("append notes = %q, want %q", notes, want)
	}
	got, err := a.GetMatchingNotes(ctx)
	if err != nil || got != want {
		t.Fatalf("get notes = %q, %v", got, err)
	}
	if stored, err := st.LoadSettings(ctx); err != nil || stored.MatchingNotes != want {
		t.Fatalf("stored notes = %q, %v", stored.MatchingNotes, err)
	}
	if _, err := a.AppendMatchingNotes(ctx, "   "); err == nil {
		t.Fatal("expected empty append to fail")
	}
	if _, err := a.SetMatchingNotes(ctx, strings.Repeat("a", MaxMatchingNotesBytes+1)); err == nil {
		t.Fatal("expected oversized notes to fail")
	}
	if _, err := a.AppendMatchingNotes(ctx, strings.Repeat("a", MaxMatchingNotesBytes)); err == nil {
		t.Fatal("expected oversized combined notes to fail")
	}
	notes, err = a.SetMatchingNotes(ctx, "")
	if err != nil || notes != "" {
		t.Fatalf("clear notes = %q, %v", notes, err)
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
	created, err := a.CreateCompany(ctx, "Acme, Inc.", "https://acme.example", "Met at a meetup.")
	if err != nil {
		t.Fatal(err)
	}
	if !created.Created {
		t.Fatal("expected a new company")
	}
	again, err := a.CreateCompany(ctx, "Acme", "", "")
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
	if detail.Name != "Acme, Inc." || detail.Applied {
		t.Fatalf("detail = %+v", detail)
	}
	if err := a.SaveCompany(ctx, created.ID, "https://acme.example/jobs", "Updated note."); err != nil {
		t.Fatal(err)
	}
	detail, _ = a.GetCompany(ctx, created.ID)
	if detail.Notes != "Updated note." || detail.Applied || detail.Website != "https://acme.example/jobs" {
		t.Fatalf("detail after save = %+v", detail)
	}
}

func TestCompanyValidation(t *testing.T) {
	a, _ := testApp(t)
	ctx := context.Background()
	if _, err := a.CreateCompany(ctx, "Acme", "not-a-url", ""); err == nil {
		t.Fatal("expected a website error")
	}
}

func TestCompanyRenameMerge(t *testing.T) {
	a, _ := testApp(t)
	ctx := context.Background()
	first, _ := a.CreateCompany(ctx, "Globex", "", "")
	second, _ := a.CreateCompany(ctx, "Globex Labs", "", "")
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
	if len(snap.Postings) != 1 || snap.Postings[0].ATSLabel != "Ashby" {
		t.Fatalf("postings = %+v", snap.Postings)
	}
	if snap.Postings[0].Company != "Acme Inc" {
		t.Fatalf("card = %+v", snap.Postings[0])
	}
}

func TestManualPostingAndRecruiter(t *testing.T) {
	a, st := testApp(t)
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
	if snap.RecruiterStats.Total != 1 || snap.RecruiterStats.WithPostings != 1 || snap.RecruiterStats.Open != 0 {
		t.Fatalf("recruiter stats = %+v", snap.RecruiterStats)
	}
	if len(snap.Recruiters) != 1 || snap.Recruiters[0].PostingCount != 1 {
		t.Fatalf("recruiters = %+v", snap.Recruiters)
	}
	application, _, err := st.EnsureApplication(ctx, postingID)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.MoveApplication(ctx, application.ID, domain.StageApplied); err != nil {
		t.Fatal(err)
	}
	snap, err = a.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Board[1].Count != 1 {
		t.Fatalf("applied column = %+v", snap.Board[1])
	}
	card := snap.Board[1].Applications[0].Posting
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
	created, err := a.CreateCompany(ctx, "Acme", "", "A note.")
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
	if snap.CompanyStats.Total != 1 || snap.CompanyStats.Applied != 0 {
		t.Fatalf("stats = %+v", snap.CompanyStats)
	}
	if snap.Companies[0].SearchText == "" {
		t.Fatal("search text is empty")
	}
}
