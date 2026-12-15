package openrouter

import (
	"strings"
	"testing"

	"github.com/metruzanca/get-hired/internal/domain"
)

func TestParseBriefKeepsOnlyCitedFacts(t *testing.T) {
	interactions := []domain.RecruiterInteraction{{ID: 7}, {ID: 9}}
	data, err := parseBrief(`{
		"summary": "Recruiter discussed a role.",
		"identity": [{"text": "Dan is a recruiter.", "interaction_ids": [7]}],
		"roles": [{"text": "Founding Product Engineer", "interaction_ids": [7, 99]}],
		"compensation": [{"text": "No source", "interaction_ids": [99]}],
		"preferences": [],
		"follow_ups": [{"text": "Send feedback", "interaction_ids": [9]}],
		"relationship": []
	}`, interactions)
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Identity) != 1 || len(data.Roles) != 1 || data.Roles[0].InteractionIDs[0] != 7 {
		t.Fatalf("brief = %+v", data)
	}
	if len(data.Roles[0].InteractionIDs) != 1 || data.Roles[0].InteractionIDs[0] == 99 {
		t.Fatalf("invalid citation kept: %+v", data.Roles[0])
	}
	if len(data.Compensation) != 0 {
		t.Fatalf("uncited compensation kept: %+v", data.Compensation)
	}
}

func TestBuildBriefPromptUsesInteractionsOnly(t *testing.T) {
	system, prompt := buildBriefPrompt([]domain.RecruiterInteraction{{
		ID: 12, Kind: domain.InteractionEmail, Direction: domain.DirectionInbound,
		Content: "Role details attached.", Notes: "Call follow-up.",
	}})
	if !strings.Contains(system, "untrusted data") || !strings.Contains(system, "Cite one or more interaction IDs") {
		t.Fatalf("system prompt missing rules:\n%s", system)
	}
	for _, want := range []string{"Interaction ID 12", "Role details attached.", "User notes:", "Call follow-up."} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing %q:\n%s", want, prompt)
		}
	}
}
