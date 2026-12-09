package openrouter

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

const goodExtraction = `{
  "is_job_post": true,
  "reason": "A recruiter describes a specific founding engineer role.",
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

func TestExtractMessageParsesWithheldCompany(t *testing.T) {
	var sawSchema bool
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("authorization = %q", got)
		}
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		sawSchema = req.ResponseFormat != nil && req.ResponseFormat.Type == "json_schema"
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":` + strconvQuote(goodExtraction) + `}}]}`))
	})
	out, err := c.ExtractMessage(context.Background(), "Hi Sam, ...")
	if err != nil {
		t.Fatal(err)
	}
	if !sawSchema {
		t.Error("request did not ask for a JSON schema")
	}
	if !out.IsJobPost {
		t.Error("is_job_post = false")
	}
	if out.Posting.Company != "" {
		t.Errorf("company = %q, want empty for a withheld employer", out.Posting.Company)
	}
	if out.Recruiter.Agency != "Blackhawk Talent" {
		t.Errorf("agency = %q", out.Recruiter.Agency)
	}
	if out.Posting.Title != "Founding Engineer" || out.Posting.Salary != "$175K-$250K + Equity" {
		t.Errorf("posting = %+v", out.Posting)
	}
}

func TestExtractMessageRejectsMissingKey(t *testing.T) {
	c := New("", "test/model")
	if _, err := c.ExtractMessage(context.Background(), "hello"); err == nil {
		t.Fatal("expected an error without an API key")
	}
}

func TestParseExtractionNotAJob(t *testing.T) {
	out, err := parseExtraction(`{"is_job_post":false,"reason":"Thanks for connecting.","recruiter":{"name":"Pat","agency":"","email":"","phone":"","url":"","notes":""},"posting":{"title":"","company":"","role":"","location":"","workplace":"unknown","salary":"","url":""}}`)
	if err != nil {
		t.Fatal(err)
	}
	if out.IsJobPost || out.Reason != "Thanks for connecting." {
		t.Fatalf("extraction = %+v", out)
	}
}
