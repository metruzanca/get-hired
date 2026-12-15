package openrouter

import (
	"strings"
	"testing"

	"github.com/metruzanca/get-hired/internal/domain"
)

func TestBuildPromptIncludesMatchingNotes(t *testing.T) {
	system, prompt := buildPrompt(RateInput{
		ResumeJSON:    `{"basics":{"name":"Ada"}}`,
		MatchingNotes: "Side projects: built a Rust job queue and ran a Kubernetes homelab.",
		Preferences:   "Remote US",
		Posting: domain.Posting{
			SourcePlugin: "manual",
			Title:        "Platform Engineer",
			Body:         "Build Go services.",
		},
	})
	if !strings.Contains(system, "matching notes") || !strings.Contains(system, "count as evidence") {
		t.Fatalf("system prompt does not explain matching notes:\n%s", system)
	}
	for _, want := range []string{
		"CANDIDATE MATCHING NOTES:",
		"built a Rust job queue and ran a Kubernetes homelab",
		"CANDIDATE PREFERENCES:",
		"Remote US",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing %q:\n%s", want, prompt)
		}
	}
}

func TestBuildPromptHandlesEmptyMatchingNotes(t *testing.T) {
	_, prompt := buildPrompt(RateInput{
		ResumeJSON: `{"basics":{"name":"Ada"}}`,
		Posting:    domain.Posting{Title: "Engineer", Body: "Build things."},
	})
	if !strings.Contains(prompt, "CANDIDATE MATCHING NOTES:\nNone provided.") {
		t.Fatalf("empty matching notes were not handled:\n%s", prompt)
	}
}

func TestBuildPromptKeepsPostingDetailsPostingFocused(t *testing.T) {
	system, _ := buildPrompt(RateInput{
		ResumeJSON: `{"basics":{"name":"Ada"}}`,
		Posting:    domain.Posting{SourcePlugin: "manual", Title: "Engineer", Body: "At least 4 years."},
	})
	for _, want := range []string{
		"summary, strengths, gaps, and red_flags describe only the job posting",
		"Never mention the candidate, resume, matching notes",
		"short, near-verbatim excerpts from the posting",
		`Write "at least 4 years", never "7+ years exceeding the 4-year minimum"`,
		"gaps in the posting, not skills missing from the candidate",
		"gaps may be empty",
		"Do not pad the list with generic \"not mentioned\" filler",
		"strengths, gaps, and red_flags may be empty arrays",
		"Do not repeat the same point in gaps and red_flags",
	} {
		if !strings.Contains(system, want) {
			t.Errorf("system prompt missing %q:\n%s", want, system)
		}
	}
}

func TestRatingSchemaDescribesPostingFocusedFields(t *testing.T) {
	props := ratingSchema()["properties"].(map[string]any)
	for _, field := range []string{"summary", "strengths", "gaps", "red_flags"} {
		entry := props[field].(map[string]any)
		description, _ := entry["description"].(string)
		if strings.TrimSpace(description) == "" {
			t.Errorf("%s has no description", field)
		}
	}
	if desc := props["strengths"].(map[string]any)["description"].(string); !strings.Contains(desc, "exact numbers") {
		t.Errorf("strengths description = %q", desc)
	}
	if desc := props["gaps"].(map[string]any)["description"].(string); !strings.Contains(desc, "May be empty") || !strings.Contains(desc, "Do not pad") {
		t.Errorf("gaps description = %q", desc)
	}
	if desc := props["red_flags"].(map[string]any)["description"].(string); !strings.Contains(desc, "posting itself") {
		t.Errorf("red_flags description = %q", desc)
	}
}

func TestParseRatingUsesPostingSummaryFallback(t *testing.T) {
	rating, err := parseRating(`{
		"is_job_posting": true, "score": 80, "verdict": "strong_match", "summary": "  ",
		"extracted": {
			"company": "Acme", "role": "Engineer", "location": "Remote", "workplace": "remote",
			"salary": "$180k", "url": "https://jobs.ashbyhq.com/acme/one",
			"seniority": "senior", "tech_stack": [], "visa": "unknown"
		},
		"strengths": [], "gaps": [], "red_flags": []
	}`)
	if err != nil {
		t.Fatal(err)
	}
	if rating.Summary != "Posting summary unavailable." {
		t.Fatalf("summary fallback = %q", rating.Summary)
	}
}

func TestBuildPromptNamesRecruiterAgency(t *testing.T) {
	_, prompt := buildPrompt(RateInput{
		ResumeJSON: `{"basics":{"name":"Ada"}}`,
		Posting: domain.Posting{
			SourcePlugin:    "manual",
			Title:           "Founding Engineer",
			Body:            "A recruiter message.",
			RecruiterName:   "Stephanie Blaszkowiak",
			RecruiterAgency: "Blackhawk Talent",
		},
	})
	for _, want := range []string{
		"Recruiter: Stephanie Blaszkowiak at agency Blackhawk Talent",
		"not the employer",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing %q", want)
		}
	}
}

func TestBuildPromptOmitsPlaceholderTitle(t *testing.T) {
	_, prompt := buildPrompt(RateInput{
		ResumeJSON: `{"basics":{"name":"Ada"}}`,
		Posting: domain.Posting{
			SourcePlugin:     "manual",
			Title:            "Pasted posting - amber-heron",
			TitlePlaceholder: true,
			Body:             "Senior Backend Engineer at Acme.",
		},
	})
	if strings.Contains(prompt, "Pasted posting") {
		t.Fatalf("prompt included the temporary title:\n%s", prompt)
	}
	if strings.Contains(prompt, "Title:") {
		t.Fatalf("prompt included a title line without evidence:\n%s", prompt)
	}
}

func TestParseRatingCleansExtractedURL(t *testing.T) {
	rating, err := parseRating(`{
		"is_job_posting": true, "score": 80, "verdict": "strong_match", "summary": "Good.",
		"extracted": {
			"company": "Acme", "role": "Engineer", "location": "Remote", "workplace": "remote",
			"salary": "$180k", "url": "https://jobs.ashbyhq.com/acme/one",
			"seniority": "senior", "tech_stack": ["Go"], "visa": "unknown"
		},
		"strengths": [], "gaps": [], "red_flags": []
	}`)
	if err != nil {
		t.Fatal(err)
	}
	if rating.Extracted.URL != "https://jobs.ashbyhq.com/acme/one" {
		t.Fatalf("url = %q", rating.Extracted.URL)
	}
	rating, err = parseRating(`{
		"is_job_posting": true, "score": 80, "verdict": "strong_match", "summary": "Good.",
		"extracted": {
			"company": "Acme", "role": "Engineer", "location": "Remote", "workplace": "remote",
			"salary": "$180k", "url": "mailto:jobs@acme.example",
			"seniority": "senior", "tech_stack": [], "visa": "unknown"
		},
		"strengths": [], "gaps": [], "red_flags": []
	}`)
	if err != nil {
		t.Fatal(err)
	}
	if rating.Extracted.URL != "" {
		t.Fatalf("invalid url accepted: %q", rating.Extracted.URL)
	}
}

func TestRatingSchemaIncludesURL(t *testing.T) {
	schema := ratingSchema()
	props := schema["properties"].(map[string]any)
	extracted := props["extracted"].(map[string]any)
	required := extracted["required"].([]string)
	found := false
	for _, field := range required {
		if field == "url" {
			found = true
		}
	}
	if !found {
		t.Fatalf("url is not required in extracted schema: %v", required)
	}
}
