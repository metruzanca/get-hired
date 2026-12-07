package openrouter

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/metruzanca/get-hired/internal/domain"
)

const goodRating = `{
  "is_job_posting": true,
  "score": 82,
  "verdict": "strong_match",
  "summary": "Strong backend fit with Go and Postgres experience.",
  "extracted": {
    "company": "Acme",
    "role": "Backend Engineer",
    "location": "Remote (US)",
    "workplace": "remote",
    "salary": "$150k-$180k",
    "seniority": "senior",
    "tech_stack": ["Go", "Postgres"],
    "visa": "not mentioned"
  },
  "strengths": ["Go", "Postgres"],
  "gaps": ["No Kubernetes"],
  "red_flags": []
}`

func testClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c := New("test-key", "test/model")
	c.BaseURL = srv.URL
	return c
}

func TestRateParsesStructuredResponse(t *testing.T) {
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
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":` + strconvQuote(goodRating) + `}}],"usage":{"prompt_tokens":120,"completion_tokens":80,"cost":0.0004}}`))
	})
	res, err := c.Rate(context.Background(), RateInput{
		ResumeJSON: `{"basics":{"name":"Ada"}}`,
		Posting: domain.Posting{
			SourcePlugin: "hn-whoishiring",
			Title:        "Acme | Backend Engineer",
			Body:         "Go and Postgres.",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !sawSchema {
		t.Error("request did not ask for a JSON schema")
	}
	if res.Rating.Score != 82 || res.Rating.Extracted.Company != "Acme" {
		t.Fatalf("rating = %+v", res.Rating)
	}
	if res.Usage.PromptTokens != 120 || res.Usage.CompletionTokens != 80 {
		t.Fatalf("usage = %+v", res.Usage)
	}
	if res.Usage.CostUSD != 0.0004 {
		t.Fatalf("cost = %v", res.Usage.CostUSD)
	}
}

func TestRateAcceptsFencedJSON(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		content := "```json\n" + goodRating + "\n```"
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":` + strconvQuote(content) + `}}]}`))
	})
	res, err := c.Rate(context.Background(), RateInput{ResumeJSON: `{"basics":{}}`})
	if err != nil {
		t.Fatal(err)
	}
	if res.Rating.Score != 82 {
		t.Fatalf("score = %d", res.Rating.Score)
	}
}

func TestRateFallsBackWhenSchemaRejected(t *testing.T) {
	attempts := 0
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts == 1 {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"response_format is not supported by this model"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":` + strconvQuote(goodRating) + `}}]}`))
	})
	res, err := c.Rate(context.Background(), RateInput{ResumeJSON: `{"basics":{}}`})
	if err != nil {
		t.Fatal(err)
	}
	if attempts != 2 {
		t.Fatalf("attempts = %d", attempts)
	}
	if res.Rating.Score != 82 {
		t.Fatalf("score = %d", res.Rating.Score)
	}
}

func TestNotAJobIsClamped(t *testing.T) {
	content := strings.Replace(goodRating, `"is_job_posting": true`, `"is_job_posting": false`, 1)
	content = strings.Replace(content, `"score": 82`, `"score": 80`, 1)
	content = strings.Replace(content, `"verdict": "strong_match"`, `"verdict": "strong_match"`, 1)
	r, err := parseRating(content)
	if err != nil {
		t.Fatal(err)
	}
	if r.Score != 20 || r.Verdict != "not_a_job" {
		t.Fatalf("rating = %+v", r)
	}
}

func TestRateReportsHTTPError(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid key"}}`))
	})
	_, err := c.Rate(context.Background(), RateInput{ResumeJSON: `{"basics":{}}`})
	if err == nil || !strings.Contains(err.Error(), "invalid key") {
		t.Fatalf("error = %v", err)
	}
}

func TestCheckKey(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/key" {
			t.Fatalf("path = %q", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"data":{"label":"sam","usage":1.25,"limit":10,"is_free_tier":false}}`))
	})
	info, err := c.CheckKey(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if info.Label != "sam" || info.Usage != 1.25 || info.Limit != 10 {
		t.Fatalf("info = %+v", info)
	}
}

func strconvQuote(s string) string {
	data, _ := json.Marshal(s)
	return string(data)
}

func TestRateRetriesEmptyReasoningResponse(t *testing.T) {
	calls := 0
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		if calls == 1 {
			if req.MaxTokens != 4096 {
				t.Errorf("first max_tokens = %d", req.MaxTokens)
			}
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":""},"finish_reason":"length"}],"usage":{"completion_tokens":900,"completion_tokens_details":{"reasoning_tokens":900}}}`))
			return
		}
		if req.MaxTokens != 8192 {
			t.Errorf("retry max_tokens = %d", req.MaxTokens)
		}
		if req.Reasoning == nil || req.Reasoning.Enabled {
			t.Errorf("retry reasoning = %+v", req.Reasoning)
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":` + strconvQuote(goodRating) + `},"finish_reason":"stop"}]}`))
	})
	res, err := c.Rate(context.Background(), RateInput{ResumeJSON: `{"basics":{"name":"Ada"}}`})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("calls = %d", calls)
	}
	if res.Rating.Score != 82 {
		t.Fatalf("score = %d", res.Rating.Score)
	}
}

func TestRateRetriesTruncatedJSON(t *testing.T) {
	calls := 0
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"is_job_posting\": true, \"score\": 82"},"finish_reason":"length"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":` + strconvQuote(goodRating) + `},"finish_reason":"stop"}]}`))
	})
	if _, err := c.Rate(context.Background(), RateInput{ResumeJSON: `{"basics":{"name":"Ada"}}`}); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("calls = %d", calls)
	}
}

func TestRateReturnsResponseErrorAfterRetry(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":""},"finish_reason":"length"}],"usage":{"completion_tokens_details":{"reasoning_tokens":900}}}`))
	})
	_, err := c.Rate(context.Background(), RateInput{ResumeJSON: `{"basics":{"name":"Ada"}}`})
	if err == nil {
		t.Fatal("expected an error")
	}
	var respErr *ResponseError
	if !errors.As(err, &respErr) {
		t.Fatalf("error = %v", err)
	}
	if respErr.FinishReason != "length" || respErr.ReasoningTokens != 900 {
		t.Fatalf("response error = %+v", respErr)
	}
}

func TestRateDropsReasoningWhenRejected(t *testing.T) {
	calls := 0
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		switch calls {
		case 1:
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":""},"finish_reason":"length"}]}`))
		case 2:
			if req.Reasoning == nil {
				t.Error("second call should try to disable reasoning")
			}
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"reasoning is not supported by this model"}}`))
		default:
			if req.Reasoning != nil {
				t.Errorf("third call should omit reasoning, got %+v", req.Reasoning)
			}
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":` + strconvQuote(goodRating) + `},"finish_reason":"stop"}]}`))
		}
	})
	if _, err := c.Rate(context.Background(), RateInput{ResumeJSON: `{"basics":{"name":"Ada"}}`}); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("calls = %d", calls)
	}
}
