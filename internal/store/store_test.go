package store

import (
	"context"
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

func TestSettings(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	cfg, err := st.LoadSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Threshold != 65 || !cfg.AutoPromote {
		t.Fatalf("defaults = %+v", cfg)
	}
	cfg.Threshold = 72
	cfg.AutoPromote = false
	cfg.OpenRouterKey = "secret"
	cfg.ResumeJSON = `{"basics":{"name":"Ada"}}`
	if err := st.SaveSettings(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := st.LoadSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Threshold != 72 || got.AutoPromote || got.OpenRouterKey != "secret" {
		t.Fatalf("saved = %+v", got)
	}
}

func TestUpsertPostingsIsIdempotentAndPreservesWorkflow(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	src := testSource(t, st)
	posting := testPosting(t, st, src, "1")

	if err := st.MovePosting(ctx, posting.ID, domain.StageApplied); err != nil {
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
	if got.Stage != domain.StageApplied || got.Priority != domain.PriorityActive || !got.PriorityLocked {
		t.Fatalf("workflow reset: %+v", got)
	}
	if got.Body != "Updated body." {
		t.Fatalf("body = %q", got.Body)
	}
}

func TestMovePostingLocksActive(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	src := testSource(t, st)
	posting := testPosting(t, st, src, "1")
	if err := st.MovePosting(ctx, posting.ID, domain.StageShortlist); err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetPosting(ctx, posting.ID)
	if got.Priority != domain.PriorityActive || !got.PriorityLocked {
		t.Fatalf("posting = %+v", got)
	}
	if err := st.SetPriority(ctx, posting.ID, domain.PriorityBacklog, true); err != nil {
		t.Fatal(err)
	}
	got, _ = st.GetPosting(ctx, posting.ID)
	if got.Priority != domain.PriorityBacklog || !got.PriorityLocked {
		t.Fatalf("posting = %+v", got)
	}
}

func TestCompleteRatingPromotes(t *testing.T) {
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
	if got.Priority != domain.PriorityActive {
		t.Fatalf("priority = %q", got.Priority)
	}
	if got.Role != "Senior Backend Engineer" || len(got.TechStack) != 2 {
		t.Fatalf("extracted fields not applied: %+v", got)
	}
	if got.PromptTokens != 100 || got.CostUSD != 0.001 {
		t.Fatalf("usage = %+v", got)
	}
}

func TestCompleteRatingKeepsUserLockedPosting(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	src := testSource(t, st)
	posting := testPosting(t, st, src, "1")
	if err := st.SetPriority(ctx, posting.ID, domain.PriorityActive, true); err != nil {
		t.Fatal(err)
	}
	claimed, ok, _ := st.ClaimPendingPosting(ctx)
	if !ok {
		t.Fatal("no posting claimed")
	}
	if err := st.CompleteRating(ctx, claimed.ID, domain.Rating{Score: 10, IsJobPosting: true}, "", "m", domain.Usage{}, true, 65); err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetPosting(ctx, posting.ID)
	if got.Priority != domain.PriorityActive || !got.PriorityLocked {
		t.Fatalf("locked posting moved: %+v", got)
	}
}

func TestCompleteRatingBelowThresholdStaysBacklog(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	src := testSource(t, st)
	posting := testPosting(t, st, src, "1")
	claimed, ok, _ := st.ClaimPendingPosting(ctx)
	if !ok {
		t.Fatal("no posting claimed")
	}
	if err := st.CompleteRating(ctx, claimed.ID, domain.Rating{Score: 30, IsJobPosting: true}, "", "m", domain.Usage{}, true, 65); err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetPosting(ctx, posting.ID)
	if got.Priority != domain.PriorityBacklog {
		t.Fatalf("priority = %q", got.Priority)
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
	testPosting(t, st, src, "1")
	testPosting(t, st, src, "2")
	st.MovePosting(ctx, 1, domain.StageShortlist)
	stats, err := st.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Total != 2 || stats.Active != 1 || stats.Backlog != 1 || stats.PendingRatings != 2 {
		t.Fatalf("stats = %+v", stats)
	}
}
