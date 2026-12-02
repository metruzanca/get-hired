// Package domain holds the types shared by storage, rating, and the UI.
package domain

import "time"

// Board stages, in kanban order.
const (
	StageLead         = "lead"
	StageShortlist    = "shortlist"
	StageApplied      = "applied"
	StageInterviewing = "interviewing"
	StageOffer        = "offer"
	StageClosed       = "closed"
)

// Priorities control whether a lead is on the board or in the backlog.
const (
	PriorityActive  = "active"
	PriorityBacklog = "backlog"
)

// Rating statuses.
const (
	RatingPending = "pending"
	RatingRunning = "running"
	RatingDone    = "done"
	RatingError   = "error"
)

// StageInfo describes one board column.
type StageInfo struct {
	ID    string
	Label string
}

// Stages is the kanban order.
var Stages = []StageInfo{
	{ID: StageLead, Label: "Leads"},
	{ID: StageShortlist, Label: "Shortlist"},
	{ID: StageApplied, Label: "Applied"},
	{ID: StageInterviewing, Label: "Interviewing"},
	{ID: StageOffer, Label: "Offer"},
	{ID: StageClosed, Label: "Closed"},
}

func ValidStage(id string) bool {
	for _, s := range Stages {
		if s.ID == id {
			return true
		}
	}
	return false
}

func StageLabel(id string) string {
	for _, s := range Stages {
		if s.ID == id {
			return s.Label
		}
	}
	return id
}

// NextStage returns the stage to the right, if any.
func NextStage(id string) (string, bool) {
	for i, s := range Stages {
		if s.ID == id && i+1 < len(Stages) {
			return Stages[i+1].ID, true
		}
	}
	return "", false
}

// PrevStage returns the stage to the left, if any.
func PrevStage(id string) (string, bool) {
	for i, s := range Stages {
		if s.ID == id && i > 0 {
			return Stages[i-1].ID, true
		}
	}
	return "", false
}

// Source is one configured plugin source.
type Source struct {
	ID           int64
	Plugin       string
	URL          string
	Label        string
	Enabled      bool
	LastSyncedAt time.Time
	LastTitle    string
	LastError    string
	LeadCount    int
	CreatedAt    time.Time
}

// Lead is one stored job posting.
type Lead struct {
	ID               int64
	SourceID         int64
	SourcePlugin     string
	SourceLabel      string
	ExternalID       string
	URL              string
	Title            string
	Company          string
	Role             string
	Location         string
	Workplace        string
	Salary           string
	Body             string
	Author           string
	PostedAt         time.Time
	Links            []string
	Stage            string
	Priority         string
	PriorityLocked   bool
	RatingStatus     string
	RatingAttempts   int
	RatingError      string
	Score            *int
	RatingSummary    string
	IsJobPosting     *bool
	RatingJSON       string
	RatingRaw        string
	RatingModel      string
	RatedAt          time.Time
	PromptTokens     int
	CompletionTokens int
	CostUSD          float64
	TechStack        []string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// LeadInput is a fresh lead from a plugin source.
type LeadInput struct {
	ExternalID string
	URL        string
	Title      string
	Company    string
	Role       string
	Body       string
	Author     string
	PostedAt   time.Time
	Links      []string
}

// Rating is the structured result of matching one lead against the resume.
type Rating struct {
	IsJobPosting bool      `json:"is_job_posting"`
	Score        int       `json:"score"`
	Verdict      string    `json:"verdict"`
	Summary      string    `json:"summary"`
	Extracted    Extracted `json:"extracted"`
	Strengths    []string  `json:"strengths"`
	Gaps         []string  `json:"gaps"`
	RedFlags     []string  `json:"red_flags"`
}

// Extracted is the structured posting data the model pulled out.
type Extracted struct {
	Company   string   `json:"company"`
	Role      string   `json:"role"`
	Location  string   `json:"location"`
	Workplace string   `json:"workplace"`
	Salary    string   `json:"salary"`
	Seniority string   `json:"seniority"`
	TechStack []string `json:"tech_stack"`
	Visa      string   `json:"visa"`
}

// Usage is the token and cost accounting for one rating call.
type Usage struct {
	PromptTokens     int
	CompletionTokens int
	CostUSD          float64
}

// Stats summarizes the whole board for the header.
type Stats struct {
	Total            int
	Active           int
	Backlog          int
	PendingRatings   int
	RunningRatings   int
	FailedRatings    int
	DoneRatings      int
	PromptTokens     int
	CompletionTokens int
	CostUSD          float64
}
