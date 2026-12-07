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

// ATS providers supported for linked job verification.
const (
	ATSGreenhouse = "greenhouse"
	ATSAshby      = "ashby"
	ATSWorkday    = "workday"
)

// ATS check statuses. An empty status means the lead has not been checked.
const (
	ATSUnchecked = ""
	ATSChecking  = "checking"
	ATSOpen      = "open"
	ATSClosed    = "closed"
	ATSError     = "error"
	ATSNone      = "none"
)

// ATSPosting is the verified data for a job linked from a lead.
type ATSPosting struct {
	Provider    string
	JobID       string
	URL         string
	ApplyURL    string
	Status      string
	Title       string
	Company     string
	Location    string
	Workplace   string
	Salary      string
	Description string
	DetailsJSON string
}

// ManualSource identifies the source that owns leads created by hand.
const (
	ManualPlugin      = "manual"
	ManualSourceLabel = "Manual"
	ManualSourceURL   = "manual://leads"
)

// StageInfo describes one board column.
type StageInfo struct {
	ID    string
	Label string
}

// Stages is the kanban order.
var Stages = []StageInfo{
	{ID: StageLead, Label: "New"},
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
	CompanyID        int64
	RecruiterID      int64
	RecruiterName    string
	RecruiterAgency  string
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
	ATSProvider      string
	ATSJobID         string
	ATSURL           string
	ATSApplyURL      string
	ATSStatus        string
	ATSTitle         string
	ATSCompany       string
	ATSLocation      string
	ATSWorkplace     string
	ATSSalary        string
	ATSDescription   string
	ATSError         string
	ATSCheckedAt     time.Time
	ATSDetailsJSON   string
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

// Company is one tracked company, aggregated across sources and leads.
type Company struct {
	ID          int64
	Name        string
	Website     string
	Notes       string
	AppliedOn   string
	CreatedAt   time.Time
	UpdatedAt   time.Time
	LeadCount   int
	SourceCount int
	OpenCount   int
	FirstSeen   time.Time
	LastSeen    time.Time
	Aliases     []string
}

// CompanyLead is one lead in a company's history.
type CompanyLead struct {
	LeadID       int64
	Title        string
	Company      string
	Role         string
	Stage        string
	SourcePlugin string
	SourceLabel  string
	PostedAt     time.Time
	Score        *int
	RatingStatus string
	Priority     string
	URL          string
}

// CompanyDetail is a company with its full lead history.
type CompanyDetail struct {
	Company
	Leads []CompanyLead
}

// Recruiter is one person or agency that supplies leads.
type Recruiter struct {
	ID        int64
	Name      string
	Agency    string
	Email     string
	Phone     string
	URL       string
	Notes     string
	CreatedAt time.Time
	UpdatedAt time.Time
	LeadCount int
	OpenCount int
	FirstSeen time.Time
	LastSeen  time.Time
}

// RecruiterLead is one lead supplied by a recruiter.
type RecruiterLead struct {
	LeadID       int64
	Title        string
	Company      string
	Role         string
	Stage        string
	SourcePlugin string
	SourceLabel  string
	PostedAt     time.Time
	Score        *int
	RatingStatus string
	Priority     string
	URL          string
}

// RecruiterDetail is a recruiter with its lead history.
type RecruiterDetail struct {
	Recruiter
	Leads []RecruiterLead
}

// RecruiterInput is the recruiter create and edit payload.
type RecruiterInput struct {
	Name   string
	Agency string
	Email  string
	Phone  string
	URL    string
	Notes  string
}

// CreateRecruiterResult reports whether a recruiter was new.
type CreateRecruiterResult struct {
	ID      int64
	Created bool
}

// ManualLeadInput is a lead entered by hand.
type ManualLeadInput struct {
	Title       string
	Company     string
	Role        string
	Location    string
	Workplace   string
	Salary      string
	URL         string
	Body        string
	RecruiterID int64
	Stage       string
	Priority    string
	PostedAt    time.Time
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
	ATSPending       int
	ATSOpen          int
	ATSClosed        int
	ATSError         int
}
