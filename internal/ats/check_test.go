package ats

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/metruzanca/get-hired/internal/domain"
)

type rewriteTransport struct {
	target *url.URL
	base   http.RoundTripper
}

func (t rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	originalHost := clone.Host
	clone.URL.Scheme = t.target.Scheme
	clone.URL.Host = t.target.Host
	clone.Host = originalHost
	return t.base.RoundTrip(clone)
}

func fixtureChecker(t *testing.T, handler http.HandlerFunc) *Checker {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	target, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: rewriteTransport{target: target, base: srv.Client().Transport}}
	return NewChecker(client)
}

func TestResolveEmbeddedGreenhouseCanonical(t *testing.T) {
	c := fixtureChecker(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "acme.example" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `<html><head><link rel="canonical" href="https://job-boards.greenhouse.io/acme/jobs/123"></head></html>`)
	})
	ref, ok := c.ResolvePosting(context.Background(), domain.Posting{
		Links: []string{"https://acme.example/careers/apply"},
	})
	if !ok {
		t.Fatal("embedded greenhouse link was not resolved")
	}
	if ref.Provider != domain.ATSGreenhouse || ref.Board != "acme" || ref.JobID != "123" {
		t.Fatalf("ref = %+v", ref)
	}
}

func TestCheckGreenhouse(t *testing.T) {
	c := fixtureChecker(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "boards-api.greenhouse.io" || r.URL.Path != "/v1/boards/acme/jobs/123" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{
			"id": 123,
			"title": "Senior Go Engineer",
			"absolute_url": "https://job-boards.greenhouse.io/acme/jobs/123",
			"updated_at": "2026-12-01T10:00:00-05:00",
			"company_name": "Acme",
			"content": "&lt;div&gt;&lt;p&gt;Build things with Go and Postgres.&lt;/p&gt;&lt;/div&gt;",
			"location": {"name": "Remote - US"},
			"metadata": [{"name": "Location Type", "value": "Remote"}],
			"pay_input_ranges": [{"min_cents": 12000000, "max_cents": 15000000, "currency_type": "USD", "title": "US"}]
		}`)
	})
	posting, err := c.CheckRef(context.Background(), Ref{
		Provider: domain.ATSGreenhouse,
		Board:    "acme",
		JobID:    "123",
		URL:      "https://job-boards.greenhouse.io/acme/jobs/123",
	})
	if err != nil {
		t.Fatal(err)
	}
	if posting.Status != domain.ATSOpen {
		t.Fatalf("status = %q", posting.Status)
	}
	if posting.Title != "Senior Go Engineer" || posting.Company != "Acme" {
		t.Fatalf("posting = %+v", posting)
	}
	if posting.Workplace != "remote" || posting.Location != "Remote - US" {
		t.Fatalf("location = %+v", posting)
	}
	if posting.Salary != "$120000 - $150000" {
		t.Fatalf("salary = %q", posting.Salary)
	}
	if !strings.Contains(posting.Description, "Build things with Go and Postgres.") {
		t.Fatalf("description = %q", posting.Description)
	}
}

func TestCheckGreenhouseClosed(t *testing.T) {
	c := fixtureChecker(t, func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	posting, err := c.CheckRef(context.Background(), Ref{
		Provider: domain.ATSGreenhouse,
		Board:    "acme",
		JobID:    "123",
		URL:      "https://job-boards.greenhouse.io/acme/jobs/123",
	})
	if err != nil {
		t.Fatal(err)
	}
	if posting.Status != domain.ATSClosed {
		t.Fatalf("status = %q", posting.Status)
	}
}

func TestCheckAshbyBoard(t *testing.T) {
	c := fixtureChecker(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "api.ashbyhq.com" || r.URL.Path != "/posting-api/job-board/acme" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"jobs":[
			{"id":"abc","title":"Platform Engineer","location":"Remote - EU",
			 "workplaceType":"Remote","descriptionPlain":"Run the platform.",
			 "jobUrl":"https://jobs.ashbyhq.com/acme/abc",
			 "applyUrl":"https://jobs.ashbyhq.com/acme/abc/application",
			 "compensation":{"compensationTierSummary":"€90K – €120K"}}
		]}`)
	})
	posting, err := c.CheckRef(context.Background(), Ref{
		Provider: domain.ATSAshby,
		Board:    "acme",
		JobID:    "abc",
		URL:      "https://jobs.ashbyhq.com/acme/abc",
	})
	if err != nil {
		t.Fatal(err)
	}
	if posting.Status != domain.ATSOpen || posting.Title != "Platform Engineer" {
		t.Fatalf("posting = %+v", posting)
	}
	if posting.Workplace != "remote" || posting.Salary != "€90K – €120K" {
		t.Fatalf("posting = %+v", posting)
	}
}

func TestCheckAshbyUnlistedPage(t *testing.T) {
	c := fixtureChecker(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Host == "api.ashbyhq.com":
			fmt.Fprint(w, `{"jobs":[]}`)
		case r.Host == "jobs.ashbyhq.com":
			fmt.Fprint(w, `<html><body><script>
				window.__appData = {"organization":{"name":"Acme","hostedJobsPageSlug":"acme"},
				"posting":{"id":"hidden","title":"Staff Engineer","locationName":"Berlin",
				"workplaceType":"Hybrid","descriptionHtml":"<p>Posting the team.</p>",
				"compensationTierSummary":"€120K"}};
			</script></body></html>`)
		default:
			http.NotFound(w, r)
		}
	})
	posting, err := c.CheckRef(context.Background(), Ref{
		Provider: domain.ATSAshby,
		Board:    "acme",
		JobID:    "hidden",
		URL:      "https://jobs.ashbyhq.com/acme/hidden",
	})
	if err != nil {
		t.Fatal(err)
	}
	if posting.Status != domain.ATSOpen || posting.Title != "Staff Engineer" {
		t.Fatalf("posting = %+v", posting)
	}
	if posting.Company != "Acme" || posting.Workplace != "hybrid" {
		t.Fatalf("posting = %+v", posting)
	}
}

func TestCheckAshbyClosed(t *testing.T) {
	c := fixtureChecker(t, func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	posting, err := c.CheckRef(context.Background(), Ref{
		Provider: domain.ATSAshby,
		Board:    "acme",
		JobID:    "gone",
		URL:      "https://jobs.ashbyhq.com/acme/gone",
	})
	if err != nil {
		t.Fatal(err)
	}
	if posting.Status != domain.ATSClosed {
		t.Fatalf("status = %q", posting.Status)
	}
}

func TestCheckWorkday(t *testing.T) {
	c := fixtureChecker(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "acme.wd1.myworkdayjobs.com" || r.URL.Path != "/wday/cxs/acme/External/job/Remote/Engineer_R123" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"jobPostingInfo":{
			"title":"Backend Engineer",
			"jobDescription":"<p>Own the API.</p>",
			"location":"Remote, US",
			"additionalLocations":["Remote, CA"],
			"timeType":"Full time",
			"jobReqId":"R123",
			"externalUrl":"https://acme.wd1.myworkdayjobs.com/External/job/Remote/Engineer_R123",
			"remoteType":"Remote",
			"country":{"descriptor":"United States","id":"abc"},
			"canApply":true
		}}`)
	})
	posting, err := c.CheckRef(context.Background(), Ref{
		Provider:     domain.ATSWorkday,
		Host:         "acme.wd1.myworkdayjobs.com",
		Tenant:       "acme",
		Board:        "External",
		ExternalPath: "/job/Remote/Engineer_R123",
		JobID:        "R123",
		URL:          "https://acme.wd1.myworkdayjobs.com/External/job/Remote/Engineer_R123",
		ApplyURL:     "https://acme.wd1.myworkdayjobs.com/External/job/Remote/Engineer_R123/apply",
	})
	if err != nil {
		t.Fatal(err)
	}
	if posting.Status != domain.ATSOpen || posting.Title != "Backend Engineer" {
		t.Fatalf("posting = %+v", posting)
	}
	if posting.Location != "Remote, US; Remote, CA" {
		t.Fatalf("location = %q", posting.Location)
	}
	if posting.Workplace != "remote" {
		t.Fatalf("workplace = %q", posting.Workplace)
	}
	if !strings.Contains(posting.Description, "Own the API.") {
		t.Fatalf("description = %q", posting.Description)
	}
}

func TestCheckWorkdayClosed(t *testing.T) {
	c := fixtureChecker(t, func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	posting, err := c.CheckRef(context.Background(), Ref{
		Provider:     domain.ATSWorkday,
		Host:         "acme.wd1.myworkdayjobs.com",
		Tenant:       "acme",
		Board:        "External",
		ExternalPath: "/job/Remote/Engineer_R123",
		JobID:        "R123",
		URL:          "https://acme.wd1.myworkdayjobs.com/External/job/Remote/Engineer_R123",
	})
	if err != nil {
		t.Fatal(err)
	}
	if posting.Status != domain.ATSClosed {
		t.Fatalf("status = %q", posting.Status)
	}
}
