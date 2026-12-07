package ats

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/metruzanca/get-hired/internal/domain"
	"github.com/metruzanca/get-hired/internal/store"
)

type fakeChecker struct {
	calls int
	fn    func(domain.Posting) (domain.ATSPosting, error)
}

func (f *fakeChecker) CheckPosting(_ context.Context, posting domain.Posting) (domain.ATSPosting, error) {
	f.calls++
	return f.fn(posting)
}

func testWorkerStore(t *testing.T) (*store.Store, int64) {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	src, err := st.AddSource(ctx, "test", "https://example.com/jobs", "Example")
	if err != nil {
		t.Fatal(err)
	}
	return st, src.ID
}

func TestWorkerChecksAndMarksNoLink(t *testing.T) {
	st, sourceID := testWorkerStore(t)
	ctx := context.Background()
	res, err := st.UpsertPostings(ctx, sourceID, []domain.PostingInput{
		{ExternalID: "1", Title: "Engineer", Links: []string{"https://jobs.ashbyhq.com/acme/abc"}},
		{ExternalID: "2", Title: "Writer", Links: []string{"https://example.com/blog"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	checker := &fakeChecker{fn: func(posting domain.Posting) (domain.ATSPosting, error) {
		if posting.ExternalID == "1" {
			return domain.ATSPosting{
				Provider: domain.ATSAshby,
				JobID:    "abc",
				URL:      "https://jobs.ashbyhq.com/acme/abc",
				ApplyURL: "https://jobs.ashbyhq.com/acme/abc/application",
				Status:   domain.ATSOpen,
				Title:    "Platform Engineer",
			}, nil
		}
		return domain.ATSPosting{}, ErrNoLink
	}}
	w := New(st, checker)
	if err := w.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if checker.calls != 2 {
		t.Fatalf("calls = %d", checker.calls)
	}
	first, err := st.GetPosting(ctx, res.NewIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	if first.ATSStatus != domain.ATSOpen || first.ATSProvider != domain.ATSAshby || first.ATSJobID != "abc" {
		t.Fatalf("first = %+v", first)
	}
	if first.ATSTitle != "Platform Engineer" {
		t.Fatalf("first title = %q", first.ATSTitle)
	}
	second, err := st.GetPosting(ctx, res.NewIDs[1])
	if err != nil {
		t.Fatal(err)
	}
	if second.ATSStatus != domain.ATSNone {
		t.Fatalf("second status = %q", second.ATSStatus)
	}
}

func TestWorkerRecordsFailure(t *testing.T) {
	st, sourceID := testWorkerStore(t)
	ctx := context.Background()
	res, err := st.UpsertPostings(ctx, sourceID, []domain.PostingInput{{
		ExternalID: "1",
		Title:      "Engineer",
		Links:      []string{"https://jobs.ashbyhq.com/acme/abc"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	checker := &fakeChecker{fn: func(domain.Posting) (domain.ATSPosting, error) {
		return domain.ATSPosting{
			Provider: domain.ATSAshby,
			JobID:    "abc",
			URL:      "https://jobs.ashbyhq.com/acme/abc",
		}, errors.New("upstream exploded")
	}}
	w := New(st, checker)
	if err := w.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	posting, err := st.GetPosting(ctx, res.NewIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	if posting.ATSStatus != domain.ATSError {
		t.Fatalf("status = %q", posting.ATSStatus)
	}
	if posting.ATSError != "upstream exploded" || posting.ATSJobID != "abc" {
		t.Fatalf("posting = %+v", posting)
	}
}

func TestWorkerHonorsRecheckTTL(t *testing.T) {
	st, sourceID := testWorkerStore(t)
	ctx := context.Background()
	_, err := st.UpsertPostings(ctx, sourceID, []domain.PostingInput{{
		ExternalID: "1",
		Title:      "Engineer",
		Links:      []string{"https://jobs.ashbyhq.com/acme/abc"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	checker := &fakeChecker{fn: func(domain.Posting) (domain.ATSPosting, error) {
		return domain.ATSPosting{Provider: domain.ATSAshby, JobID: "abc", Status: domain.ATSOpen}, nil
	}}
	w := New(st, checker)
	w.recheck = time.Hour
	if err := w.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if checker.calls != 1 {
		t.Fatalf("calls = %d", checker.calls)
	}
	if err := w.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if checker.calls != 1 {
		t.Fatalf("fresh result was checked again, calls = %d", checker.calls)
	}
	if _, err := w.QueueAll(ctx); err != nil {
		t.Fatal(err)
	}
	if err := w.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if checker.calls != 2 {
		t.Fatalf("queued result was not checked, calls = %d", checker.calls)
	}
}
