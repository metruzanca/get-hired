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
