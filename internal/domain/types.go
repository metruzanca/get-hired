// Package domain holds the types shared by storage, rating, and the UI.
package domain

import "time"

// Application stages, in kanban order.
const (
	StageToApply      = "to_apply"
	StageApplied      = "applied"
	StageInterviewing = "interviewing"
	StageOffer        = "offer"
	StageClosed       = "closed"
)

// Outcomes for a closed application.
const (
	OutcomeRejected = "rejected"
	OutcomeWithdrew = "withdrew"
	OutcomeGhosted  = "ghosted"
	OutcomeAccepted = "accepted"
)

// Meeting kinds.
const (
	MeetingCall      = "call"
	MeetingScreening = "screening"
	MeetingTechnical = "technical"
	MeetingOnsite    = "onsite"
)

// Meeting statuses.
const (
	MeetingScheduled = "scheduled"
	MeetingDone      = "done"
	MeetingCancelled = "cancelled"
)

// Application event kinds.
const (
	EventCreated      = "created"
	EventStageChanged = "stage_changed"
	EventNote         = "note"
	EventSubmission   = "submission"
	EventOutcome      = "outcome"
)

// Rating statuses.
const (
	RatingPending = "pending"
	RatingRunning = "running"
	RatingDone    = "done"
	RatingError   = "error"
	// RatingSkipped marks a posting saved without a rating request.
	RatingSkipped = "skipped"
)

// ATS providers supported for linked job verification.
const (
	ATSGreenhouse = "greenhouse"
	ATSAshby      = "ashby"
	ATSWorkday    = "workday"
)

// ATS check statuses. An empty status means the posting has not been checked.
const (
	ATSUnchecked = ""
	ATSChecking  = "checking"
	ATSOpen      = "open"
	ATSClosed    = "closed"
	ATSError     = "error"
	ATSNone      = "none"
)

// ATSPosting is the verified data for a job linked from a posting.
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

// ManualSource identifies the source that owns postings created by hand.
const (
	ManualPlugin      = "manual"
	ManualSourceLabel = "Manual"
	ManualSourceURL   = "manual://postings"
)

// StageInfo describes one board column.
type StageInfo struct {
	ID    string
	Label string
}

// Stages is the application kanban order.
var Stages = []StageInfo{
	{ID: StageToApply, Label: "To apply"},
	{ID: StageApplied, Label: "Applied"},
	{ID: StageInterviewing, Label: "Interviewing"},
	{ID: StageOffer, Label: "Offer"},
	{ID: StageClosed, Label: "Closed"},
}

var Outcomes = []StageInfo{
	{ID: OutcomeRejected, Label: "Rejected"},
	{ID: OutcomeWithdrew, Label: "Withdrew"},
	{ID: OutcomeGhosted, Label: "Ghosted"},
	{ID: OutcomeAccepted, Label: "Accepted"},
}

var MeetingKinds = []StageInfo{
	{ID: MeetingCall, Label: "Call"},
	{ID: MeetingScreening, Label: "Screening"},
	{ID: MeetingTechnical, Label: "Technical"},
	{ID: MeetingOnsite, Label: "Onsite"},
}

var MeetingStatuses = []StageInfo{
	{ID: MeetingScheduled, Label: "Scheduled"},
	{ID: MeetingDone, Label: "Done"},
	{ID: MeetingCancelled, Label: "Cancelled"},
}

// RecruiterInteractions lists the selectable interaction kinds.
var RecruiterInteractions = []StageInfo{
	{ID: InteractionEmail, Label: "Email"},
	{ID: InteractionLinkedIn, Label: "LinkedIn"},
	{ID: InteractionCall, Label: "Call"},
	{ID: InteractionMeeting, Label: "Meeting"},
	{ID: InteractionOther, Label: "Other"},
}

// InteractionDirections lists inbound and outbound correspondence.
var InteractionDirections = []StageInfo{
	{ID: DirectionInbound, Label: "Inbound"},
	{ID: DirectionOutbound, Label: "Outbound"},
}

func ValidInteractionKind(id string) bool { return validIn(RecruiterInteractions, id) }

func ValidInteractionDirection(id string) bool { return validIn(InteractionDirections, id) }

func InteractionKindLabel(id string) string { return labelFor(RecruiterInteractions, id) }

func InteractionDirectionLabel(id string) string { return labelFor(InteractionDirections, id) }

func ValidOutcome(id string) bool { return id == "" || validIn(Outcomes, id) }

func ValidMeetingKind(id string) bool { return validIn(MeetingKinds, id) }

func ValidMeetingStatus(id string) bool { return validIn(MeetingStatuses, id) }

func OutcomeLabel(id string) string { return labelFor(Outcomes, id) }

func MeetingKindLabel(id string) string { return labelFor(MeetingKinds, id) }

func MeetingStatusLabel(id string) string { return labelFor(MeetingStatuses, id) }

func validIn(list []StageInfo, id string) bool {
	for _, s := range list {
		if s.ID == id {
			return true
		}
	}
	return false
}

func labelFor(list []StageInfo, id string) string {
	for _, s := range list {
		if s.ID == id {
			return s.Label
		}
	}
	return id
}

// IsOpenStage reports whether an application in this stage is in progress.
func IsOpenStage(id string) bool {
	return id == StageApplied || id == StageInterviewing || id == StageOffer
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
	PostingCount int
	CreatedAt    time.Time
}

// Posting is one stored job posting.
type Posting struct {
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
	TitlePlaceholder bool
	ManualFields     []string
	Hidden           bool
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

// PostingInput is a fresh posting from a plugin source.
type PostingInput struct {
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

// Rating is the structured result of matching one posting against the resume.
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
	URL       string   `json:"url"`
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

// Company is one tracked company, aggregated across sources and postings.
type Company struct {
	ID           int64
	Name         string
	Website      string
	Notes        string
	AppliedOn    string
	CreatedAt    time.Time
	UpdatedAt    time.Time
	PostingCount int
	SourceCount  int
	OpenCount    int
	FirstSeen    time.Time
	LastSeen     time.Time
	Aliases      []string
}

// CompanyPosting is one posting in a company's history.
type CompanyPosting struct {
	PostingID        int64
	ApplicationID    int64
	Title            string
	Company          string
	Role             string
	ApplicationStage string
	Outcome          string
	SourcePlugin     string
	SourceLabel      string
	PostedAt         time.Time
	Score            *int
	RatingStatus     string
	URL              string
}

// CompanyDetail is a company with its full posting history.
type CompanyDetail struct {
	Company
	Postings []CompanyPosting
}

// Recruiter is one person or agency in the hiring relationship.
type Recruiter struct {
	ID                int64
	Name              string
	Agency            string
	Email             string
	Phone             string
	URL               string
	Notes             string
	CreatedAt         time.Time
	UpdatedAt         time.Time
	PostingCount      int
	OpenCount         int
	FirstSeen         time.Time
	LastSeen          time.Time
	InteractionCount  int
	LastInteractionAt time.Time
}

// Recruiter interaction kinds.
const (
	InteractionEmail    = "email"
	InteractionLinkedIn = "linkedin"
	InteractionCall     = "call"
	InteractionMeeting  = "meeting"
	InteractionOther    = "other"
)

// Recruiter interaction directions.
const (
	DirectionInbound  = "inbound"
	DirectionOutbound = "outbound"
)

// RecruiterBrief statuses.
const (
	BriefPending = "pending"
	BriefRunning = "running"
	BriefDone    = "done"
	BriefError   = "error"
)

// RecruiterInteraction is one dated email, message, call, or meeting with a
// recruiter.
type RecruiterInteraction struct {
	ID          int64
	RecruiterID int64
	Kind        string
	Direction   string
	OccurredAt  time.Time
	Subject     string
	Content     string
	Notes       string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// RecruiterInteractionInput is the create and edit payload for an interaction.
type RecruiterInteractionInput struct {
	RecruiterID int64
	Kind        string
	Direction   string
	OccurredAt  time.Time
	Subject     string
	Content     string
	Notes       string
}

// RecruiterBriefFact is one AI-derived fact with supporting interactions.
type RecruiterBriefFact struct {
	Text           string  `json:"text"`
	InteractionIDs []int64 `json:"interaction_ids"`
}

// RecruiterBriefData is the structured, regenerated brief for one recruiter.
type RecruiterBriefData struct {
	Summary      string               `json:"summary"`
	Identity     []RecruiterBriefFact `json:"identity"`
	Roles        []RecruiterBriefFact `json:"roles"`
	Compensation []RecruiterBriefFact `json:"compensation"`
	Preferences  []RecruiterBriefFact `json:"preferences"`
	FollowUps    []RecruiterBriefFact `json:"follow_ups"`
	Relationship []RecruiterBriefFact `json:"relationship"`
}

// RecruiterBrief is the stored state of a recruiter's AI brief.
type RecruiterBrief struct {
	RecruiterID int64
	Data        RecruiterBriefData
	Status      string
	Stale       bool
	Error       string
	Model       string
	GeneratedAt time.Time
	UpdatedAt   time.Time
}

// RecruiterPosting is one posting supplied by a recruiter.
type RecruiterPosting struct {
	PostingID        int64
	ApplicationID    int64
	Title            string
	Company          string
	Role             string
	ApplicationStage string
	Outcome          string
	SourcePlugin     string
	SourceLabel      string
	PostedAt         time.Time
	Score            *int
	RatingStatus     string
	URL              string
}

// RecruiterDetail is a recruiter with postings, interactions, and brief.
type RecruiterDetail struct {
	Recruiter
	Postings     []RecruiterPosting
	Interactions []RecruiterInteraction
	Brief        RecruiterBrief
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

// ManualPostingInput is a posting entered by hand.
type ManualPostingInput struct {
	ExternalID       string
	Title            string
	TitlePlaceholder bool
	Company          string
	Role             string
	Location         string
	Workplace        string
	Salary           string
	URL              string
	Body             string
	Author           string
	RecruiterID      int64
	PostedAt         time.Time
	// RatingStatus overrides the initial rating state when non-empty. An empty
	// value queues the posting for the rating worker.
	RatingStatus string
}

// PostingUpdate is the editable content of an existing posting.
type PostingUpdate struct {
	Title     string
	Company   string
	Role      string
	Location  string
	Workplace string
	Salary    string
	URL       string
	Body      string
}

// Application is one pursuit of a posting.
type Application struct {
	ID          int64
	PostingID   int64
	Stage       string
	Outcome     string
	AppliedAt   time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
	NextMeeting time.Time
	Posting     Posting
}

// ApplicationEvent is one moment in an application's history.
type ApplicationEvent struct {
	ID            int64
	ApplicationID int64
	Kind          string
	FromStage     string
	ToStage       string
	Body          string
	OccurredAt    time.Time
	EditedAt      time.Time
}

// Meeting is one scheduled conversation with an employer.
type Meeting struct {
	ID              int64
	ApplicationID   int64
	Kind            string
	StartsAt        time.Time
	DurationMinutes int
	Attendees       string
	Location        string
	Link            string
	Notes           string
	Status          string
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// Interview question statuses.
const (
	QuestionPlanned    = "planned"
	QuestionAsked      = "asked"
	QuestionDismissed  = "dismissed"
	QuestionSuperseded = "superseded"
)

// Interview question audiences.
const (
	QuestionRecruiter     = "recruiter"
	QuestionHiringManager = "hiring_manager"
	QuestionTechnical     = "technical"
	QuestionPanel         = "panel"
	QuestionExecutive     = "executive"
)

// Interview question run statuses.
const (
	QuestionRunQueued  = "queued"
	QuestionRunRunning = "running"
	QuestionRunDone    = "done"
	QuestionRunError   = "error"
)

// Interview question run triggers.
const (
	QuestionTriggerAuto   = "auto"
	QuestionTriggerManual = "manual"
)

var QuestionAudiences = []StageInfo{
	{ID: QuestionRecruiter, Label: "Recruiter"},
	{ID: QuestionHiringManager, Label: "Hiring manager"},
	{ID: QuestionTechnical, Label: "Technical interviewer"},
	{ID: QuestionPanel, Label: "Panel"},
	{ID: QuestionExecutive, Label: "Executive"},
}

func ValidQuestionAudience(id string) bool { return validIn(QuestionAudiences, id) }

func QuestionAudienceLabel(id string) string { return labelFor(QuestionAudiences, id) }

func ValidQuestionStatus(id string) bool {
	return id == QuestionPlanned || id == QuestionAsked ||
		id == QuestionDismissed || id == QuestionSuperseded
}

// InterviewQuestion is one question to ask about an application.
type InterviewQuestion struct {
	ID              int64
	ApplicationID   int64
	RunID           int64
	Text            string
	Why             string
	Audience        string
	MeetingKinds    []string
	Origin          string
	Status          string
	Answer          string
	SupersedeReason string
	AskedAt         time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// InterviewQuestionRun is one background generation attempt.
type InterviewQuestionRun struct {
	ID               int64
	ApplicationID    int64
	Trigger          string
	Status           string
	Error            string
	Model            string
	ContextVersion   int
	PromptTokens     int
	CompletionTokens int
	CostUSD          float64
	CreatedAt        time.Time
	StartedAt        time.Time
	FinishedAt       time.Time
}

// InterviewQuestionState is the stored question set and generation status.
type InterviewQuestionState struct {
	Questions       []InterviewQuestion
	LatestRun       InterviewQuestionRun
	LastDoneVersion int
	ContextVersion  int
	Stale           bool
	HasGenerated    bool
	LastGeneratedAt time.Time
	Busy            bool
}

// InterviewQuestionDossier is the application-scoped data given to the model.
type InterviewQuestionDossier struct {
	Application     ApplicationDetail
	CompanyNotes    string
	RecruiterName   string
	RecruiterAgency string
	RecruiterNotes  string
	Questions       []InterviewQuestion
}

// InterviewQuestionCandidate is one new question from the model.
type InterviewQuestionCandidate struct {
	Text         string   `json:"text"`
	Why          string   `json:"why"`
	Audience     string   `json:"audience"`
	MeetingKinds []string `json:"meeting_kinds"`
	Origin       string   `json:"origin"`
}

// InterviewQuestionSupersede asks to retire one unasked question.
type InterviewQuestionSupersede struct {
	ID     int64  `json:"id"`
	Reason string `json:"reason"`
}

// InterviewQuestionResult is the structured output from one generation run.
type InterviewQuestionResult struct {
	NewQuestions []InterviewQuestionCandidate `json:"new_questions"`
	Superseded   []InterviewQuestionSupersede `json:"superseded"`
}

// Submission is one stored browser submission attempt.
type Submission struct {
	ID            int64
	ApplicationID int64
	Provider      string
	Status        string
	URL           string
	Confirmation  string
	Error         string
	AnswersJSON   string
	StartedAt     time.Time
	SubmittedAt   time.Time
}

// ApplicationDetail is an application with its timeline.
type ApplicationDetail struct {
	Application
	Events      []ApplicationEvent
	Meetings    []Meeting
	Submissions []Submission
	Questions   InterviewQuestionState
}

// ScheduledMeeting is an upcoming meeting with the application it belongs to.
type ScheduledMeeting struct {
	Meeting
	PostingID    int64
	PostingTitle string
	Company      string
	Role         string
	Stage        string
}

// MeetingInput is the create and edit payload for a meeting.
type MeetingInput struct {
	Kind            string
	StartsAt        time.Time
	DurationMinutes int
	Attendees       string
	Location        string
	Link            string
	Notes           string
	Status          string
}

// Stats summarizes the whole funnel for the header.
type Stats struct {
	Postings            int
	HiddenPostings      int
	ToApply             int
	Applied             int
	Interviewing        int
	Offer               int
	Closed              int
	OpenApplications    int
	SubmissionsThisWeek int
	PendingRatings      int
	RunningRatings      int
	FailedRatings       int
	DoneRatings         int
	PromptTokens        int
	CompletionTokens    int
	CostUSD             float64
	ATSPending          int
	ATSOpen             int
	ATSClosed           int
	ATSError            int
	BriefPending        int
	QuestionPending     int
}
