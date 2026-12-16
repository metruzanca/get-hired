package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/metruzanca/get-hired/internal/domain"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func testSource(t *testing.T, st *Store) domain.Source {
	t.Helper()
	src, err := st.AddSource(context.Background(), "test", "https://example.com/jobs", "Example")
	if err != nil {
		t.Fatal(err)
	}
	return src
}

func testPosting(t *testing.T, st *Store, src domain.Source, id string) domain.Posting {
	t.Helper()
	res, err := st.UpsertPostings(context.Background(), src.ID, []domain.PostingInput{{
		ExternalID: id,
		URL:        "https://example.com/" + id,
		Title:      "Acme | Backend Engineer",
		Company:    "Acme",
		Role:       "Backend Engineer",
		Body:       "Go and Postgres.",
		Author:     "alice",
		PostedAt:   time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC),
		Links:      []string{"https://acme.example/jobs"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if res.NewCount != 1 {
		t.Fatalf("new count = %d", res.NewCount)
	}
	posting, err := st.GetPosting(context.Background(), res.NewIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	return posting
}

func testApplication(t *testing.T, st *Store, posting domain.Posting) domain.Application {
	t.Helper()
	app, created, err := st.EnsureApplication(context.Background(), posting.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Fatal("expected a new application")
	}
	return app
}

func TestSettings(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	cfg, err := st.LoadSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Threshold != 65 || !cfg.AutoAdd {
		t.Fatalf("defaults = %+v", cfg)
	}
	cfg.Threshold = 72
	cfg.AutoAdd = false
	cfg.OpenRouterKey = "secret"
	cfg.ResumeJSON = `{"basics":{"name":"Ada"}}`
	if err := st.SaveSettings(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := st.LoadSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Threshold != 72 || got.AutoAdd || got.OpenRouterKey != "secret" {
		t.Fatalf("saved = %+v", got)
	}
}

func TestUpsertPostingsIsIdempotentAndPreservesHidden(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	src := testSource(t, st)
	posting := testPosting(t, st, src, "1")

	if err := st.SetPostingHidden(ctx, posting.ID, true); err != nil {
		t.Fatal(err)
	}
	res, err := st.UpsertPostings(ctx, src.ID, []domain.PostingInput{{
		ExternalID: "1",
		Title:      "Acme | Backend Engineer",
		Body:       "Updated body.",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if res.NewCount != 0 || res.UpdatedCount != 1 {
		t.Fatalf("res = %+v", res)
	}
	got, err := st.GetPosting(ctx, posting.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Hidden {
		t.Fatalf("hidden reset: %+v", got)
	}
	if got.Body != "Updated body." {
		t.Fatalf("body = %q", got.Body)
	}
}

func TestCompleteRatingCreatesApplication(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	src := testSource(t, st)
	posting := testPosting(t, st, src, "1")
	claimed, ok, err := st.ClaimPendingPosting(ctx)
	if err != nil || !ok {
		t.Fatalf("claim: %v %v", ok, err)
	}
	rating := domain.Rating{
		IsJobPosting: true,
		Score:        82,
		Verdict:      "strong_match",
		Summary:      "Good fit.",
		Extracted: domain.Extracted{
			Company:   "Acme",
			Role:      "Senior Backend Engineer",
			Workplace: "remote",
			TechStack: []string{"Go", "Postgres"},
		},
	}
	if err := st.CompleteRating(ctx, claimed.ID, rating, "raw", "test/model", domain.Usage{
		PromptTokens: 100, CompletionTokens: 50, CostUSD: 0.001,
	}, true, 65); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetPosting(ctx, posting.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.RatingStatus != domain.RatingDone || got.Score == nil || *got.Score != 82 {
		t.Fatalf("rating not saved: %+v", got)
	}
	if got.Role != "Senior Backend Engineer" || len(got.TechStack) != 2 {
		t.Fatalf("extracted fields not applied: %+v", got)
	}
	if got.PromptTokens != 100 || got.CostUSD != 0.001 {
		t.Fatalf("usage = %+v", got)
	}
	apps, err := st.ListApplications(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(apps) != 1 || apps[0].Stage != domain.StageToApply || apps[0].PostingID != posting.ID {
		t.Fatalf("applications = %+v", apps)
	}
}

func TestCompleteRatingIsIdempotent(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	src := testSource(t, st)
	posting := testPosting(t, st, src, "1")
	claimed, _, _ := st.ClaimPendingPosting(ctx)
	rating := domain.Rating{IsJobPosting: true, Score: 90}
	if err := st.CompleteRating(ctx, claimed.ID, rating, "", "m", domain.Usage{}, true, 65); err != nil {
		t.Fatal(err)
	}
	if err := st.CompleteRating(ctx, posting.ID, rating, "", "m", domain.Usage{}, true, 65); err != nil {
		t.Fatal(err)
	}
	apps, _ := st.ListApplications(ctx)
	if len(apps) != 1 {
		t.Fatalf("applications = %d", len(apps))
	}
	events, _ := st.ListApplicationEvents(ctx, apps[0].ID)
	if len(events) != 1 || events[0].Kind != domain.EventCreated {
		t.Fatalf("events = %+v", events)
	}
}

func TestCompleteRatingSkipsHiddenPosting(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	src := testSource(t, st)
	posting := testPosting(t, st, src, "1")
	if err := st.SetPostingHidden(ctx, posting.ID, true); err != nil {
		t.Fatal(err)
	}
	claimed, _, _ := st.ClaimPendingPosting(ctx)
	if err := st.CompleteRating(ctx, claimed.ID, domain.Rating{IsJobPosting: true, Score: 90}, "", "m", domain.Usage{}, true, 65); err != nil {
		t.Fatal(err)
	}
	apps, _ := st.ListApplications(ctx)
	if len(apps) != 0 {
		t.Fatalf("applications = %+v", apps)
	}
}

func TestCompleteRatingBelowThresholdCreatesNothing(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	src := testSource(t, st)
	testPosting(t, st, src, "1")
	claimed, _, _ := st.ClaimPendingPosting(ctx)
	if err := st.CompleteRating(ctx, claimed.ID, domain.Rating{Score: 30, IsJobPosting: true}, "", "m", domain.Usage{}, true, 65); err != nil {
		t.Fatal(err)
	}
	apps, _ := st.ListApplications(ctx)
	if len(apps) != 0 {
		t.Fatalf("applications = %+v", apps)
	}
}

func TestOneOpenApplicationPerPosting(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	src := testSource(t, st)
	posting := testPosting(t, st, src, "1")

	first, created, err := st.EnsureApplication(ctx, posting.ID)
	if err != nil || !created {
		t.Fatalf("ensure: %v created=%v", err, created)
	}
	second, created, err := st.EnsureApplication(ctx, posting.ID)
	if err != nil || created || second.ID != first.ID {
		t.Fatalf("second = %+v created=%v err=%v", second, created, err)
	}
	if err := st.MoveApplication(ctx, first.ID, domain.StageClosed); err != nil {
		t.Fatal(err)
	}
	third, created, err := st.EnsureApplication(ctx, posting.ID)
	if err != nil || !created || third.ID == first.ID {
		t.Fatalf("third = %+v created=%v err=%v", third, created, err)
	}
}

func TestMoveApplicationRecordsTimeline(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	src := testSource(t, st)
	posting := testPosting(t, st, src, "1")
	app := testApplication(t, st, posting)

	if err := st.MoveApplication(ctx, app.ID, domain.StageApplied); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetApplication(ctx, app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Stage != domain.StageApplied || got.AppliedAt.IsZero() {
		t.Fatalf("application = %+v", got)
	}
	events, _ := st.ListApplicationEvents(ctx, app.ID)
	if len(events) != 2 || events[1].Kind != domain.EventStageChanged ||
		events[1].FromStage != domain.StageToApply || events[1].ToStage != domain.StageApplied {
		t.Fatalf("events = %+v", events)
	}
	if err := st.SetApplicationOutcome(ctx, app.ID, domain.OutcomeRejected); err != nil {
		t.Fatal(err)
	}
	if err := st.MoveApplication(ctx, app.ID, domain.StageToApply); err != nil {
		t.Fatal(err)
	}
	got, _ = st.GetApplication(ctx, app.ID)
	if got.Outcome != "" {
		t.Fatalf("outcome not cleared: %q", got.Outcome)
	}
}

func TestMeetingAdvancesAppliedToInterviewing(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	src := testSource(t, st)
	posting := testPosting(t, st, src, "1")
	app := testApplication(t, st, posting)
	if err := st.MoveApplication(ctx, app.ID, domain.StageApplied); err != nil {
		t.Fatal(err)
	}
	meeting, err := st.AddMeeting(ctx, app.ID, domain.MeetingInput{
		Kind:            domain.MeetingScreening,
		StartsAt:        time.Now().Add(48 * time.Hour),
		DurationMinutes: 30,
		Attendees:       "Hiring manager",
	})
	if err != nil {
		t.Fatal(err)
	}
	if meeting.Status != domain.MeetingScheduled {
		t.Fatalf("meeting = %+v", meeting)
	}
	got, _ := st.GetApplication(ctx, app.ID)
	if got.Stage != domain.StageInterviewing {
		t.Fatalf("stage = %q", got.Stage)
	}
	if got.NextMeeting.IsZero() {
		t.Fatal("next meeting not set")
	}
}

func TestCompanyAppliedDateDerivesFromApplications(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	src := testSource(t, st)
	posting := testPosting(t, st, src, "1")
	company, err := st.EnsureCompany(ctx, "Acme")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.ExecContext(ctx, `UPDATE postings SET company_id = ? WHERE id = ?`, company, posting.ID); err != nil {
		t.Fatal(err)
	}
	app := testApplication(t, st, posting)
	if err := st.MoveApplication(ctx, app.ID, domain.StageApplied); err != nil {
		t.Fatal(err)
	}
	detail, err := st.GetCompany(ctx, company)
	if err != nil {
		t.Fatal(err)
	}
	if detail.AppliedOn == "" {
		t.Fatalf("applied date not derived: %+v", detail)
	}
	if detail.OpenCount != 1 {
		t.Fatalf("open count = %d", detail.OpenCount)
	}
}

func TestFailAndResetRatings(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	src := testSource(t, st)
	posting := testPosting(t, st, src, "1")
	claimed, ok, _ := st.ClaimPendingPosting(ctx)
	if !ok {
		t.Fatal("no posting claimed")
	}
	if err := st.FailRating(ctx, claimed.ID, "boom", "raw"); err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetPosting(ctx, posting.ID)
	if got.RatingStatus != domain.RatingError || got.RatingError != "boom" {
		t.Fatalf("posting = %+v", got)
	}
	n, err := st.ResetRatings(ctx, true)
	if err != nil || n != 1 {
		t.Fatalf("reset = %d %v", n, err)
	}
	got, _ = st.GetPosting(ctx, posting.ID)
	if got.RatingStatus != domain.RatingPending || got.RatingError != "" {
		t.Fatalf("posting = %+v", got)
	}
}

func TestDeleteSourceCascadesPostings(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	src := testSource(t, st)
	testPosting(t, st, src, "1")
	if err := st.DeleteSource(ctx, src.ID); err != nil {
		t.Fatal(err)
	}
	n, err := st.CountPostings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("postings = %d", n)
	}
}

func TestStats(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	src := testSource(t, st)
	first := testPosting(t, st, src, "1")
	testPosting(t, st, src, "2")
	app := testApplication(t, st, first)
	if err := st.MoveApplication(ctx, app.ID, domain.StageApplied); err != nil {
		t.Fatal(err)
	}
	stats, err := st.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Postings != 2 || stats.Applied != 1 || stats.OpenApplications != 1 || stats.PendingRatings != 2 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestMigrationV5ToV7(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v5.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	for _, migrate := range []func(*sql.DB) error{migrateV1, migrateV2, migrateV3, migrateV4, migrateV5} {
		if err := migrate(db); err != nil {
			t.Fatal(err)
		}
	}
	now := dbTime(time.Now())
	if _, err := db.Exec(
		`INSERT INTO sources(plugin, url, label, enabled, created_at, updated_at)
		 VALUES('test', 'https://example.com', 'Example', 1, ?, ?)`, now, now,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(
		`INSERT INTO companies(name, normalized_name, applied_on, created_at, updated_at)
		 VALUES('Acme', 'acme', '2026-02-03', ?, ?)`, now, now,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(
		`INSERT INTO leads(source_id, external_id, title, company, company_id, stage, priority,
		   rating_status, is_job_posting, created_at, updated_at)
		 VALUES(1, '1', 'Backend Engineer', 'Acme', 1, 'applied', 'active', 'done', 1, ?, ?)`,
		now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(
		`INSERT INTO applications(lead_id, provider, status, url, confirmation, started_at, submitted_at)
		 VALUES(1, 'ashby', 'submitted', 'https://apply', 'Thanks!', ?, ?)`, now, now,
	); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	var version int
	if err := st.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != 10 {
		t.Fatalf("user_version = %d", version)
	}
	apps, err := st.ListApplications(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(apps) != 1 || apps[0].Stage != domain.StageApplied {
		t.Fatalf("applications = %+v", apps)
	}
	if apps[0].AppliedAt.Format("2006-01-02") != "2026-02-03" {
		t.Fatalf("applied at = %s", apps[0].AppliedAt)
	}
	detail, err := st.GetApplicationDetail(ctx, apps[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Events) != 2 {
		t.Fatalf("events = %+v", detail.Events)
	}
	if len(detail.Submissions) != 1 || detail.Submissions[0].Confirmation != "Thanks!" {
		t.Fatalf("submissions = %+v", detail.Submissions)
	}
	company, err := st.GetCompany(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if company.AppliedOn != "2026-02-03" {
		t.Fatalf("company applied = %q", company.AppliedOn)
	}
	for _, column := range []string{"stage", "priority", "priority_locked"} {
		var count int
		if err := st.db.QueryRow(
			`SELECT COUNT(*) FROM pragma_table_info('postings') WHERE name = ?`, column,
		).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatalf("postings still has %s", column)
		}
	}
}
