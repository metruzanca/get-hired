package ats

import (
	"testing"
	"time"

	"github.com/metruzanca/get-hired/internal/domain"
)

func TestDetect(t *testing.T) {
	tests := []struct {
		name     string
		url      string
		ok       bool
		provider string
		board    string
		jobID    string
		apply    string
	}{
		{
			name:     "greenhouse api",
			url:      "https://boards-api.greenhouse.io/v1/boards/anthropic/jobs/5456619008",
			ok:       true,
			provider: domain.ATSGreenhouse,
			board:    "anthropic",
			jobID:    "5456619008",
		},
		{
			name:     "greenhouse job board",
			url:      "https://job-boards.greenhouse.io/anthropic/jobs/5456619008",
			ok:       true,
			provider: domain.ATSGreenhouse,
			board:    "anthropic",
			jobID:    "5456619008",
		},
		{
			name:     "greenhouse embed",
			url:      "https://boards.greenhouse.io/embed/job_app?for=acme&token=123",
			ok:       true,
			provider: domain.ATSGreenhouse,
			board:    "acme",
			jobID:    "123",
		},
		{
			name:     "greenhouse company domain",
			url:      "https://acme.example/careers?gh_jid=456",
			ok:       true,
			provider: domain.ATSGreenhouse,
			jobID:    "456",
		},
		{
			name:     "ashby job",
			url:      "https://jobs.ashbyhq.com/Ashby/7458d4e9-da2e-47bd-98cb-adfda43d42b2",
			ok:       true,
			provider: domain.ATSAshby,
			board:    "Ashby",
			jobID:    "7458d4e9-da2e-47bd-98cb-adfda43d42b2",
			apply:    "https://jobs.ashbyhq.com/Ashby/7458d4e9-da2e-47bd-98cb-adfda43d42b2/application",
		},
		{
			name:     "ashby application",
			url:      "https://jobs.ashbyhq.com/Ashby/7458d4e9-da2e-47bd-98cb-adfda43d42b2/application",
			ok:       true,
			provider: domain.ATSAshby,
			board:    "Ashby",
			jobID:    "7458d4e9-da2e-47bd-98cb-adfda43d42b2",
		},
		{
			name:     "workday localized",
			url:      "https://nvidia.wd5.myworkdayjobs.com/en-US/NVIDIAExternalCareerSite/job/Romania-Remote/Senior-Software-Developer--AI-Networking_JR2027944",
			ok:       true,
			provider: domain.ATSWorkday,
			board:    "NVIDIAExternalCareerSite",
			jobID:    "JR2027944",
			apply:    "https://nvidia.wd5.myworkdayjobs.com/en-US/NVIDIAExternalCareerSite/job/Romania-Remote/Senior-Software-Developer--AI-Networking_JR2027944/apply",
		},
		{
			name:     "workday apply",
			url:      "https://acme.wd1.myworkdayjobs.com/External/job/Remote/Engineer_R123/apply",
			ok:       true,
			provider: domain.ATSWorkday,
			board:    "External",
			jobID:    "R123",
		},
		{
			name:     "workday details",
			url:      "https://acme.wd1.myworkdayjobs.com/External/details/Remote/Engineer_R123",
			ok:       true,
			provider: domain.ATSWorkday,
			board:    "External",
			jobID:    "R123",
		},
		{
			name:     "workday shared host",
			url:      "https://wd3.myworkdaysite.com/en-US/recruiting/mdlz/External/job/Chicago/Engineer_R9",
			ok:       true,
			provider: domain.ATSWorkday,
			board:    "External",
			jobID:    "R9",
		},
		{name: "not ats", url: "https://example.com/blog/post", ok: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ref, ok := Detect(tc.url)
			if ok != tc.ok {
				t.Fatalf("ok = %t, want %t (ref %+v)", ok, tc.ok, ref)
			}
			if !ok {
				return
			}
			if ref.Provider != tc.provider {
				t.Errorf("provider = %q, want %q", ref.Provider, tc.provider)
			}
			if tc.board != "" && ref.Board != tc.board {
				t.Errorf("board = %q, want %q", ref.Board, tc.board)
			}
			if tc.jobID != "" && ref.JobID != tc.jobID {
				t.Errorf("jobID = %q, want %q", ref.JobID, tc.jobID)
			}
			if tc.apply != "" && ref.ApplyURL != tc.apply {
				t.Errorf("apply = %q, want %q", ref.ApplyURL, tc.apply)
			}
		})
	}
}

func TestDeadlinePassed(t *testing.T) {
	past := time.Now().Add(-48 * time.Hour).Format("2006-01-02")
	future := time.Now().Add(48 * time.Hour).Format("2006-01-02")
	if !deadlinePassed(past) {
		t.Fatal("past deadline was not detected")
	}
	if deadlinePassed(future) {
		t.Fatal("future deadline was treated as passed")
	}
	if deadlinePassed("") {
		t.Fatal("empty deadline was treated as passed")
	}
}

func TestWorkdayExternalPath(t *testing.T) {
	ref, ok := Detect("https://acme.wd1.myworkdayjobs.com/External/details/Remote/Engineer_R123")
	if !ok {
		t.Fatal("not detected")
	}
	if ref.ExternalPath != "/job/Remote/Engineer_R123" {
		t.Fatalf("external path = %q", ref.ExternalPath)
	}
	if ref.Tenant != "acme" || ref.Host != "acme.wd1.myworkdayjobs.com" {
		t.Fatalf("ref = %+v", ref)
	}
}
