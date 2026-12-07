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

func TestManualLeadAndRecruiter(t *testing.T) {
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
	leadID, err := st.CreateManualLead(ctx, domain.ManualLeadInput{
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
	lead, err := st.GetLead(ctx, leadID)
	if err != nil {
		t.Fatal(err)
	}
	if lead.SourcePlugin != domain.ManualPlugin || lead.SourceLabel != domain.ManualSourceLabel {
		t.Fatalf("source = %q/%q", lead.SourcePlugin, lead.SourceLabel)
	}
	if lead.Stage != domain.StageApplied || lead.Priority != domain.PriorityActive || !lead.PriorityLocked {
		t.Fatalf("lead = %+v", lead)
	}
	if lead.RatingStatus != domain.RatingPending {
		t.Fatalf("rating status = %q", lead.RatingStatus)
	}
	if lead.RecruiterID != recruiter.ID || lead.RecruiterName != "Alex Recruiter" {
		t.Fatalf("recruiter = %d %q", lead.RecruiterID, lead.RecruiterName)
	}
	if lead.CompanyID == 0 || lead.Company != "Acme" {
		t.Fatalf("company = %d %q", lead.CompanyID, lead.Company)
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
	if manual.LeadCount != 1 {
		t.Fatalf("manual source lead count = %d", manual.LeadCount)
	}

	detail, err := st.GetRecruiter(ctx, recruiter.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.LeadCount != 1 || detail.OpenCount != 1 || len(detail.Leads) != 1 {
		t.Fatalf("detail = %+v", detail)
	}
	if detail.Leads[0].LeadID != leadID || detail.Leads[0].SourceLabel != domain.ManualSourceLabel {
		t.Fatalf("leads = %+v", detail.Leads)
	}

	if err := st.SetLeadRecruiter(ctx, leadID, 0); err != nil {
		t.Fatal(err)
	}
	lead, err = st.GetLead(ctx, leadID)
	if err != nil {
		t.Fatal(err)
	}
	if lead.RecruiterID != 0 || lead.RecruiterName != "" {
		t.Fatalf("recruiter was not cleared: %+v", lead)
	}
	if err := st.SetLeadRecruiter(ctx, leadID, recruiter.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteRecruiter(ctx, recruiter.ID); err != nil {
		t.Fatal(err)
	}
	lead, err = st.GetLead(ctx, leadID)
	if err != nil {
		t.Fatal(err)
	}
	if lead.RecruiterID != 0 {
		t.Fatalf("delete did not clear recruiter: %+v", lead)
	}
}

func TestCreateManualLeadValidation(t *testing.T) {
	st, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	cases := []domain.ManualLeadInput{
		{Title: " "},
		{Title: "Role", Stage: "nope"},
		{Title: "Role", Priority: "nope"},
		{Title: "Role", RecruiterID: 99},
	}
	for _, in := range cases {
		if _, err := st.CreateManualLead(ctx, in); err == nil {
			t.Errorf("expected an error for %+v", in)
		}
	}
}

func TestManualLeadDefaultsPostedAt(t *testing.T) {
	st, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	before := time.Now().Add(-time.Minute)
	leadID, err := st.CreateManualLead(ctx, domain.ManualLeadInput{Title: "Role"})
	if err != nil {
		t.Fatal(err)
	}
	lead, err := st.GetLead(ctx, leadID)
	if err != nil {
		t.Fatal(err)
	}
	if lead.PostedAt.Before(before) {
		t.Fatalf("posted at = %s", lead.PostedAt)
	}
	if lead.Stage != domain.StageLead || lead.Priority != domain.PriorityBacklog {
		t.Fatalf("defaults = %q/%q", lead.Stage, lead.Priority)
	}
}
