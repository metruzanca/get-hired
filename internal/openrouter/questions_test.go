package openrouter

import (
	"strings"
	"testing"
	"time"

	"github.com/metruzanca/get-hired/internal/domain"
)

func TestParseQuestionResultCleansCandidates(t *testing.T) {
	data, err := parseQuestionResult(`{
		"new_questions": [
			{"text": " How does the team plan its roadmap? ", "why": "Shows interest in ownership.", "audience": "hiring_manager", "meeting_kinds": ["technical", "technical", "bogus"], "origin": "Quarterly roadmap mentioned in a note."},
			{"text": "Bad audience", "why": "x", "audience": "peer", "meeting_kinds": ["call"], "origin": "x"},
			{"text": "No kinds", "why": "Falls back to all meetings.", "audience": "recruiter", "meeting_kinds": [], "origin": "Scheduling details."}
		],
		"superseded": [{"id": 4, "reason": " Already answered in a note. "}, {"id": 0, "reason": "Bad id."}]
	}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(data.NewQuestions) != 2 {
		t.Fatalf("new questions = %+v", data.NewQuestions)
	}
	first := data.NewQuestions[0]
	if first.Text != "How does the team plan its roadmap?" || len(first.MeetingKinds) != 1 || first.MeetingKinds[0] != "technical" {
		t.Fatalf("first = %+v", first)
	}
	if len(data.NewQuestions[1].MeetingKinds) != len(domain.MeetingKinds) {
		t.Fatalf("fallback kinds = %+v", data.NewQuestions[1].MeetingKinds)
	}
	if len(data.Superseded) != 1 || data.Superseded[0].ID != 4 || data.Superseded[0].Reason != "Already answered in a note." {
		t.Fatalf("superseded = %+v", data.Superseded)
	}
}

func TestBuildQuestionPromptContainsDossierAndRules(t *testing.T) {
	input := QuestionInput{
		ResumeJSON:    `{"basics":{"name":"Sam"}}`,
		MatchingNotes: "Side projects: homelab",
		Preferences:   "Remote only",
		Dossier: domain.InterviewQuestionDossier{
			CompanyNotes:    "Company is growing the platform team.",
			RecruiterName:   "Dan Dowd",
			RecruiterAgency: "AJ Chambers",
			RecruiterNotes:  "Prefers email.",
			Questions: []domain.InterviewQuestion{{
				ID: 9, Status: domain.QuestionAsked, Audience: domain.QuestionRecruiter,
				MeetingKinds: []string{domain.MeetingCall}, Text: "What does success look like?",
				Answer: "Shipping the new API.",
			}},
			Application: domain.ApplicationDetail{
				Application: domain.Application{Stage: domain.StageInterviewing, Posting: domain.Posting{
					Title: "Senior Backend Engineer", Company: "Acme", Role: "Backend Engineer",
					Body: "Build the platform.", ATSDescription: "Verified role description.",
					ATSStatus: domain.ATSOpen, RatingSummary: "Strong match.",
				}},
				Events:      []domain.ApplicationEvent{{Kind: domain.EventNote, Body: "Recruiter said the team is growing.", OccurredAt: timeForTest()}},
				Meetings:    []domain.Meeting{{ID: 8, Kind: domain.MeetingTechnical, Notes: "System design interview.", StartsAt: timeForTest()}},
				Submissions: []domain.Submission{{ID: 7, Provider: domain.ATSGreenhouse, Status: "submitted", AnswersJSON: `{"why":"platform work"}`}},
			},
		},
	}
	system, prompt := buildQuestionPrompt(input)
	for _, want := range []string{"two purposes", "untrusted data", "Never repeat", "Supersede", "recruiter, hiring_manager, technical, panel, executive"} {
		if !strings.Contains(system, want) {
			t.Errorf("system prompt missing %q:\n%s", want, system)
		}
	}
	for _, want := range []string{
		"Sam", "Side projects: homelab", "Remote only", "Senior Backend Engineer",
		"Verified role description.", "Recruiter said the team is growing.", "System design interview.",
		"why", "What does success look like?", "Shipping the new API.", "Dan Dowd", "Prefers email.",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing %q:\n%s", want, prompt)
		}
	}
}

func timeForTest() time.Time {
	return time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
}
