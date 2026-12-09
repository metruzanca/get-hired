package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/metruzanca/get-hired/internal/domain"
	"github.com/metruzanca/get-hired/internal/store"
)

const importExtraction = `{
  "is_job_post": true,
  "reason": "Recruiter describes a specific role.",
  "recruiter": {
    "name": "Stephanie Blaszkowiak",
    "agency": "Blackhawk Talent",
    "email": "stephanie@blackhawktalent.com",
    "phone": "912-406-2874",
    "url": "https://www.blackhawktalent.com",
    "notes": "CEO at Blackhawk Talent"
  },
  "posting": {
    "title": "Founding Engineer",
    "company": "",
    "role": "Founding Engineer",
    "location": "",
    "workplace": "unknown",
    "salary": "$175K-$250K + Equity",
    "url": ""
  }
}`

func TestImportRecruiterMessage(t *testing.T) {
	a, st := testApp(t)
	ctx := context.Background()
	if err := st.SaveSettings(ctx, store.Settings{
		OpenRouterKey: "test-key", OpenRouterModel: "test/model",
		Threshold: 65, AutoAdd: true,
	}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var req struct {
			Model string `json:"model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		if req.Model != "test/model" {
			t.Errorf("model = %q", req.Model)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":` + quoteJSON(importExtraction) + `}}]}`))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("GH_OPENROUTER_BASE_URL", srv.URL)

	message := "Hi Sam, I have a Founding Engineer role in mind."
	result, err := a.ImportRecruiterMessage(ctx, message)
	if err != nil {
		t.Fatal(err)
	}
	if !result.PostingCreated || !result.RecruiterCreated {
		t.Fatalf("result = %+v", result)
	}
	if result.Company != "" {
		t.Fatalf("company = %q, want empty", result.Company)
	}

	posting, err := st.GetPosting(ctx, result.PostingID)
	if err != nil {
		t.Fatal(err)
	}
	if posting.Title != "Founding Engineer" {
		t.Fatalf("title = %q", posting.Title)
	}
	if posting.Company != "" || posting.CompanyID != 0 {
		t.Fatalf("unknown company was stored: %+v", posting)
	}
	if posting.Author != "Stephanie Blaszkowiak" {
		t.Fatalf("author = %q", posting.Author)
	}
	if posting.Body != message {
		t.Fatalf("body = %q", posting.Body)
	}
	if posting.RecruiterName != "Stephanie Blaszkowiak" || posting.RecruiterAgency != "Blackhawk Talent" {
		t.Fatalf("recruiter = %q / %q", posting.RecruiterName, posting.RecruiterAgency)
	}
	if posting.RatingStatus != domain.RatingPending {
		t.Fatalf("rating status = %q", posting.RatingStatus)
	}

	again, err := a.ImportRecruiterMessage(ctx, message)
	if err != nil {
		t.Fatal(err)
	}
	if again.PostingCreated || again.PostingID != result.PostingID {
		t.Fatalf("duplicate import = %+v", again)
	}
	if calls != 1 {
		t.Fatalf("AI calls = %d, want 1", calls)
	}
}

func TestUpdatePostingQueuesRating(t *testing.T) {
	a, st := testApp(t)
	ctx := context.Background()
	id, err := a.CreateManualPosting(ctx, domain.ManualPostingInput{
		Title: "Backend Engineer",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdatePosting(ctx, id, domain.PostingUpdate{
		Title: "Backend Engineer", Company: "Acme", Role: "Backend Engineer",
		URL: "https://jobs.ashbyhq.com/acme/one",
	}); err != nil {
		t.Fatal(err)
	}
	detail, err := a.UpdatePosting(ctx, id, domain.PostingUpdate{
		Title:     "Backend Engineer",
		Company:   "",
		Role:      "Backend Engineer",
		Workplace: "remote",
		Body:      "A filled-in description.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if detail.Company != "" {
		t.Fatalf("detail company = %q", detail.Company)
	}
	if detail.Body != "A filled-in description." {
		t.Fatalf("detail body = %q", detail.Body)
	}
	posting, err := st.GetPosting(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if posting.RatingStatus != domain.RatingPending {
		t.Fatalf("rating status = %q", posting.RatingStatus)
	}
	if posting.CompanyID != 0 {
		t.Fatalf("company id = %d", posting.CompanyID)
	}
}

func TestCleanCompanyName(t *testing.T) {
	for _, in := range []string{"", "Confidential", "a startup", "Undisclosed", "N/A"} {
		if got := cleanCompanyName(in); got != "" {
			t.Errorf("cleanCompanyName(%q) = %q, want empty", in, got)
		}
	}
	if got := cleanCompanyName("Acme"); got != "Acme" {
		t.Errorf("cleanCompanyName(Acme) = %q", got)
	}
}

func quoteJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
