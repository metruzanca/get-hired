package rating

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/metruzanca/get-hired/internal/domain"
	"github.com/metruzanca/get-hired/internal/openrouter"
	"github.com/metruzanca/get-hired/internal/store"
)

type fakeRater struct {
	rating openrouter.RateResult
	err    error
	calls  int
}

func (f *fakeRater) Rate(context.Context, openrouter.RateInput) (openrouter.RateResult, error) {
	f.calls++
	return f.rating, f.err
}

func workerTest(t *testing.T) (*store.Store, domain.Posting, *fakeRater, *Worker) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	src, err := st.AddSource(ctx, "test", "https://example.com", "Example")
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
	posting, err := st.GetPosting(ctx, res.NewIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	cfg := store.Settings{
		OpenRouterKey:   "key",
		OpenRouterModel: "test/model",
		Threshold:       65,
		AutoAdd:         true,
		ResumeJSON:      `{"basics":{"name":"Ada"}}`,
	}
	settings := func(context.Context) (store.Settings, error) { return cfg, nil }
	w := New(st, settings, 1)
	fake := &fakeRater{rating: openrouter.RateResult{
		Rating: domain.Rating{
			IsJobPosting: true,
			Score:        82,
			Verdict:      "strong_match",
			Summary:      "Good fit.",
			Extracted:    domain.Extracted{Company: "Acme", Role: "Senior Backend Engineer", TechStack: []string{"Go"}},
		},
		Usage: domain.Usage{PromptTokens: 10, CompletionTokens: 5, CostUSD: 0.001},
	}}
	w.newRater = func(store.Settings) Rater { return fake }
	return st, posting, fake, w
}

func TestDrainCreatesApplicationForGoodMatch(t *testing.T) {
	st, posting, fake, w := workerTest(t)
	ctx := context.Background()
	if err := w.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if fake.calls != 1 {
		t.Fatalf("calls = %d", fake.calls)
	}
	got, err := st.GetPosting(ctx, posting.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.RatingStatus != domain.RatingDone || got.Score == nil || *got.Score != 82 {
		t.Fatalf("posting = %+v", got)
	}
	apps, err := st.ListApplications(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(apps) != 1 || apps[0].Stage != domain.StageToApply {
		t.Fatalf("applications = %+v", apps)
	}
	if got.PromptTokens != 10 || got.CostUSD != 0.001 {
		t.Fatalf("usage = %+v", got)
	}
}

func TestDrainSkipsLowMatch(t *testing.T) {
	st, posting, fake, w := workerTest(t)
	fake.rating.Rating.Score = 20
	ctx := context.Background()
	if err := w.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	_ = posting
	apps, err := st.ListApplications(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(apps) != 0 {
		t.Fatalf("applications = %+v", apps)
	}
}

func TestDrainDoesNothingWithoutConfig(t *testing.T) {
	st, posting, fake, w := workerTest(t)
	w.settings = func(context.Context) (store.Settings, error) { return store.Settings{}, nil }
	ctx := context.Background()
	if err := w.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if fake.calls != 0 {
		t.Fatalf("calls = %d", fake.calls)
	}
	got, _ := st.GetPosting(ctx, posting.ID)
	if got.RatingStatus != domain.RatingPending {
		t.Fatalf("status = %q", got.RatingStatus)
	}
}

func TestDrainPausesOnRateLimit(t *testing.T) {
	st, posting, fake, w := workerTest(t)
	fake.err = &openrouter.RateLimitError{RetryAfter: time.Minute, Message: "slow down"}
	ctx := context.Background()
	if err := w.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if fake.calls != 1 {
		t.Fatalf("calls = %d", fake.calls)
	}
	got, _ := st.GetPosting(ctx, posting.ID)
	if got.RatingStatus != domain.RatingPending {
		t.Fatalf("status = %q", got.RatingStatus)
	}
	cfg, _ := st.LoadSettings(ctx)
	if !strings.Contains(cfg.RatingLastError, "slow down") {
		t.Fatalf("last error = %q", cfg.RatingLastError)
	}
}

func TestDrainStopsOnFatalError(t *testing.T) {
	st, posting, fake, w := workerTest(t)
	fake.err = &openrouter.APIError{Status: 401, Message: "invalid key"}
	ctx := context.Background()
	err := w.Drain(ctx)
	if err == nil {
		t.Fatal("expected an error")
	}
	var apiErr *openrouter.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error = %v", err)
	}
	got, _ := st.GetPosting(ctx, posting.ID)
	if got.RatingStatus != domain.RatingPending {
		t.Fatalf("status = %q", got.RatingStatus)
	}
	if !w.paused() {
		t.Fatal("worker should be paused after a fatal error")
	}
}

func TestDrainRecordsPerPostingFailure(t *testing.T) {
	st, posting, fake, w := workerTest(t)
	fake.err = errors.New("model returned nonsense")
	ctx := context.Background()
	if err := w.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetPosting(ctx, posting.ID)
	if got.RatingStatus != domain.RatingError {
		t.Fatalf("status = %q", got.RatingStatus)
	}
	if !strings.Contains(got.RatingError, "nonsense") {
		t.Fatalf("error = %q", got.RatingError)
	}
}

func TestWakeClearsFatal(t *testing.T) {
	_, _, _, w := workerTest(t)
	w.setFatal()
	if !w.paused() {
		t.Fatal("expected paused")
	}
	w.Wake()
	if w.paused() {
		t.Fatal("expected running after wake")
	}
}

func TestDrainStoresRawResponseOnFailure(t *testing.T) {
	st, posting, fake, w := workerTest(t)
	fake.err = &openrouter.ResponseError{
		Message:         "OpenRouter returned an empty response",
		Raw:             "partial model output",
		FinishReason:    "length",
		ReasoningTokens: 900,
	}
	ctx := context.Background()
	if err := w.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetPosting(ctx, posting.ID)
	if got.RatingStatus != domain.RatingError {
		t.Fatalf("status = %q", got.RatingStatus)
	}
	if got.RatingRaw != "partial model output" {
		t.Fatalf("raw = %q", got.RatingRaw)
	}
}
