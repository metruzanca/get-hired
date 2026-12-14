package store

import (
	"context"
	"testing"

	"github.com/metruzanca/get-hired/internal/domain"
)

func TestManualPostingExternalIDAndAuthor(t *testing.T) {
	st, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	id, err := st.CreateManualPosting(ctx, domain.ManualPostingInput{
		ExternalID: "import-abc",
		Title:      "Founding Engineer",
		Body:       "Recruiter message",
		Author:     "Stephanie Blaszkowiak",
	})
	if err != nil {
		t.Fatal(err)
	}
	posting, err := st.GetPosting(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if posting.ExternalID != "import-abc" {
		t.Fatalf("external id = %q", posting.ExternalID)
	}
	if posting.Author != "Stephanie Blaszkowiak" {
		t.Fatalf("author = %q", posting.Author)
	}
	if posting.Company != "" || posting.CompanyID != 0 {
		t.Fatalf("unknown company should stay empty: %+v", posting)
	}

	found, ok, err := st.FindManualPostingByExternalID(ctx, "import-abc")
	if err != nil {
		t.Fatal(err)
	}
	if !ok || found != id {
		t.Fatalf("find = %d %t", found, ok)
	}

	again, err := st.CreateManualPosting(ctx, domain.ManualPostingInput{
		ExternalID: "import-abc",
		Title:      "Duplicate",
	})
	if err != nil {
		t.Fatal(err)
	}
	if again != id {
		t.Fatalf("duplicate insert returned %d, want %d", again, id)
	}
}

func TestUpdatePostingClearsCompanyAndATS(t *testing.T) {
	st, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	id, err := st.CreateManualPosting(ctx, domain.ManualPostingInput{
		Title:   "Backend Engineer",
		Company: "Acme",
		URL:     "https://jobs.ashbyhq.com/acme/one",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.ExecContext(ctx,
		`UPDATE postings SET rating_status = ?, score = 80,
		 ats_provider = 'ashby', ats_job_id = 'one', ats_status = 'open'
		 WHERE id = ?`, domain.RatingDone, id,
	); err != nil {
		t.Fatal(err)
	}

	urlChanged, err := st.UpdatePosting(ctx, id, domain.PostingUpdate{
		Title:     "Backend Engineer",
		Company:   "",
		Role:      "Backend Engineer",
		Workplace: "remote",
		Salary:    "$180k",
		URL:       "https://jobs.ashbyhq.com/acme/two",
		Body:      "A real description.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !urlChanged {
		t.Fatal("url change was not reported")
	}
	posting, err := st.GetPosting(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if posting.Company != "" || posting.CompanyID != 0 {
		t.Fatalf("company was not cleared: %+v", posting)
	}
	if posting.ATSProvider != "" || posting.ATSJobID != "" || posting.ATSStatus != "" {
		t.Fatalf("ATS data was not cleared: %+v", posting)
	}
	if posting.RatingStatus != domain.RatingPending {
		t.Fatalf("rating status = %q", posting.RatingStatus)
	}
	if posting.Workplace != "remote" || posting.Salary != "$180k" {
		t.Fatalf("posting = %+v", posting)
	}
}

func createPastedPosting(t *testing.T, st *Store, title string) int64 {
	t.Helper()
	id, err := st.CreateManualPosting(context.Background(), domain.ManualPostingInput{
		ExternalID:       "paste-test",
		Title:            title,
		TitlePlaceholder: true,
		Body:             "Acme is hiring a Senior Backend Engineer. Remote. $180k. https://jobs.ashbyhq.com/acme/one",
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestPasteRatingFillsFieldsAndNamesTitle(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	id := createPastedPosting(t, st, "Pasted posting - amber-heron")
	if err := st.CompleteRating(ctx, id, domain.Rating{
		IsJobPosting: true,
		Score:        88,
		Verdict:      "strong_match",
		Summary:      "Great fit.",
		Extracted: domain.Extracted{
			Company:   "Acme",
			Role:      "Senior Backend Engineer",
			Location:  "Remote - US",
			Workplace: "remote",
			Salary:    "$180k",
			URL:       "https://jobs.ashbyhq.com/acme/one",
			TechStack: []string{"Go"},
		},
	}, "raw", "test/model", domain.Usage{}, false, 65); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetPosting(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Acme - Senior Backend Engineer" {
		t.Fatalf("title = %q", got.Title)
	}
	if got.TitlePlaceholder {
		t.Fatal("title is still a placeholder")
	}
	if got.Company != "Acme" || got.Role != "Senior Backend Engineer" ||
		got.Location != "Remote - US" || got.Workplace != "remote" ||
		got.Salary != "$180k" || got.URL != "https://jobs.ashbyhq.com/acme/one" {
		t.Fatalf("fields not filled: %+v", got)
	}
	if got.CompanyID == 0 {
		t.Fatal("company was not linked")
	}
}

func TestPasteRatingUsesRoleWhenCompanyUnknown(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	id := createPastedPosting(t, st, "Pasted posting - calm-otter")
	if err := st.CompleteRating(ctx, id, domain.Rating{
		IsJobPosting: true,
		Score:        70,
		Verdict:      "good_match",
		Extracted:    domain.Extracted{Role: "Founding Engineer"},
	}, "raw", "test/model", domain.Usage{}, false, 65); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetPosting(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Founding Engineer" || got.TitlePlaceholder {
		t.Fatalf("title = %q placeholder=%t", got.Title, got.TitlePlaceholder)
	}
}

func TestPasteRatingKeepsPlaceholderForNonJob(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	id := createPastedPosting(t, st, "Pasted posting - swift-wren")
	if err := st.CompleteRating(ctx, id, domain.Rating{
		IsJobPosting: false,
		Score:        0,
		Verdict:      "not_a_job",
		Extracted:    domain.Extracted{Company: "Noise", Role: "Noise"},
	}, "raw", "test/model", domain.Usage{}, false, 65); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetPosting(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Pasted posting - swift-wren" || !got.TitlePlaceholder {
		t.Fatalf("title = %q placeholder=%t", got.Title, got.TitlePlaceholder)
	}
	if got.Company != "" || got.Role != "" {
		t.Fatalf("non-job fields were filled: %+v", got)
	}
}

func TestRatingKeepsManualFieldsAndTitle(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	id := createPastedPosting(t, st, "Pasted posting - lucky-lark")
	if _, err := st.UpdatePosting(ctx, id, domain.PostingUpdate{
		Title:   "My own title",
		Company: "Correct Co",
		Body:    "Acme is hiring a Senior Backend Engineer. Remote. $180k.",
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.CompleteRating(ctx, id, domain.Rating{
		IsJobPosting: true,
		Score:        75,
		Verdict:      "good_match",
		Extracted: domain.Extracted{
			Company:   "Wrong Co",
			Role:      "Senior Backend Engineer",
			Location:  "Remote",
			Workplace: "remote",
			Salary:    "$180k",
			URL:       "https://jobs.ashbyhq.com/acme/one",
		},
	}, "raw", "test/model", domain.Usage{}, false, 65); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetPosting(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "My own title" || got.TitlePlaceholder {
		t.Fatalf("title = %q placeholder=%t", got.Title, got.TitlePlaceholder)
	}
	if got.Company != "Correct Co" {
		t.Fatalf("company = %q", got.Company)
	}
	if got.Role != "Senior Backend Engineer" || got.Location != "Remote" ||
		got.Workplace != "remote" || got.Salary != "$180k" ||
		got.URL != "https://jobs.ashbyhq.com/acme/one" {
		t.Fatalf("ai fields not filled: %+v", got)
	}
	if got.CompanyID == 0 {
		t.Fatal("manual company was not linked")
	}
}

func TestClearedManualFieldIsNotRefilledByRating(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	id := createPastedPosting(t, st, "Pasted posting - warm-finch")
	if err := st.CompleteRating(ctx, id, domain.Rating{
		IsJobPosting: true,
		Score:        70,
		Verdict:      "good_match",
		Extracted:    domain.Extracted{Role: "Engineer", Salary: "$100k"},
	}, "raw", "test/model", domain.Usage{}, false, 65); err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetPosting(ctx, id)
	if _, err := st.UpdatePosting(ctx, id, domain.PostingUpdate{
		Title:  got.Title,
		Role:   got.Role,
		Salary: "",
		Body:   got.Body,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.CompleteRating(ctx, id, domain.Rating{
		IsJobPosting: true,
		Score:        70,
		Verdict:      "good_match",
		Extracted:    domain.Extracted{Role: "Engineer", Salary: "$100k"},
	}, "raw", "test/model", domain.Usage{}, false, 65); err != nil {
		t.Fatal(err)
	}
	got, _ = st.GetPosting(ctx, id)
	if got.Salary != "" {
		t.Fatalf("cleared salary was refilled: %q", got.Salary)
	}
}
