package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/metruzanca/cathedral"
	"github.com/metruzanca/cathedral/gothicest"
	"github.com/metruzanca/get-hired/internal/app"
	"github.com/metruzanca/get-hired/internal/domain"
	"github.com/metruzanca/get-hired/internal/pluginhost"
	"github.com/metruzanca/get-hired/internal/rating"
	"github.com/metruzanca/get-hired/internal/store"
	"github.com/metruzanca/gothic"
)

func testApplication(t *testing.T) (*app.App, *store.Store) {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	reg := pluginhost.Load(t.TempDir(), http.DefaultClient, pluginhost.NewCooldown())
	t.Cleanup(reg.Close)
	worker := rating.New(st, func(context.Context) (store.Settings, error) {
		return st.LoadSettings(context.Background())
	}, 1)
	a := app.New(st, reg, worker, "")
	ctx := context.Background()
	src, err := st.AddSource(ctx, "hn-whoishiring", "https://news.ycombinator.com/submitted?id=whoishiring", "Hacker News")
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.UpsertPostings(ctx, src.ID, []domain.PostingInput{{
		ExternalID: "1",
		Title:      "Acme | Backend Engineer",
		Company:    "Acme",
		Role:       "Backend Engineer",
		Body:       "We build things with Go and Postgres.",
		Author:     "alice",
	}})
	if err != nil {
		t.Fatal(err)
	}
	return a, st
}

func TestSyncInterval(t *testing.T) {
	t.Setenv("GH_SYNC_INTERVAL", "3h")
	if got := syncInterval(); got != 3*time.Hour {
		t.Fatalf("interval = %s", got)
	}
	t.Setenv("GH_SYNC_INTERVAL", "5s")
	if got := syncInterval(); got != time.Minute {
		t.Fatalf("short interval = %s", got)
	}
	t.Setenv("GH_SYNC_INTERVAL", "sometimes")
	if got := syncInterval(); got != 0 {
		t.Fatalf("invalid interval = %s", got)
	}
	t.Setenv("GH_SYNC_INTERVAL", "")
	if got := syncInterval(); got != 0 {
		t.Fatalf("empty interval = %s", got)
	}
}

func TestPagesRender(t *testing.T) {
	a, _ := testApplication(t)
	s := cathedral.NewServer()
	RegisterProcedures(s, procedures{app: a})
	s.MountApp("/", gothic.NewAppFunc(func(r *http.Request) Model {
		return NewModel(a, r.URL.Path)
	}))
	ts := gothicest.NewTestServer(t, s)

	if res := ts.Get("/healthz"); res.StatusCode != http.StatusOK {
		t.Fatalf("healthz = %d, want 200", res.StatusCode)
	}

	body := ts.Body(ts.Get("/"))
	for _, want := range []string{"get hired", "Board", "Postings", "Sync now"} {
		if !strings.Contains(body, want) {
			t.Errorf("board page missing %q", want)
		}
	}
	body = ts.Body(ts.Get("/postings"))
	if !strings.Contains(body, "Acme") || !strings.Contains(body, "Backend Engineer") {
		t.Errorf("postings page missing the posting")
	}
	if !strings.Contains(body, "Paste job") {
		t.Errorf("postings page missing the paste job action")
	}
	body = ts.Body(ts.Get("/postings/1"))
	for _, want := range []string{"Backend Engineer", "Start application", "Postings", "Edit"} {
		if !strings.Contains(body, want) {
			t.Errorf("posting page missing %q", want)
		}
	}
	application, _, err := a.Store.EnsureApplication(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	body = ts.Body(ts.Get("/applications/1"))
	for _, want := range []string{"Board", "Notes and timeline", "Meetings", "Timeline"} {
		if !strings.Contains(body, want) {
			t.Errorf("application page missing %q", want)
		}
	}
	if application.ID != 1 {
		t.Fatalf("application id = %d", application.ID)
	}
	body = ts.Body(ts.Get("/settings"))
	for _, want := range []string{"OpenRouter", "Master resume", "Matching notes", "Matching preferences", "Re-rate matching postings"} {
		if !strings.Contains(body, want) {
			t.Errorf("settings page missing %q", want)
		}
	}
	body = ts.Body(ts.Get("/recruiters"))
	for _, want := range []string{"Recruiters", "Add recruiter", "No recruiters yet"} {
		if !strings.Contains(body, want) {
			t.Errorf("recruiters page missing %q", want)
		}
	}
	body = ts.Body(ts.Get("/sources"))
	for _, want := range []string{"Manual", "hand entered", "Paste job"} {
		if !strings.Contains(body, want) {
			t.Errorf("sources page missing %q", want)
		}
	}
}

func TestApplicationProcedures(t *testing.T) {
	a, st := testApplication(t)
	ctx := context.Background()
	application, _, err := st.EnsureApplication(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}

	s := cathedral.NewServer()
	RegisterProcedures(s, procedures{app: a})
	s.MountApp("/", gothic.NewAppFunc(func(r *http.Request) Model {
		return NewModel(a, r.URL.Path)
	}))
	live := gothicest.NewTestServer(t, s)

	raw, err := live.Call("Snapshot")
	if err != nil {
		t.Fatal(err)
	}
	var snap app.Snapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Stats.Postings != 1 || snap.Stats.ToApply != 1 {
		t.Fatalf("stats = %+v", snap.Stats)
	}
	if len(snap.Postings) != 1 {
		t.Fatalf("postings = %+v", snap.Postings)
	}
	id := application.ID
	if _, err := live.Call("MoveApplication", id, "applied"); err != nil {
		t.Fatal(err)
	}
	raw, err = live.Call("Snapshot")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Stats.Applied != 1 {
		t.Fatalf("stats after move = %+v", snap.Stats)
	}
	raw, err = live.Call("GetApplication", id)
	if err != nil {
		t.Fatal(err)
	}
	var detail app.ApplicationDetail
	if err := json.Unmarshal(raw, &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Stage != "applied" || detail.DisplayTitle != "Backend Engineer" {
		t.Fatalf("detail = %+v", detail)
	}
	if _, err := live.Call("AddNote", id, "Called the recruiter."); err != nil {
		t.Fatal(err)
	}
	if _, err := live.Call("AddMeeting", id, "screening", "2030-01-02T10:00", "30", "Hiring manager", "Video call", "", "Prepare."); err != nil {
		t.Fatal(err)
	}
	raw, err = live.Call("GetApplication", id)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Stage != "interviewing" || len(detail.Timeline) < 4 || !detail.HasMeetings {
		t.Fatalf("detail after meeting = %+v", detail)
	}
}

func TestPostingRatingSectionHeadings(t *testing.T) {
	a, st := testApplication(t)
	ctx := context.Background()
	postings, err := st.ListPostings(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	rating := domain.Rating{
		IsJobPosting: true, Score: 80, Verdict: "strong_match",
		Summary:   "Seeking a backend engineer with at least 4 years of experience.",
		Strengths: []string{"At least 4 years of professional experience"},
		Gaps:      []string{"No team or product details"},
		RedFlags:  []string{"Generic recruiter-style posting"},
		Extracted: domain.Extracted{Company: "Acme", Role: "Backend Engineer"},
	}
	if err := st.CompleteRating(ctx, postings[0].ID, rating, `{}`, "test-model", domain.Usage{}, false, 65); err != nil {
		t.Fatal(err)
	}
	s := cathedral.NewServer()
	RegisterProcedures(s, procedures{app: a})
	s.MountApp("/", gothic.NewAppFunc(func(r *http.Request) Model {
		return NewModel(a, r.URL.Path)
	}))
	ts := gothicest.NewTestServer(t, s)
	body := ts.Body(ts.Get("/postings/1"))
	for _, want := range []string{
		"What the role wants", "Strengths in the posting", "Gaps in the posting", "Red flags",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("posting page missing %q", want)
		}
	}
	if strings.Contains(body, "Why it matches") {
		t.Error("posting page still shows the old Why it matches heading")
	}

	rating.Gaps = nil
	if err := st.CompleteRating(ctx, postings[0].ID, rating, `{}`, "test-model", domain.Usage{}, false, 65); err != nil {
		t.Fatal(err)
	}
	body = ts.Body(ts.Get("/postings/1"))
	if strings.Contains(body, "Gaps in the posting") {
		t.Error("posting page rendered an empty Gaps section")
	}
	if !strings.Contains(body, "What the role wants") {
		t.Error("posting page lost the rating summary")
	}
}

func TestPostingLinksAndTopActions(t *testing.T) {
	a, st := testApplication(t)
	ctx := context.Background()
	postings, err := st.ListPostings(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	posting := postings[0]
	if _, err := st.UpsertPostings(ctx, posting.SourceID, []domain.PostingInput{{
		ExternalID: posting.ExternalID,
		Title:      posting.Title,
		Company:    posting.Company,
		Role:       posting.Role,
		Body:       posting.Body,
		URL:        "https://news.ycombinator.com/item?id=1",
		Links:      []string{"https://jobs.ashbyhq.com/acme/abc"},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := st.CompleteATSCheck(ctx, posting.ID, domain.ATSPosting{
		Provider: "ashby", JobID: "abc",
		URL:      "https://jobs.ashbyhq.com/acme/abc",
		ApplyURL: "https://jobs.ashbyhq.com/acme/abc/apply",
		Status:   domain.ATSOpen,
		Title:    "Backend Engineer", Company: "Acme",
		Description: "Build Go services.",
	}); err != nil {
		t.Fatal(err)
	}

	s := cathedral.NewServer()
	RegisterProcedures(s, procedures{app: a})
	s.MountApp("/", gothic.NewAppFunc(func(r *http.Request) Model {
		return NewModel(a, r.URL.Path)
	}))
	ts := gothicest.NewTestServer(t, s)
	body := ts.Body(ts.Get(fmt.Sprintf("/postings/%d", posting.ID)))
	for _, want := range []string{
		"Open application page ↗", "Original HN comment ↗",
		"View original job posting ↗", "Links",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("posting page missing %q", want)
		}
	}
	for _, unwanted := range []string{"Re-check link", "Save recruiter"} {
		if strings.Contains(body, unwanted) {
			t.Errorf("posting page still shows %q", unwanted)
		}
	}
	applyAt := strings.Index(body, "Open application page ↗")
	verifiedAt := strings.Index(body, "Verified job description")
	if applyAt < 0 || verifiedAt < 0 || applyAt > verifiedAt {
		t.Fatalf("application link should be above the description: apply=%d verified=%d", applyAt, verifiedAt)
	}
}

func TestSettingsProcedure(t *testing.T) {
	a, _ := testApplication(t)
	s := cathedral.NewServer()
	RegisterProcedures(s, procedures{app: a})
	s.MountApp("/", gothic.NewAppFunc(func(r *http.Request) Model {
		return NewModel(a, r.URL.Path)
	}))
	ts := gothicest.NewTestServer(t, s)

	resume := `{"basics":{"name":"Ada"},"work":[{"name":"Acme"}]}`
	if _, err := ts.Call("SaveSettings", "key", false, "test/model", "70", true, resume, "Side projects: homelab", "Remote", "session-cookie", false); err != nil {
		t.Fatal(err)
	}
	raw, err := ts.Call("Snapshot")
	if err != nil {
		t.Fatal(err)
	}
	var snap app.Snapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	if !snap.Settings.Ready || !snap.Settings.KeySet || !snap.Settings.HasResume {
		t.Fatalf("settings = %+v", snap.Settings)
	}
	if !snap.Settings.RedditSessionSet {
		t.Fatal("expected the reddit session to be marked as stored")
	}
	if snap.Settings.MatchingNotes != "Side projects: homelab" {
		t.Fatalf("matching notes = %q", snap.Settings.MatchingNotes)
	}
}

func TestRecruiterInteractionProcedures(t *testing.T) {
	a, _ := testApplication(t)
	s := cathedral.NewServer()
	RegisterProcedures(s, procedures{app: a})
	live := gothicest.NewTestServer(t, s)

	raw, err := live.Call("CreateRecruiter", "Dan Dowd", "AJ Chambers", "dan@example.com", "", "https://aj-chambers.com", "")
	if err != nil {
		t.Fatal(err)
	}
	var recruiter app.RecruiterCreated
	if err := json.Unmarshal(raw, &recruiter); err != nil {
		t.Fatal(err)
	}
	raw, err = live.Call("SaveRecruiterInteraction", int64(0), recruiter.ID, "email", "inbound", "2026-12-15T10:30", "Founding Product Engineer", "Hi Sam, role details attached.", "Call follow-up.")
	if err != nil {
		t.Fatal(err)
	}
	var detail app.RecruiterDetail
	if err := json.Unmarshal(raw, &detail); err != nil {
		t.Fatal(err)
	}
	if len(detail.Interactions) != 1 || detail.Interactions[0].KindLabel != "Email" || detail.Interactions[0].Subject != "Founding Product Engineer" {
		t.Fatalf("recruiter detail = %+v", detail)
	}
	interactionID := detail.Interactions[0].ID
	raw, err = live.Call("GetRecruiter", recruiter.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &detail); err != nil {
		t.Fatal(err)
	}
	if len(detail.Interactions) != 1 || detail.InteractionCount != 1 {
		t.Fatalf("recruiter detail after get = %+v", detail)
	}
	raw, err = live.Call("DeleteRecruiterInteraction", interactionID)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &detail); err != nil {
		t.Fatal(err)
	}
	if len(detail.Interactions) != 0 {
		t.Fatalf("interactions after delete = %+v", detail.Interactions)
	}
}

func TestRerateProcedures(t *testing.T) {
	a, st := testApplication(t)
	ctx := context.Background()
	postings, err := st.ListPostings(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	id := postings[0].ID
	rating := domain.Rating{
		IsJobPosting: true, Score: 80, Verdict: "strong_match", Summary: "Fit",
		Extracted: domain.Extracted{Company: "Acme", Role: "Backend Engineer"},
	}
	if err := st.CompleteRating(ctx, id, rating, `{}`, "test-model", domain.Usage{}, false, 65); err != nil {
		t.Fatal(err)
	}

	s := cathedral.NewServer()
	RegisterProcedures(s, procedures{app: a})
	ts := gothicest.NewTestServer(t, s)
	now := time.Now()
	from := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location()).Format("2006-01-02")

	raw, err := ts.Call("PreviewRerate", "hn-whoishiring", from, "", true, false)
	if err != nil {
		t.Fatal(err)
	}
	var preview app.ReratePreview
	if err := json.Unmarshal(raw, &preview); err != nil {
		t.Fatal(err)
	}
	if preview.Total != 1 || preview.WillQueue != 1 {
		t.Fatalf("preview = %+v", preview)
	}
	raw, err = ts.Call("RerateMatching", "hn-whoishiring", from, "", true, false)
	if err != nil {
		t.Fatal(err)
	}
	var queued int
	if err := json.Unmarshal(raw, &queued); err != nil {
		t.Fatal(err)
	}
	if queued != 1 {
		t.Fatalf("queued = %d", queued)
	}
	posting, err := st.GetPosting(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if posting.RatingStatus != domain.RatingPending {
		t.Fatalf("rating status = %q", posting.RatingStatus)
	}
}

func TestRecruiterAndManualPostingProcedures(t *testing.T) {
	a, st := testApplication(t)
	s := cathedral.NewServer()
	RegisterProcedures(s, procedures{app: a})
	s.MountApp("/", gothic.NewAppFunc(func(r *http.Request) Model {
		return NewModel(a, r.URL.Path)
	}))
	live := gothicest.NewTestServer(t, s)

	raw, err := live.Call("CreateRecruiter", "Jane Doe", "Acme Staffing", "jane@example.com", "", "https://linkedin.example/jane", "Met at a meetup.")
	if err != nil {
		t.Fatal(err)
	}
	var recruiter app.RecruiterCreated
	if err := json.Unmarshal(raw, &recruiter); err != nil {
		t.Fatal(err)
	}
	if !recruiter.Created || recruiter.ID == 0 {
		t.Fatalf("recruiter = %+v", recruiter)
	}

	if err := st.SaveSettings(context.Background(), store.Settings{
		OpenRouterKey: "test-key", OpenRouterModel: "test/model",
		ResumeJSON: `{"basics":{"name":"Ada"}}`,
	}); err != nil {
		t.Fatal(err)
	}
	raw, err = live.Call("PastePosting", "Acme is hiring a Staff Engineer. Remote. $180k. https://jobs.ashbyhq.com/acme/abc", recruiter.ID)
	if err != nil {
		t.Fatal(err)
	}
	var pasted app.PasteResult
	if err := json.Unmarshal(raw, &pasted); err != nil {
		t.Fatal(err)
	}
	if !pasted.Created || pasted.PostingID == 0 {
		t.Fatalf("paste result = %+v", pasted)
	}
	postingID := pasted.PostingID

	raw, err = live.Call("Snapshot")
	if err != nil {
		t.Fatal(err)
	}
	var snap app.Snapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	if snap.RecruiterStats.Total != 1 || snap.RecruiterStats.WithPostings != 1 {
		t.Fatalf("recruiter stats = %+v", snap.RecruiterStats)
	}
	if len(snap.Postings) != 2 {
		t.Fatalf("postings = %d", len(snap.Postings))
	}
	application, _, err := st.EnsureApplication(context.Background(), postingID)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.MoveApplication(context.Background(), application.ID, domain.StageApplied); err != nil {
		t.Fatal(err)
	}
	raw, err = live.Call("Snapshot")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Board[1].Count != 1 {
		t.Fatalf("applied column = %+v", snap.Board[1])
	}
	if !snap.Board[1].Applications[0].Posting.HasRecruiter {
		t.Fatalf("card = %+v", snap.Board[1].Applications[0])
	}

	raw, err = live.Call("GetRecruiter", recruiter.ID)
	if err != nil {
		t.Fatal(err)
	}
	var detail app.RecruiterDetail
	if err := json.Unmarshal(raw, &detail); err != nil {
		t.Fatal(err)
	}
	if len(detail.Postings) != 1 || detail.Postings[0].PostingID != postingID {
		t.Fatalf("recruiter detail = %+v", detail)
	}
}

func TestCompaniesPageAndProcedures(t *testing.T) {
	a, _ := testApplication(t)
	s := cathedral.NewServer()
	RegisterProcedures(s, procedures{app: a})
	s.MountApp("/", gothic.NewAppFunc(func(r *http.Request) Model {
		return NewModel(a, r.URL.Path)
	}))
	ts := gothicest.NewTestServer(t, s)

	body := ts.Body(ts.Get("/companies"))
	for _, want := range []string{"Companies", "Add company", "Search companies"} {
		if !strings.Contains(body, want) {
			t.Errorf("companies page missing %q", want)
		}
	}

	raw, err := ts.Call("CreateCompany", "Acme", "https://acme.example", "Met at a meetup.")
	if err != nil {
		t.Fatal(err)
	}
	var created app.CompanyCreated
	if err := json.Unmarshal(raw, &created); err != nil {
		t.Fatal(err)
	}
	if !created.Created || created.ID == 0 {
		t.Fatalf("created = %+v", created)
	}
	raw, err = ts.Call("GetCompany", created.ID)
	if err != nil {
		t.Fatal(err)
	}
	var detail app.CompanyDetail
	if err := json.Unmarshal(raw, &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Name != "Acme" || detail.Applied {
		t.Fatalf("detail = %+v", detail)
	}

	if _, err := ts.Call("SaveCompany", created.ID, "", "Updated note."); err != nil {
		t.Fatal(err)
	}
	raw, err = ts.Call("GetCompany", created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Notes != "Updated note." || detail.Applied {
		t.Fatalf("detail after save = %+v", detail)
	}

	raw, err = ts.Call("CreateCompany", "Acme Labs", "", "")
	if err != nil {
		t.Fatal(err)
	}
	var second app.CompanyCreated
	if err := json.Unmarshal(raw, &second); err != nil {
		t.Fatal(err)
	}
	if !second.Created {
		t.Fatal("second company was not new")
	}
	raw, err = ts.Call("RenameCompany", second.ID, "Acme")
	if err != nil {
		t.Fatal(err)
	}
	var mergedID int64
	if err := json.Unmarshal(raw, &mergedID); err != nil {
		t.Fatal(err)
	}
	if mergedID != created.ID {
		t.Fatalf("merged id = %d, want %d", mergedID, created.ID)
	}
}
