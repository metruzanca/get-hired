package store

import (
	"context"
	"testing"
	"time"

	"github.com/metruzanca/get-hired/internal/domain"
)

func TestRecruiterCRUD(t *testing.T) {
	st, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	first, err := st.CreateRecruiter(ctx, domain.RecruiterInput{
		Name: "Jane Doe", Agency: "Acme Staffing", Email: "jane@example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !first.Created || first.ID == 0 {
		t.Fatalf("first = %+v", first)
	}
	again, err := st.CreateRecruiter(ctx, domain.RecruiterInput{
		Name: "jane  doe", Agency: "Acme Staffing, Inc.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if again.Created || again.ID != first.ID {
		t.Fatalf("again = %+v", again)
	}
	other, err := st.CreateRecruiter(ctx, domain.RecruiterInput{
		Name: "Jane Doe", Agency: "Globex Recruiting",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !other.Created || other.ID == first.ID {
		t.Fatalf("other = %+v", other)
	}

	if err := st.SaveRecruiter(ctx, first.ID, domain.RecruiterInput{
		Name: "Jane Doe", Agency: "Acme Staffing", Email: "new@example.com",
		Phone: "555-0100", URL: "https://linkedin.example/jane", Notes: "Met at a meetup.",
	}); err != nil {
		t.Fatal(err)
	}
	detail, err := st.GetRecruiter(ctx, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Email != "new@example.com" || detail.Phone != "555-0100" || detail.Notes == "" {
		t.Fatalf("detail = %+v", detail)
	}

	list, err := st.ListRecruiters(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("list = %+v", list)
	}

	if err := st.DeleteRecruiter(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetRecruiter(ctx, other.ID); err == nil {
		t.Fatal("deleted recruiter still exists")
	}
}

func TestManualPostingAndRecruiter(t *testing.T) {
	st, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	recruiter, err := st.CreateRecruiter(ctx, domain.RecruiterInput{
		Name: "Alex Recruiter", Agency: "Talent Co",
	})
	if err != nil {
		t.Fatal(err)
	}
	postingID, err := st.CreateManualPosting(ctx, domain.ManualPostingInput{
		Title:       "Staff Backend Engineer",
		Company:     "Acme",
		Role:        "Staff Engineer",
		Location:    "Remote",
		Workplace:   "remote",
		Salary:      "$180k",
		URL:         "https://jobs.ashbyhq.com/acme/abc",
		Body:        "Build the platform.",
		RecruiterID: recruiter.ID,
		Stage:       domain.StageApplied,
		Priority:    domain.PriorityActive,
	})
	if err != nil {
		t.Fatal(err)
	}
	posting, err := st.GetPosting(ctx, postingID)
	if err != nil {
		t.Fatal(err)
	}
	if posting.SourcePlugin != domain.ManualPlugin || posting.SourceLabel != domain.ManualSourceLabel {
		t.Fatalf("source = %q/%q", posting.SourcePlugin, posting.SourceLabel)
	}
	if posting.Stage != domain.StageApplied || posting.Priority != domain.PriorityActive || !posting.PriorityLocked {
		t.Fatalf("posting = %+v", posting)
	}
	if posting.RatingStatus != domain.RatingPending {
		t.Fatalf("rating status = %q", posting.RatingStatus)
	}
	if posting.RecruiterID != recruiter.ID || posting.RecruiterName != "Alex Recruiter" {
		t.Fatalf("recruiter = %d %q", posting.RecruiterID, posting.RecruiterName)
	}
	if posting.CompanyID == 0 || posting.Company != "Acme" {
		t.Fatalf("company = %d %q", posting.CompanyID, posting.Company)
	}

	sources, err := st.ListSources(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var manual *domain.Source
	for i := range sources {
		if sources[i].Plugin == domain.ManualPlugin {
			manual = &sources[i]
		}
	}
	if manual == nil {
		t.Fatal("manual source is missing from ListSources")
	}
	if manual.Enabled {
		t.Fatal("manual source should be disabled")
	}
	if manual.PostingCount != 1 {
		t.Fatalf("manual source posting count = %d", manual.PostingCount)
	}

	detail, err := st.GetRecruiter(ctx, recruiter.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.PostingCount != 1 || detail.OpenCount != 1 || len(detail.Postings) != 1 {
		t.Fatalf("detail = %+v", detail)
	}
	if detail.Postings[0].PostingID != postingID || detail.Postings[0].SourceLabel != domain.ManualSourceLabel {
		t.Fatalf("postings = %+v", detail.Postings)
	}

	if err := st.SetPostingRecruiter(ctx, postingID, 0); err != nil {
		t.Fatal(err)
	}
	posting, err = st.GetPosting(ctx, postingID)
	if err != nil {
		t.Fatal(err)
	}
	if posting.RecruiterID != 0 || posting.RecruiterName != "" {
		t.Fatalf("recruiter was not cleared: %+v", posting)
	}
	if err := st.SetPostingRecruiter(ctx, postingID, recruiter.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteRecruiter(ctx, recruiter.ID); err != nil {
		t.Fatal(err)
	}
	posting, err = st.GetPosting(ctx, postingID)
	if err != nil {
		t.Fatal(err)
	}
	if posting.RecruiterID != 0 {
		t.Fatalf("delete did not clear recruiter: %+v", posting)
	}
}

func TestCreateManualPostingValidation(t *testing.T) {
	st, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	cases := []domain.ManualPostingInput{
		{Title: " "},
		{Title: "Role", Stage: "nope"},
		{Title: "Role", Priority: "nope"},
		{Title: "Role", RecruiterID: 99},
	}
	for _, in := range cases {
		if _, err := st.CreateManualPosting(ctx, in); err == nil {
			t.Errorf("expected an error for %+v", in)
		}
	}
}

func TestManualPostingDefaultsPostedAt(t *testing.T) {
	st, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	before := time.Now().Add(-time.Minute)
	postingID, err := st.CreateManualPosting(ctx, domain.ManualPostingInput{Title: "Role"})
	if err != nil {
		t.Fatal(err)
	}
	posting, err := st.GetPosting(ctx, postingID)
	if err != nil {
		t.Fatal(err)
	}
	if posting.PostedAt.Before(before) {
		t.Fatalf("posted at = %s", posting.PostedAt)
	}
	if posting.Stage != domain.StageNew || posting.Priority != domain.PriorityBacklog {
		t.Fatalf("defaults = %q/%q", posting.Stage, posting.Priority)
	}
}
