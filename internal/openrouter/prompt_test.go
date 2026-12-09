package openrouter

import (
	"strings"
	"testing"

	"github.com/metruzanca/get-hired/internal/domain"
)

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
