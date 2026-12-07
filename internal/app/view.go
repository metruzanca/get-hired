package app

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/metruzanca/get-hired/internal/domain"
	"github.com/metruzanca/get-hired/internal/resume"
	"github.com/metruzanca/get-hired/internal/store"
	"github.com/metruzanca/get-hired/pluginapi"
)

// Snapshot is everything the app needs to render one page.
type Snapshot struct {
	Board          []Column
	Backlog        []PostingCard
	Stats          StatsView
	Sources        []SourceRow
	Plugins        []PluginRow
	Companies      []CompanyRow
	CompanyStats   CompanyStatsView
	Recruiters     []RecruiterRow
	RecruiterStats RecruiterStatsView
	Settings       SettingsView
	PluginDir      string
	PluginDirErr   string
}

type Column struct {
	ID       string
	Label    string
	Count    int
	Postings []PostingCard
}

type PostingCard struct {
	Key             string
	ID              int64
	Title           string
	Company         string
	Role            string
	Location        string
	Workplace       string
	WorkplaceLabel  string
	Salary          string
	Source          string
	Author          string
	PostedLabel     string
	Score           int
	HasScore        bool
	ScoreClass      string
	Verdict         string
	RatingStatus    string
	RatingLabel     string
	Stage           string
	StageLabel      string
	Priority        string
	Tech            []string
	HasTech         bool
	SearchText      string
	IsJobPosting    bool
	NotAJob         bool
	HasError        bool
	ErrorText       string
	MetaLabel       string
	URL             string
	PrevStage       string
	NextStage       string
	CanPrev         bool
	CanNext         bool
	ATSHas          bool
	ATSProvider     string
	ATSLabel        string
	ATSStatus       string
	ATSStatusLabel  string
	ATSStatusClass  string
	ATSApplyURL     string
	ATSClosed       bool
	HasRecruiter    bool
	RecruiterName   string
	RecruiterAgency string
	RecruiterLabel  string
}

type StatsView struct {
	Total          int
	Active         int
	Backlog        int
	Pending        int
	Running        int
	Failed         int
	Rated          int
	CostLabel      string
	TokensLabel    string
	ProgressLabel  string
	HasProgress    bool
	AutoRefresh    bool
	ActiveLabel    string
	SummaryLabel   string
	BacklogLabel   string
	UsageLabel     string
	FailedLabel    string
	ATSPending     int
	ATSOpen        int
	ATSClosed      int
	ATSError       int
	ATSClosedLabel string
}

type SourceRow struct {
	Key             string
	ID              int64
	Plugin          string
	URL             string
	Label           string
	Enabled         bool
	LastSyncedLabel string
	LastTitle       string
	LastError       string
	HasError        bool
	PostingCount    int
	PluginLoaded    bool
	Manual          bool
	SyncLabel       string
}

type PluginRow struct {
	Name      string
	Version   string
	Title     string
	Summary   string
	Sources   []pluginapi.Source
	Path      string
	Loaded    bool
	LoadError string
}

type SettingsView struct {
	Model              string
	Threshold          int
	ThresholdText      string
	AutoPromote        bool
	Preferences        string
	ResumeJSON         string
	KeySet             bool
	KeyFromEnv         bool
	RedditSessionSet   bool
	HasResume          bool
	ResumeName         string
	ResumeLabel        string
	ResumeWork         int
	ResumeSkills       int
	RatingLastError    string
	Ready              bool
	Missing            []string
	MissingLabel       string
	MissingSentence    string
	ResumeSummaryLabel string
	RatingSummaryLabel string
	UsageLabel         string
	ResumePDFReady     bool
	ResumePDFLabel     string
	ResumePDFPath      string
	ResumePDFError     string
}

// ResumePDFView reports the state of the generated application resume.
type ResumePDFView struct {
	Ready          bool
	Stale          bool
	Name           string
	Label          string
	Path           string
	SizeLabel      string
	GeneratedLabel string
	Error          string
}

type DetailLink struct {
	URL   string
	Label string
}

type PostingDetail struct {
	ID              int64
	Title           string
	DisplayTitle    string
	Company         string
	Role            string
	Location        string
	Workplace       string
	WorkplaceLabel  string
	Salary          string
	Body            string
	Author          string
	URL             string
	Links           []DetailLink
	Source          string
	SourceLabel     string
	PostedLabel     string
	Stage           string
	StageLabel      string
	Priority        string
	PriorityLocked  bool
	Score           int
	HasScore        bool
	ScoreClass      string
	Verdict         string
	Summary         string
	Strengths       []string
	Gaps            []string
	RedFlags        []string
	Tech            []string
	Seniority       string
	Visa            string
	RatingStatus    string
	RatingLabel     string
	RatingError     string
	RatingRaw       string
	RatingModel     string
	RatedAtLabel    string
	Tokens          int
	CostLabel       string
	UsageLabel      string
	MetaLabel       string
	RatingMetaLabel string
	VisaLabel       string
	IsJobPosting    bool
	ATSHas          bool
	ATSProvider     string
	ATSLabel        string
	ATSStatus       string
	ATSStatusLabel  string
	ATSStatusClass  string
	ATSApplyURL     string
	ATSDescription  string
	ATSError        string
	ATSCheckedLabel string
	ATSClosed       bool
	RecruiterID     int64
	RecruiterName   string
	RecruiterAgency string
	RecruiterLabel  string
	HasRecruiter    bool
}

// CompanyRow is one company in the Companies tab.
type CompanyRow struct {
	Key            string
	ID             int64
	Name           string
	Website        string
	HasWebsite     bool
	NotesPreview   string
	HasNotes       bool
	Applied        bool
	AppliedLabel   string
	PostingCount   int
	SourceCount    int
	OpenCount      int
	HasOpen        bool
	FirstSeenLabel string
	LastSeenLabel  string
	PostingLabel   string
	SeenLabel      string
	OpenLabel      string
	SearchText     string
	Aliases        []string
	HasAliases     bool
}

// CompanyStatsView summarizes the company list.
type CompanyStatsView struct {
	Total        int
	Applied      int
	NotApplied   int
	Open         int
	SummaryLabel string
}

// CompanyPostingRow is one posting in a company's history.
type CompanyPostingRow struct {
	PostingID    int64
	Title        string
	DisplayTitle string
	Company      string
	Role         string
	Stage        string
	StageLabel   string
	Source       string
	PostedLabel  string
	Score        int
	HasScore     bool
	ScoreClass   string
	RatingStatus string
	RatingLabel  string
	MetaLabel    string
}

// CompanyDetail is the company drawer payload.
type CompanyDetail struct {
	ID             int64
	Name           string
	Website        string
	HasWebsite     bool
	Notes          string
	AppliedOn      string
	Applied        bool
	AppliedLabel   string
	CreatedLabel   string
	FirstSeenLabel string
	LastSeenLabel  string
	PostingCount   int
	SourceCount    int
	OpenCount      int
	HasOpen        bool
	PostingLabel   string
	SeenLabel      string
	OpenLabel      string
	Aliases        []string
	Postings       []CompanyPostingRow
}

// CompanyCreated reports whether a manual company was new.
type CompanyCreated struct {
	ID      int64
	Created bool
}

// RecruiterRow is one recruiter in the Recruiters tab.
type RecruiterRow struct {
	Key            string
	ID             int64
	Name           string
	Agency         string
	Email          string
	Phone          string
	URL            string
	HasURL         bool
	NotesPreview   string
	HasNotes       bool
	PostingCount   int
	OpenCount      int
	HasOpen        bool
	FirstSeenLabel string
	LastSeenLabel  string
	PostingLabel   string
	SeenLabel      string
	OpenLabel      string
	SearchText     string
}

// RecruiterStatsView summarizes the recruiter list.
type RecruiterStatsView struct {
	Total           int
	WithPostings    int
	WithoutPostings int
	Open            int
	SummaryLabel    string
}

// RecruiterPostingRow is one posting supplied by a recruiter.
type RecruiterPostingRow struct {
	Key          string
	PostingID    int64
	Title        string
	DisplayTitle string
	Company      string
	Role         string
	Stage        string
	StageLabel   string
	Source       string
	PostedLabel  string
	Score        int
	HasScore     bool
	ScoreClass   string
	RatingStatus string
	RatingLabel  string
	MetaLabel    string
}

// RecruiterDetail is the recruiter drawer payload.
type RecruiterDetail struct {
	ID             int64
	Name           string
	Agency         string
	Email          string
	Phone          string
	URL            string
	HasURL         bool
	Notes          string
	CreatedLabel   string
	FirstSeenLabel string
	LastSeenLabel  string
	PostingCount   int
	OpenCount      int
	HasOpen        bool
	PostingLabel   string
	SeenLabel      string
	OpenLabel      string
	Postings       []RecruiterPostingRow
}

// RecruiterCreated reports whether a recruiter was new.
type RecruiterCreated struct {
	ID      int64
	Created bool
}

// SettingsInput is the settings form payload.
type SettingsInput struct {
	APIKey             string
	ClearKey           bool
	Model              string
	Threshold          string
	AutoPromote        bool
	ResumeJSON         string
	Preferences        string
	RedditSession      string
	ClearRedditSession bool
}

// SyncResult describes one source sync.
type SyncResult struct {
	SourceID    int64
	SourceLabel string
	SourceTitle string
	Fetched     int
	New         int
	Updated     int
	Message     string
}

// SyncSummary describes a sync of every enabled source.
type SyncSummary struct {
	Results []SyncResult
	Errors  []string
	Fetched int
	New     int
	Updated int
	Message string
}

// KeyTest is the OpenRouter key check result.
type KeyTest struct {
	OK           bool
	Label        string
	Usage        string
	Limit        string
	FreeTier     bool
	Message      string
	SummaryLabel string
}

func buildSnapshot(
	board []domain.Posting,
	backlog []domain.Posting,
	stats domain.Stats,
	sources []domain.Source,
	plugins []PluginRow,
	pluginDir string,
	pluginDirErr string,
	cfg store.Settings,
	keyFromEnv bool,
	redditSessionSet bool,
) Snapshot {
	s := Snapshot{
		Board:        buildColumns(board),
		Backlog:      buildCards(backlog),
		Stats:        buildStats(stats),
		Sources:      buildSources(sources, plugins),
		Plugins:      plugins,
		PluginDir:    pluginDir,
		PluginDirErr: pluginDirErr,
	}
	s.Settings = buildSettings(cfg, keyFromEnv)
	s.Settings.RedditSessionSet = redditSessionSet
	s.Settings.RatingSummaryLabel = fmt.Sprintf("%d rated · %d queued · %d running · %d failed",
		stats.DoneRatings, stats.PendingRatings, stats.RunningRatings, stats.FailedRatings)
	s.Settings.UsageLabel = s.Stats.UsageLabel
	s.Stats.AutoRefresh = s.Stats.AutoRefresh && s.Settings.Ready
	return s
}

func buildColumns(postings []domain.Posting) []Column {
	cols := make([]Column, 0, len(domain.Stages))
	byStage := map[string][]PostingCard{}
	for _, posting := range postings {
		byStage[posting.Stage] = append(byStage[posting.Stage], buildCard(posting))
	}
	for _, stage := range domain.Stages {
		cards := byStage[stage.ID]
		if cards == nil {
			cards = []PostingCard{}
		}
		cols = append(cols, Column{
			ID:       stage.ID,
			Label:    stage.Label,
			Count:    len(cards),
			Postings: cards,
		})
	}
	return cols
}

func buildCards(postings []domain.Posting) []PostingCard {
	out := make([]PostingCard, 0, len(postings))
	for _, posting := range postings {
		out = append(out, buildCard(posting))
	}
	return out
}

func buildCard(posting domain.Posting) PostingCard {
	prev, canPrev := domain.PrevStage(posting.Stage)
	next, canNext := domain.NextStage(posting.Stage)
	company := firstNonEmpty(posting.ATSCompany, posting.Company)
	role := firstNonEmpty(posting.ATSTitle, posting.Role)
	location := firstNonEmpty(posting.ATSLocation, posting.Location)
	workplace := firstNonEmpty(posting.ATSWorkplace, posting.Workplace)
	salary := firstNonEmpty(posting.ATSSalary, posting.Salary)
	card := PostingCard{
		Key:             fmt.Sprintf("%d-%d-%d-%s-%s", posting.ID, posting.UpdatedAt.UnixNano(), scoreValue(posting.Score), posting.Stage, posting.Priority),
		ID:              posting.ID,
		Title:           posting.Title,
		Company:         company,
		Role:            role,
		Location:        location,
		Workplace:       workplace,
		WorkplaceLabel:  workplaceLabel(workplace),
		Salary:          salary,
		Source:          shortSource(firstNonEmpty(posting.SourceLabel, posting.SourcePlugin)),
		Author:          posting.Author,
		PostedLabel:     ageLabel(posting.PostedAt),
		RatingStatus:    posting.RatingStatus,
		RatingLabel:     ratingLabel(posting),
		Stage:           posting.Stage,
		StageLabel:      domain.StageLabel(posting.Stage),
		Priority:        posting.Priority,
		Tech:            posting.TechStack,
		HasTech:         len(posting.TechStack) > 0,
		IsJobPosting:    posting.IsJobPosting != nil && *posting.IsJobPosting,
		NotAJob:         posting.IsJobPosting != nil && !*posting.IsJobPosting,
		HasError:        posting.RatingError != "",
		ErrorText:       posting.RatingError,
		MetaLabel:       strings.Join(nonEmpty(ratingLabel(posting), ageLabel(posting.PostedAt), firstNonEmpty(posting.SourceLabel, posting.SourcePlugin), posting.Author), " · "),
		URL:             posting.URL,
		PrevStage:       prev,
		NextStage:       next,
		CanPrev:         canPrev,
		CanNext:         canNext,
		ATSHas:          posting.ATSProvider != "" && posting.ATSStatus != domain.ATSNone,
		ATSProvider:     posting.ATSProvider,
		ATSLabel:        atsLabel(posting.ATSProvider),
		ATSStatus:       posting.ATSStatus,
		ATSStatusLabel:  atsStatusLabel(posting.ATSStatus),
		ATSStatusClass:  atsStatusClass(posting.ATSStatus),
		ATSApplyURL:     posting.ATSApplyURL,
		ATSClosed:       posting.ATSStatus == domain.ATSClosed,
		HasRecruiter:    strings.TrimSpace(posting.RecruiterName) != "",
		RecruiterName:   posting.RecruiterName,
		RecruiterAgency: posting.RecruiterAgency,
		RecruiterLabel:  recruiterLabel(posting.RecruiterName, posting.RecruiterAgency),
	}
	if posting.Score != nil {
		card.Score = *posting.Score
		card.HasScore = true
		card.ScoreClass = scoreClass(*posting.Score)
	}
	card.SearchText = strings.ToLower(strings.Join(nonEmpty(
		company, role, posting.Title, location, workplace,
		salary, posting.Author, strings.Join(posting.TechStack, " "),
		posting.SourceLabel, posting.SourcePlugin, posting.ATSProvider,
		posting.RecruiterName, posting.RecruiterAgency,
	), " "))
	return card
}

func buildStats(stats domain.Stats) StatsView {
	v := StatsView{
		Total:      stats.Total,
		Active:     stats.Active,
		Backlog:    stats.Backlog,
		Pending:    stats.PendingRatings,
		Running:    stats.RunningRatings,
		Failed:     stats.FailedRatings,
		Rated:      stats.DoneRatings,
		ATSPending: stats.ATSPending,
		ATSOpen:    stats.ATSOpen,
		ATSClosed:  stats.ATSClosed,
		ATSError:   stats.ATSError,
	}
	inFlight := stats.PendingRatings + stats.RunningRatings
	v.AutoRefresh = inFlight > 0 || stats.ATSPending > 0
	if stats.ATSClosed > 0 {
		v.ATSClosedLabel = fmt.Sprintf("%d verified closed", stats.ATSClosed)
	}
	if inFlight > 0 {
		v.HasProgress = true
		v.ProgressLabel = fmt.Sprintf("Rating %d of %d", stats.DoneRatings, stats.Total)
	}
	if stats.CostUSD > 0 {
		v.CostLabel = fmt.Sprintf("$%.2f", stats.CostUSD)
	}
	tokens := stats.PromptTokens + stats.CompletionTokens
	if tokens > 0 {
		v.TokensLabel = humanTokens(tokens)
	}
	v.ActiveLabel = fmt.Sprintf("%d active", stats.Active)
	v.SummaryLabel = fmt.Sprintf("%d total · %d on the board · %d in the backlog", stats.Total, stats.Active, stats.Backlog)
	v.BacklogLabel = postingsLabel(stats.Backlog)
	if stats.FailedRatings == 1 {
		v.FailedLabel = "1 rating failed."
	} else {
		v.FailedLabel = fmt.Sprintf("%d ratings failed.", stats.FailedRatings)
	}
	switch {
	case v.CostLabel != "" && v.TokensLabel != "":
		v.UsageLabel = v.CostLabel + " · " + v.TokensLabel
	case v.CostLabel != "":
		v.UsageLabel = v.CostLabel
	default:
		v.UsageLabel = v.TokensLabel
	}
	return v
}

func buildSources(sources []domain.Source, plugins []PluginRow) []SourceRow {
	loaded := map[string]bool{}
	for _, p := range plugins {
		if p.Loaded {
			loaded[p.Name] = true
		}
	}
	out := make([]SourceRow, 0, len(sources))
	for _, src := range sources {
		manual := src.Plugin == domain.ManualPlugin
		pluginLoaded := loaded[src.Plugin]
		syncLabel := fmt.Sprintf("%s · last sync %s", postingsLabel(src.PostingCount), syncedLabel(src.LastSyncedAt))
		if manual {
			pluginLoaded = true
			syncLabel = fmt.Sprintf("%s · manual entry", postingsLabel(src.PostingCount))
		}
		out = append(out, SourceRow{
			Key:             fmt.Sprintf("%d-%d-%s-%t-%d", src.ID, src.LastSyncedAt.UnixNano(), src.LastError, src.Enabled, src.PostingCount),
			ID:              src.ID,
			Plugin:          src.Plugin,
			URL:             src.URL,
			Label:           firstNonEmpty(src.Label, src.Plugin),
			Enabled:         src.Enabled,
			LastSyncedLabel: syncedLabel(src.LastSyncedAt),
			LastTitle:       src.LastTitle,
			LastError:       src.LastError,
			HasError:        src.LastError != "",
			PostingCount:    src.PostingCount,
			PluginLoaded:    pluginLoaded,
			Manual:          manual,
			SyncLabel:       syncLabel,
		})
	}
	return out
}

func buildSettings(cfg store.Settings, keyFromEnv bool) SettingsView {
	v := SettingsView{
		Model:           cfg.OpenRouterModel,
		Threshold:       cfg.Threshold,
		ThresholdText:   fmt.Sprintf("%d", cfg.Threshold),
		AutoPromote:     cfg.AutoPromote,
		Preferences:     cfg.Preferences,
		ResumeJSON:      cfg.ResumeJSON,
		KeySet:          strings.TrimSpace(cfg.OpenRouterKey) != "",
		KeyFromEnv:      keyFromEnv,
		RatingLastError: cfg.RatingLastError,
	}
	summary, err := resume.Parse(cfg.ResumeJSON)
	if err == nil {
		v.HasResume = true
		v.ResumeName = summary.Name
		v.ResumeLabel = summary.Label
		v.ResumeWork = summary.WorkCount
		v.ResumeSkills = summary.SkillCount
	}
	if !v.KeySet {
		v.Missing = append(v.Missing, "OpenRouter API key")
	}
	if !v.HasResume {
		v.Missing = append(v.Missing, "master resume")
	}
	v.Ready = len(v.Missing) == 0
	if len(v.Missing) > 0 {
		v.MissingLabel = strings.Join(v.Missing, " and ")
		v.MissingSentence = "Ratings are paused. Add " + v.MissingLabel + "."
	}
	v.ResumeSummaryLabel = fmt.Sprintf("Loaded %s · %s · %s · %s",
		firstNonEmpty(v.ResumeName, "a resume"), firstNonEmpty(v.ResumeLabel, "no headline"),
		rolesLabel(v.ResumeWork), skillGroupsLabel(v.ResumeSkills))
	return v
}

func buildDetail(posting domain.Posting) PostingDetail {
	prev := buildCard(posting)
	company := firstNonEmpty(posting.ATSCompany, posting.Company)
	role := firstNonEmpty(posting.ATSTitle, posting.Role)
	location := firstNonEmpty(posting.ATSLocation, posting.Location)
	workplace := firstNonEmpty(posting.ATSWorkplace, posting.Workplace)
	salary := firstNonEmpty(posting.ATSSalary, posting.Salary)
	d := PostingDetail{
		ID:              posting.ID,
		Title:           posting.Title,
		DisplayTitle:    firstNonEmpty(role, posting.Title),
		Company:         company,
		Role:            role,
		Location:        location,
		Workplace:       workplace,
		WorkplaceLabel:  workplaceLabel(workplace),
		Salary:          salary,
		Body:            posting.Body,
		Author:          posting.Author,
		URL:             posting.URL,
		Source:          posting.SourcePlugin,
		SourceLabel:     firstNonEmpty(posting.SourceLabel, posting.SourcePlugin),
		PostedLabel:     ageLabel(posting.PostedAt),
		Stage:           posting.Stage,
		StageLabel:      domain.StageLabel(posting.Stage),
		Priority:        posting.Priority,
		PriorityLocked:  posting.PriorityLocked,
		Score:           prev.Score,
		HasScore:        prev.HasScore,
		ScoreClass:      prev.ScoreClass,
		Verdict:         verdictLabel(posting),
		RatingStatus:    posting.RatingStatus,
		RatingLabel:     prev.RatingLabel,
		RatingError:     posting.RatingError,
		RatingRaw:       truncate(posting.RatingRaw, 4000),
		RatingModel:     posting.RatingModel,
		RatedAtLabel:    syncedLabel(posting.RatedAt),
		Tokens:          posting.PromptTokens + posting.CompletionTokens,
		MetaLabel:       strings.Join(nonEmpty(firstNonEmpty(posting.SourceLabel, posting.SourcePlugin), ageLabel(posting.PostedAt), prev.RatingLabel), " · "),
		IsJobPosting:    posting.IsJobPosting != nil && *posting.IsJobPosting,
		ATSHas:          posting.ATSProvider != "" && posting.ATSStatus != domain.ATSNone,
		ATSProvider:     posting.ATSProvider,
		ATSLabel:        atsLabel(posting.ATSProvider),
		ATSStatus:       posting.ATSStatus,
		ATSStatusLabel:  atsStatusLabel(posting.ATSStatus),
		ATSStatusClass:  atsStatusClass(posting.ATSStatus),
		ATSApplyURL:     posting.ATSApplyURL,
		ATSDescription:  posting.ATSDescription,
		ATSError:        posting.ATSError,
		ATSCheckedLabel: syncedLabel(posting.ATSCheckedAt),
		ATSClosed:       posting.ATSStatus == domain.ATSClosed,
		RecruiterID:     posting.RecruiterID,
		RecruiterName:   posting.RecruiterName,
		RecruiterAgency: posting.RecruiterAgency,
		RecruiterLabel:  recruiterLabel(posting.RecruiterName, posting.RecruiterAgency),
		HasRecruiter:    strings.TrimSpace(posting.RecruiterName) != "",
	}
	if posting.CostUSD > 0 {
		d.CostLabel = fmt.Sprintf("$%.4f", posting.CostUSD)
	}
	if d.Tokens > 0 {
		d.UsageLabel = humanTokens(d.Tokens)
		if d.CostLabel != "" {
			d.UsageLabel += " · " + d.CostLabel
		}
	}
	if d.RatingModel != "" {
		d.RatingMetaLabel = fmt.Sprintf("Rated with %s · %s", d.RatingModel, d.RatedAtLabel)
		if d.UsageLabel != "" {
			d.RatingMetaLabel += " · " + d.UsageLabel
		}
	}

	var rating domain.Rating
	if posting.RatingJSON != "" && json.Unmarshal([]byte(posting.RatingJSON), &rating) == nil {
		d.Summary = rating.Summary
		d.Strengths = rating.Strengths
		d.Gaps = rating.Gaps
		d.RedFlags = rating.RedFlags
		d.Tech = rating.Extracted.TechStack
		d.Seniority = rating.Extracted.Seniority
		d.Visa = rating.Extracted.Visa
	} else {
		d.Tech = posting.TechStack
	}
	switch strings.ToLower(strings.TrimSpace(d.Visa)) {
	case "", "not mentioned", "unknown", "none", "n/a", "not specified":
	default:
		d.VisaLabel = "Visa: " + d.Visa
	}
	for _, raw := range posting.Links {
		d.Links = append(d.Links, DetailLink{URL: raw, Label: linkLabel(raw)})
	}
	return d
}

func verdictLabel(posting domain.Posting) string {
	if posting.RatingJSON == "" {
		return ""
	}
	var rating domain.Rating
	if json.Unmarshal([]byte(posting.RatingJSON), &rating) != nil {
		return ""
	}
	switch rating.Verdict {
	case "strong_match":
		return "Strong match"
	case "good_match":
		return "Good match"
	case "possible":
		return "Possible"
	case "weak":
		return "Weak"
	case "not_a_job":
		return "Not a job"
	default:
		return rating.Verdict
	}
}

func ratingLabel(posting domain.Posting) string {
	switch posting.RatingStatus {
	case domain.RatingPending:
		return "Queued"
	case domain.RatingRunning:
		return "In progress"
	case domain.RatingError:
		return "Failed"
	case domain.RatingDone:
		if posting.IsJobPosting != nil && !*posting.IsJobPosting {
			return "Not a job"
		}
		return "Rated"
	default:
		return ""
	}
}

func scoreClass(score int) string {
	switch {
	case score >= 80:
		return "score-strong"
	case score >= 65:
		return "score-good"
	case score >= 45:
		return "score-possible"
	default:
		return "score-weak"
	}
}

func atsLabel(provider string) string {
	switch provider {
	case domain.ATSGreenhouse:
		return "Greenhouse"
	case domain.ATSAshby:
		return "Ashby"
	case domain.ATSWorkday:
		return "Workday"
	default:
		return ""
	}
}

func atsStatusLabel(status string) string {
	switch status {
	case domain.ATSOpen:
		return "Open"
	case domain.ATSClosed:
		return "Closed"
	case domain.ATSChecking:
		return "Checking"
	case domain.ATSError:
		return "Check failed"
	default:
		return ""
	}
}

func atsStatusClass(status string) string {
	switch status {
	case domain.ATSOpen:
		return "chip-ok"
	case domain.ATSClosed:
		return "chip-warn"
	case domain.ATSError:
		return "chip-error"
	default:
		return ""
	}
}

func workplaceLabel(w string) string {
	switch w {
	case "remote":
		return "Remote"
	case "hybrid":
		return "Hybrid"
	case "onsite":
		return "Onsite"
	default:
		return ""
	}
}

func ageLabel(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := time.Since(t)
	switch {
	case d < 0:
		return t.Format("Jan 2")
	case d < 24*time.Hour:
		hours := int(d.Hours())
		if hours < 1 {
			return "just now"
		}
		return fmt.Sprintf("%dh ago", hours)
	case d < 14*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	default:
		return t.Format("Jan 2")
	}
}

func syncedLabel(t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	return ageLabel(t)
}

func humanTokens(n int) string {
	if n >= 1_000_000 {
		return fmt.Sprintf("%.1fM tokens", float64(n)/1_000_000)
	}
	if n >= 1000 {
		return fmt.Sprintf("%.1fk tokens", float64(n)/1000)
	}
	return fmt.Sprintf("%d tokens", n)
}

func linkLabel(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	label := u.Hostname() + u.Path
	if len(label) > 70 {
		label = label[:70] + "..."
	}
	return label
}

func nonEmpty(values ...string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			out = append(out, strings.TrimSpace(v))
		}
	}
	return out
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func postingsLabel(n int) string {
	if n == 1 {
		return "1 posting"
	}
	return fmt.Sprintf("%d postings", n)
}

func rolesLabel(n int) string {
	if n == 1 {
		return "1 role"
	}
	return fmt.Sprintf("%d roles", n)
}

func skillGroupsLabel(n int) string {
	if n == 1 {
		return "1 skill group"
	}
	return fmt.Sprintf("%d skill groups", n)
}

func truncate(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit] + "\n[truncated]"
}

func scoreValue(score *int) int {
	if score == nil {
		return -1
	}
	return *score
}

func shortSource(label string) string {
	label = strings.TrimSpace(label)
	if i := strings.Index(label, ":"); i > 0 {
		return strings.TrimSpace(label[:i])
	}
	return label
}

// ---- companies ----

func buildCompanies(companies []domain.Company) ([]CompanyRow, CompanyStatsView) {
	rows := make([]CompanyRow, 0, len(companies))
	var stats CompanyStatsView
	for _, company := range companies {
		row := buildCompanyRow(company)
		rows = append(rows, row)
		stats.Total++
		if row.Applied {
			stats.Applied++
		} else {
			stats.NotApplied++
		}
		if row.HasOpen {
			stats.Open++
		}
	}
	stats.SummaryLabel = fmt.Sprintf("%d companies · %d applied · %d with open postings",
		stats.Total, stats.Applied, stats.Open)
	return rows, stats
}

func buildCompanyRow(company domain.Company) CompanyRow {
	row := CompanyRow{
		Key:            fmt.Sprintf("%d-%d-%s-%d", company.ID, company.UpdatedAt.UnixNano(), company.AppliedOn, company.PostingCount),
		ID:             company.ID,
		Name:           company.Name,
		Website:        company.Website,
		HasWebsite:     company.Website != "",
		NotesPreview:   notesPreview(company.Notes),
		HasNotes:       strings.TrimSpace(company.Notes) != "",
		Applied:        company.AppliedOn != "",
		AppliedLabel:   appliedDateLabel(company.AppliedOn),
		PostingCount:   company.PostingCount,
		SourceCount:    company.SourceCount,
		OpenCount:      company.OpenCount,
		HasOpen:        company.OpenCount > 0,
		FirstSeenLabel: companySeenLabel(company.FirstSeen),
		LastSeenLabel:  companySeenLabel(company.LastSeen),
		PostingLabel:   postingsLabel(company.PostingCount) + " · " + sourcesLabel(company.SourceCount),
		SeenLabel:      companySeenText(company.FirstSeen, company.LastSeen),
		OpenLabel:      openPostingsLabel(company.OpenCount),
		Aliases:        company.Aliases,
		HasAliases:     len(company.Aliases) > 0,
	}
	row.SearchText = strings.ToLower(strings.Join(nonEmpty(
		company.Name,
		strings.Join(company.Aliases, " "),
		company.Website,
		company.Notes,
	), " "))
	return row
}

func buildCompanyDetail(detail domain.CompanyDetail) CompanyDetail {
	row := buildCompanyRow(detail.Company)
	out := CompanyDetail{
		ID:             row.ID,
		Name:           row.Name,
		Website:        row.Website,
		HasWebsite:     row.HasWebsite,
		Notes:          detail.Notes,
		AppliedOn:      detail.AppliedOn,
		Applied:        row.Applied,
		AppliedLabel:   row.AppliedLabel,
		CreatedLabel:   companySeenLabel(detail.CreatedAt),
		FirstSeenLabel: row.FirstSeenLabel,
		LastSeenLabel:  row.LastSeenLabel,
		PostingCount:   row.PostingCount,
		SourceCount:    row.SourceCount,
		OpenCount:      row.OpenCount,
		HasOpen:        row.HasOpen,
		PostingLabel:   row.PostingLabel,
		SeenLabel:      row.SeenLabel,
		OpenLabel:      row.OpenLabel,
		Aliases:        row.Aliases,
	}
	for _, posting := range detail.Postings {
		card := CompanyPostingRow{
			PostingID:    posting.PostingID,
			Title:        posting.Title,
			DisplayTitle: firstNonEmpty(posting.Role, posting.Title),
			Company:      posting.Company,
			Role:         posting.Role,
			Stage:        posting.Stage,
			StageLabel:   domain.StageLabel(posting.Stage),
			Source:       shortSource(firstNonEmpty(posting.SourceLabel, posting.SourcePlugin)),
			PostedLabel:  ageLabel(posting.PostedAt),
			RatingStatus: posting.RatingStatus,
		}
		if posting.Score != nil {
			card.Score = *posting.Score
			card.HasScore = true
			card.ScoreClass = scoreClass(*posting.Score)
		}
		card.RatingLabel = companyPostingRatingLabel(posting)
		card.MetaLabel = strings.Join(nonEmpty(card.Source, card.PostedLabel, card.RatingLabel), " · ")
		out.Postings = append(out.Postings, card)
	}
	return out
}

func buildRecruiters(recruiters []domain.Recruiter) ([]RecruiterRow, RecruiterStatsView) {
	rows := make([]RecruiterRow, 0, len(recruiters))
	var stats RecruiterStatsView
	for _, recruiter := range recruiters {
		row := buildRecruiterRow(recruiter)
		rows = append(rows, row)
		stats.Total++
		if row.PostingCount > 0 {
			stats.WithPostings++
		} else {
			stats.WithoutPostings++
		}
		if row.HasOpen {
			stats.Open++
		}
	}
	stats.SummaryLabel = fmt.Sprintf("%d recruiters · %d with postings · %d with open postings",
		stats.Total, stats.WithPostings, stats.Open)
	return rows, stats
}

func buildRecruiterRow(recruiter domain.Recruiter) RecruiterRow {
	row := RecruiterRow{
		Key:            fmt.Sprintf("%d-%d-%d-%d", recruiter.ID, recruiter.UpdatedAt.UnixNano(), recruiter.PostingCount, recruiter.OpenCount),
		ID:             recruiter.ID,
		Name:           recruiter.Name,
		Agency:         recruiter.Agency,
		Email:          recruiter.Email,
		Phone:          recruiter.Phone,
		URL:            recruiter.URL,
		HasURL:         recruiter.URL != "",
		NotesPreview:   notesPreview(recruiter.Notes),
		HasNotes:       strings.TrimSpace(recruiter.Notes) != "",
		PostingCount:   recruiter.PostingCount,
		OpenCount:      recruiter.OpenCount,
		HasOpen:        recruiter.OpenCount > 0,
		FirstSeenLabel: companySeenLabel(recruiter.FirstSeen),
		LastSeenLabel:  companySeenLabel(recruiter.LastSeen),
		PostingLabel:   recruiterPostingLabel(recruiter.PostingCount, recruiter.OpenCount),
		SeenLabel:      companySeenText(recruiter.FirstSeen, recruiter.LastSeen),
		OpenLabel:      openPostingsLabel(recruiter.OpenCount),
	}
	row.SearchText = strings.ToLower(strings.Join(nonEmpty(
		recruiter.Name, recruiter.Agency, recruiter.Email, recruiter.Phone,
		recruiter.URL, recruiter.Notes,
	), " "))
	return row
}

func buildRecruiterDetail(detail domain.RecruiterDetail) RecruiterDetail {
	row := buildRecruiterRow(detail.Recruiter)
	out := RecruiterDetail{
		ID:             row.ID,
		Name:           row.Name,
		Agency:         row.Agency,
		Email:          row.Email,
		Phone:          row.Phone,
		URL:            row.URL,
		HasURL:         row.HasURL,
		Notes:          detail.Notes,
		CreatedLabel:   companySeenLabel(detail.CreatedAt),
		FirstSeenLabel: row.FirstSeenLabel,
		LastSeenLabel:  row.LastSeenLabel,
		PostingCount:   row.PostingCount,
		OpenCount:      row.OpenCount,
		HasOpen:        row.HasOpen,
		PostingLabel:   row.PostingLabel,
		SeenLabel:      row.SeenLabel,
		OpenLabel:      row.OpenLabel,
	}
	for _, posting := range detail.Postings {
		card := RecruiterPostingRow{
			Key:          fmt.Sprintf("%d-%s-%d", posting.PostingID, posting.Stage, scoreValue(posting.Score)),
			PostingID:    posting.PostingID,
			Title:        posting.Title,
			DisplayTitle: firstNonEmpty(posting.Role, posting.Title),
			Company:      posting.Company,
			Role:         posting.Role,
			Stage:        posting.Stage,
			StageLabel:   domain.StageLabel(posting.Stage),
			Source:       shortSource(firstNonEmpty(posting.SourceLabel, posting.SourcePlugin)),
			PostedLabel:  ageLabel(posting.PostedAt),
			RatingStatus: posting.RatingStatus,
		}
		if posting.Score != nil {
			card.Score = *posting.Score
			card.HasScore = true
			card.ScoreClass = scoreClass(*posting.Score)
		}
		card.RatingLabel = ratingStatusLabel(posting.RatingStatus)
		card.MetaLabel = strings.Join(nonEmpty(card.Source, card.PostedLabel, card.RatingLabel), " · ")
		out.Postings = append(out.Postings, card)
	}
	return out
}

func recruiterPostingLabel(postings, open int) string {
	return fmt.Sprintf("%s · %d open", postingsLabel(postings), open)
}

func recruiterLabel(name, agency string) string {
	return strings.Join(nonEmpty(name, agency), " · ")
}

func companyPostingRatingLabel(posting domain.CompanyPosting) string {
	return ratingStatusLabel(posting.RatingStatus)
}

func ratingStatusLabel(status string) string {
	switch status {
	case domain.RatingPending:
		return "Queued"
	case domain.RatingRunning:
		return "In progress"
	case domain.RatingError:
		return "Failed"
	case domain.RatingDone:
		return "Rated"
	default:
		return ""
	}
}

func notesPreview(notes string) string {
	text := strings.Join(strings.Fields(notes), " ")
	if len(text) > 150 {
		text = text[:150] + "..."
	}
	return text
}

func appliedDateLabel(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	t, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return "Applied"
	}
	return "Applied " + t.Format("Jan 2, 2006")
}

func companySeenLabel(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("Jan 2, 2006")
}

func companySeenText(first, last time.Time) string {
	if first.IsZero() && last.IsZero() {
		return "No postings yet"
	}
	if first.IsZero() {
		return "Last seen " + companySeenLabel(last)
	}
	if last.IsZero() {
		return "First seen " + companySeenLabel(first)
	}
	return "First seen " + companySeenLabel(first) + " · Last seen " + companySeenLabel(last)
}

func sourcesLabel(n int) string {
	if n == 1 {
		return "1 source"
	}
	return fmt.Sprintf("%d sources", n)
}

func openPostingsLabel(n int) string {
	if n == 1 {
		return "1 open posting"
	}
	return fmt.Sprintf("%d open postings", n)
}
