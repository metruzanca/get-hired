package app

import (
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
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
	Postings       []PostingCard
	Stats          StatsView
	Sources        []SourceRow
	Plugins        []PluginRow
	Companies      []CompanyRow
	CompanyStats   CompanyStatsView
	Recruiters     []RecruiterRow
	RecruiterStats RecruiterStatsView
	RerateSources  []SourceChoice
	Settings       SettingsView
	NowInput       string
	PluginDir      string
	PluginDirErr   string
}

type Column struct {
	ID           string
	Label        string
	Count        int
	Applications []ApplicationCard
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
	Tech            []string
	HasTech         bool
	SearchText      string
	IsJobPosting    bool
	NotAJob         bool
	HasError        bool
	ErrorText       string
	MetaLabel       string
	URL             string
	Href            string
	Hidden          bool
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

// ApplicationCard is one application on the board.
type ApplicationCard struct {
	Key          string
	ID           int64
	PostingID    int64
	Href         string
	PrevStage    string
	NextStage    string
	Stage        string
	StageLabel   string
	Outcome      string
	OutcomeLabel string
	AppliedLabel string
	AgeLabel     string
	NextMeeting  string
	HasMeeting   bool
	Posting      PostingCard
}

type StatsView struct {
	Postings       int
	ToApply        int
	Applied        int
	Interviewing   int
	Offer          int
	Closed         int
	Open           int
	OpenLabel      string
	Submissions    int
	FunnelLabel    string
	SummaryLabel   string
	Pending        int
	Running        int
	Failed         int
	Rated          int
	CostLabel      string
	TokensLabel    string
	ProgressLabel  string
	HasProgress    bool
	AutoRefresh    bool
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
	AutoAdd            bool
	Preferences        string
	MatchingNotes      string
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
	ID                    int64
	Title                 string
	TitlePlaceholder      bool
	DisplayTitle          string
	Company               string
	Role                  string
	Location              string
	Workplace             string
	WorkplaceLabel        string
	Salary                string
	Body                  string
	Author                string
	URL                   string
	Links                 []DetailLink
	Source                string
	SourceLabel           string
	PostedLabel           string
	Hidden                bool
	HasApplication        bool
	ApplicationID         int64
	ApplicationHref       string
	ApplicationStage      string
	ApplicationStageLabel string
	Score                 int
	HasScore              bool
	ScoreClass            string
	Verdict               string
	Summary               string
	Strengths             []string
	Gaps                  []string
	RedFlags              []string
	Tech                  []string
	Seniority             string
	Visa                  string
	RatingStatus          string
	RatingLabel           string
	RatingError           string
	RatingRaw             string
	RatingModel           string
	RatedAtLabel          string
	Tokens                int
	CostLabel             string
	UsageLabel            string
	MetaLabel             string
	RatingMetaLabel       string
	VisaLabel             string
	IsJobPosting          bool
	ATSHas                bool
	ATSProvider           string
	ATSLabel              string
	ATSStatus             string
	ATSStatusLabel        string
	ATSStatusClass        string
	ATSURL                string
	ATSApplyURL           string
	ATSDescription        string
	ATSError              string
	ATSCheckedLabel       string
	ATSClosed             bool
	RecruiterID           int64
	RecruiterName         string
	RecruiterAgency       string
	RecruiterLabel        string
	HasRecruiter          bool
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
	PostingID             int64
	ApplicationID         int64
	HasApplication        bool
	Href                  string
	Title                 string
	DisplayTitle          string
	Company               string
	Role                  string
	ApplicationStage      string
	ApplicationStageLabel string
	Outcome               string
	OutcomeLabel          string
	Source                string
	PostedLabel           string
	Score                 int
	HasScore              bool
	ScoreClass            string
	RatingStatus          string
	RatingLabel           string
	MetaLabel             string
}

// CompanyDetail is the company drawer payload.
type CompanyDetail struct {
	ID             int64
	Name           string
	Website        string
	HasWebsite     bool
	Notes          string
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
	Key                   string
	PostingID             int64
	ApplicationID         int64
	HasApplication        bool
	Href                  string
	Title                 string
	DisplayTitle          string
	Company               string
	Role                  string
	ApplicationStage      string
	ApplicationStageLabel string
	Outcome               string
	OutcomeLabel          string
	Source                string
	PostedLabel           string
	Score                 int
	HasScore              bool
	ScoreClass            string
	RatingStatus          string
	RatingLabel           string
	MetaLabel             string
}

// RecruiterDetail is the recruiter drawer payload.
type RecruiterDetail struct {
	ID               int64
	Name             string
	Agency           string
	Email            string
	Phone            string
	URL              string
	HasURL           bool
	Notes            string
	CreatedLabel     string
	FirstSeenLabel   string
	LastSeenLabel    string
	PostingCount     int
	OpenCount        int
	HasOpen          bool
	PostingLabel     string
	SeenLabel        string
	OpenLabel        string
	Postings         []RecruiterPostingRow
	Interactions     []RecruiterInteractionView
	Brief            RecruiterBriefView
	InteractionCount int
}

// RecruiterInteractionView is one timeline entry in the recruiter drawer.
type RecruiterInteractionView struct {
	ID             int64
	Anchor         string
	Kind           string
	KindLabel      string
	Direction      string
	DirectionLabel string
	OccurredAt     string
	OccurredLabel  string
	Subject        string
	Content        string
	Notes          string
	CreatedLabel   string
	UpdatedLabel   string
}

// RecruiterBriefSource links a brief fact to one interaction.
type RecruiterBriefSource struct {
	ID    int64
	Label string
	Href  string
}

// RecruiterBriefFactView is one cited recruiter brief fact.
type RecruiterBriefFactView struct {
	Text         string
	Sources      []RecruiterBriefSource
	SourcesLabel string
}

// RecruiterBriefGroupView is one titled group of cited brief facts.
type RecruiterBriefGroupView struct {
	Title string
	Facts []RecruiterBriefFactView
}

// RecruiterBriefView is the AI-maintained recruiter brief shown in the drawer.
type RecruiterBriefView struct {
	HasBrief       bool
	Summary        string
	Groups         []RecruiterBriefGroupView
	Status         string
	Stale          bool
	Error          string
	Model          string
	GeneratedLabel string
	UpdatedLabel   string
	Running        bool
}

// RecruiterCreated reports whether a recruiter was new.
type RecruiterCreated struct {
	ID      int64
	Created bool
}

// PasteResult reports the posting created from pasted job text.
type PasteResult struct {
	PostingID    int64
	PostingHref  string
	PostingTitle string
	Created      bool
}

// SettingsInput is the settings form payload.
type SettingsInput struct {
	APIKey             string
	ClearKey           bool
	Model              string
	Threshold          string
	AutoAdd            bool
	ResumeJSON         string
	MatchingNotes      string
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
	applications []domain.Application,
	postings []domain.Posting,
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
		Board:        buildColumns(applications),
		Postings:     buildCards(postings),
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

func buildColumns(applications []domain.Application) []Column {
	cols := make([]Column, 0, len(domain.Stages))
	byStage := map[string][]ApplicationCard{}
	for _, app := range applications {
		byStage[app.Stage] = append(byStage[app.Stage], buildApplicationCard(app))
	}
	for _, stage := range domain.Stages {
		cards := byStage[stage.ID]
		if cards == nil {
			cards = []ApplicationCard{}
		}
		cols = append(cols, Column{
			ID:           stage.ID,
			Label:        stage.Label,
			Count:        len(cards),
			Applications: cards,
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

func buildApplicationCard(app domain.Application) ApplicationCard {
	prev, _ := domain.PrevStage(app.Stage)
	next, _ := domain.NextStage(app.Stage)
	card := ApplicationCard{
		ID:           app.ID,
		PostingID:    app.PostingID,
		Href:         fmt.Sprintf("/applications/%d", app.ID),
		PrevStage:    prev,
		NextStage:    next,
		Stage:        app.Stage,
		StageLabel:   domain.StageLabel(app.Stage),
		Outcome:      app.Outcome,
		OutcomeLabel: domain.OutcomeLabel(app.Outcome),
		Posting:      buildCard(app.Posting),
	}
	card.Key = fmt.Sprintf("%d-%d-%s", app.ID, app.UpdatedAt.UnixNano(), app.Stage)
	if !app.AppliedAt.IsZero() {
		card.AppliedLabel = "applied " + ageLabel(app.AppliedAt)
	} else {
		card.AppliedLabel = "added " + ageLabel(app.CreatedAt)
	}
	card.AgeLabel = ageLabel(app.UpdatedAt)
	if !app.NextMeeting.IsZero() {
		card.HasMeeting = true
		card.NextMeeting = meetingLabel(app.NextMeeting)
	}
	return card
}

func buildCard(posting domain.Posting) PostingCard {
	company := firstNonEmpty(posting.ATSCompany, posting.Company)
	role := firstNonEmpty(posting.ATSTitle, posting.Role)
	location := firstNonEmpty(posting.ATSLocation, posting.Location)
	workplace := firstNonEmpty(posting.ATSWorkplace, posting.Workplace)
	salary := firstNonEmpty(posting.ATSSalary, posting.Salary)
	card := PostingCard{
		Key:             fmt.Sprintf("%d-%d-%d-%t", posting.ID, posting.UpdatedAt.UnixNano(), scoreValue(posting.Score), posting.Hidden),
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
		Tech:            posting.TechStack,
		HasTech:         len(posting.TechStack) > 0,
		IsJobPosting:    posting.IsJobPosting != nil && *posting.IsJobPosting,
		NotAJob:         posting.IsJobPosting != nil && !*posting.IsJobPosting,
		HasError:        posting.RatingError != "",
		ErrorText:       posting.RatingError,
		MetaLabel:       strings.Join(nonEmpty(ratingLabel(posting), ageLabel(posting.PostedAt), firstNonEmpty(posting.SourceLabel, posting.SourcePlugin), posting.Author), " · "),
		URL:             posting.URL,
		Href:            fmt.Sprintf("/postings/%d", posting.ID),
		Hidden:          posting.Hidden,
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
		Postings:     stats.Postings,
		ToApply:      stats.ToApply,
		Applied:      stats.Applied,
		Interviewing: stats.Interviewing,
		Offer:        stats.Offer,
		Closed:       stats.Closed,
		Open:         stats.OpenApplications,
		Submissions:  stats.SubmissionsThisWeek,
		Pending:      stats.PendingRatings,
		Running:      stats.RunningRatings,
		Failed:       stats.FailedRatings,
		Rated:        stats.DoneRatings,
		ATSPending:   stats.ATSPending,
		ATSOpen:      stats.ATSOpen,
		ATSClosed:    stats.ATSClosed,
		ATSError:     stats.ATSError,
	}
	inFlight := stats.PendingRatings + stats.RunningRatings
	v.AutoRefresh = inFlight > 0 || stats.ATSPending > 0 || stats.BriefPending > 0 || stats.QuestionPending > 0
	if stats.ATSClosed > 0 {
		v.ATSClosedLabel = fmt.Sprintf("%d verified closed", stats.ATSClosed)
	}
	if inFlight > 0 {
		v.HasProgress = true
		v.ProgressLabel = fmt.Sprintf("Rating %d of %d", stats.DoneRatings, stats.Postings)
	}
	if stats.CostUSD > 0 {
		v.CostLabel = fmt.Sprintf("$%.2f", stats.CostUSD)
	}
	tokens := stats.PromptTokens + stats.CompletionTokens
	if tokens > 0 {
		v.TokensLabel = humanTokens(tokens)
	}
	switch stats.OpenApplications {
	case 1:
		v.OpenLabel = "1 open application"
	default:
		v.OpenLabel = fmt.Sprintf("%d open applications", stats.OpenApplications)
	}
	v.FunnelLabel = fmt.Sprintf("%d to apply · %d applied · %d interviewing · %d offers · %d closed",
		stats.ToApply, stats.Applied, stats.Interviewing, stats.Offer, stats.Closed)
	v.SummaryLabel = fmt.Sprintf("%d postings · %d applications · %d submitted this week",
		stats.Postings, stats.ToApply+stats.Applied+stats.Interviewing+stats.Offer+stats.Closed, stats.SubmissionsThisWeek)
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
		AutoAdd:         cfg.AutoAdd,
		MatchingNotes:   cfg.MatchingNotes,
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
		ID:               posting.ID,
		Title:            posting.Title,
		TitlePlaceholder: posting.TitlePlaceholder,
		DisplayTitle:     firstNonEmpty(role, posting.Title),
		Company:          company,
		Role:             role,
		Location:         location,
		Workplace:        workplace,
		WorkplaceLabel:   workplaceLabel(workplace),
		Salary:           salary,
		Body:             posting.Body,
		Author:           posting.Author,
		URL:              posting.URL,
		Source:           posting.SourcePlugin,
		SourceLabel:      firstNonEmpty(posting.SourceLabel, posting.SourcePlugin),
		PostedLabel:      ageLabel(posting.PostedAt),
		Hidden:           posting.Hidden,
		Score:            prev.Score,
		HasScore:         prev.HasScore,
		ScoreClass:       prev.ScoreClass,
		Verdict:          verdictLabel(posting),
		RatingStatus:     posting.RatingStatus,
		RatingLabel:      prev.RatingLabel,
		RatingError:      posting.RatingError,
		RatingRaw:        truncate(posting.RatingRaw, 4000),
		RatingModel:      posting.RatingModel,
		RatedAtLabel:     syncedLabel(posting.RatedAt),
		Tokens:           posting.PromptTokens + posting.CompletionTokens,
		MetaLabel:        strings.Join(nonEmpty(firstNonEmpty(posting.SourceLabel, posting.SourcePlugin), ageLabel(posting.PostedAt), prev.RatingLabel), " · "),
		IsJobPosting:     posting.IsJobPosting != nil && *posting.IsJobPosting,
		ATSHas:           posting.ATSProvider != "" && posting.ATSStatus != domain.ATSNone,
		ATSProvider:      posting.ATSProvider,
		ATSLabel:         atsLabel(posting.ATSProvider),
		ATSStatus:        posting.ATSStatus,
		ATSStatusLabel:   atsStatusLabel(posting.ATSStatus),
		ATSStatusClass:   atsStatusClass(posting.ATSStatus),
		ATSURL:           posting.ATSURL,
		ATSApplyURL:      posting.ATSApplyURL,
		ATSDescription:   posting.ATSDescription,
		ATSError:         posting.ATSError,
		ATSCheckedLabel:  syncedLabel(posting.ATSCheckedAt),
		ATSClosed:        posting.ATSStatus == domain.ATSClosed,
		RecruiterID:      posting.RecruiterID,
		RecruiterName:    posting.RecruiterName,
		RecruiterAgency:  posting.RecruiterAgency,
		RecruiterLabel:   recruiterLabel(posting.RecruiterName, posting.RecruiterAgency),
		HasRecruiter:     strings.TrimSpace(posting.RecruiterName) != "",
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
	case domain.RatingSkipped:
		return "Not rated"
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
			PostingID:        posting.PostingID,
			ApplicationID:    posting.ApplicationID,
			HasApplication:   posting.ApplicationID != 0,
			Title:            posting.Title,
			DisplayTitle:     firstNonEmpty(posting.Role, posting.Title),
			Company:          posting.Company,
			Role:             posting.Role,
			ApplicationStage: posting.ApplicationStage,
			Outcome:          posting.Outcome,
			Source:           shortSource(firstNonEmpty(posting.SourceLabel, posting.SourcePlugin)),
			PostedLabel:      ageLabel(posting.PostedAt),
			RatingStatus:     posting.RatingStatus,
		}
		card.ApplicationStageLabel = applicationStageLabel(posting.ApplicationStage)
		card.OutcomeLabel = domain.OutcomeLabel(posting.Outcome)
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
		ID:               row.ID,
		Name:             row.Name,
		Agency:           row.Agency,
		Email:            row.Email,
		Phone:            row.Phone,
		URL:              row.URL,
		HasURL:           row.HasURL,
		Notes:            detail.Notes,
		CreatedLabel:     companySeenLabel(detail.CreatedAt),
		FirstSeenLabel:   row.FirstSeenLabel,
		LastSeenLabel:    row.LastSeenLabel,
		PostingCount:     row.PostingCount,
		OpenCount:        row.OpenCount,
		HasOpen:          row.HasOpen,
		PostingLabel:     row.PostingLabel,
		SeenLabel:        row.SeenLabel,
		OpenLabel:        row.OpenLabel,
		InteractionCount: detail.InteractionCount,
	}
	sourceLabels := map[int64]string{}
	for _, interaction := range detail.Interactions {
		view := RecruiterInteractionView{
			ID: interaction.ID, Kind: interaction.Kind,
			KindLabel:      domain.InteractionKindLabel(interaction.Kind),
			Direction:      interaction.Direction,
			DirectionLabel: domain.InteractionDirectionLabel(interaction.Direction),
			OccurredAt:     interaction.OccurredAt.In(time.Local).Format("2006-01-02T15:04"),
			OccurredLabel:  meetingLabel(interaction.OccurredAt),
			Subject:        interaction.Subject, Content: interaction.Content,
			Notes:        interaction.Notes,
			CreatedLabel: ageLabel(interaction.CreatedAt),
			UpdatedLabel: ageLabel(interaction.UpdatedAt),
		}
		view.Anchor = fmt.Sprintf("interaction-%d", interaction.ID)
		out.Interactions = append(out.Interactions, view)
		sourceLabels[interaction.ID] = fmt.Sprintf("%s · %s", view.KindLabel, view.OccurredLabel)
	}
	out.Brief = buildRecruiterBriefView(detail.Brief, sourceLabels)
	for _, posting := range detail.Postings {
		card := RecruiterPostingRow{
			Key:              fmt.Sprintf("%d-%s-%d", posting.PostingID, posting.ApplicationStage, scoreValue(posting.Score)),
			PostingID:        posting.PostingID,
			ApplicationID:    posting.ApplicationID,
			HasApplication:   posting.ApplicationID != 0,
			Title:            posting.Title,
			DisplayTitle:     firstNonEmpty(posting.Role, posting.Title),
			Company:          posting.Company,
			Role:             posting.Role,
			ApplicationStage: posting.ApplicationStage,
			Outcome:          posting.Outcome,
			Source:           shortSource(firstNonEmpty(posting.SourceLabel, posting.SourcePlugin)),
			PostedLabel:      ageLabel(posting.PostedAt),
			RatingStatus:     posting.RatingStatus,
		}
		card.ApplicationStageLabel = applicationStageLabel(posting.ApplicationStage)
		card.OutcomeLabel = domain.OutcomeLabel(posting.Outcome)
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

func buildRecruiterBriefView(brief domain.RecruiterBrief, sourceLabels map[int64]string) RecruiterBriefView {
	out := RecruiterBriefView{
		Summary: brief.Data.Summary, Status: brief.Status, Stale: brief.Stale,
		Error: brief.Error, Model: brief.Model,
		Running: brief.Status == domain.BriefPending || brief.Status == domain.BriefRunning,
	}
	out.HasBrief = strings.TrimSpace(brief.Data.Summary) != "" ||
		len(brief.Data.Identity) > 0 || len(brief.Data.Roles) > 0 ||
		len(brief.Data.Compensation) > 0 || len(brief.Data.Preferences) > 0 ||
		len(brief.Data.FollowUps) > 0 || len(brief.Data.Relationship) > 0
	if !brief.GeneratedAt.IsZero() {
		out.GeneratedLabel = meetingLabel(brief.GeneratedAt)
	}
	if !brief.UpdatedAt.IsZero() {
		out.UpdatedLabel = meetingLabel(brief.UpdatedAt)
	}
	toView := func(facts []domain.RecruiterBriefFact) []RecruiterBriefFactView {
		out := make([]RecruiterBriefFactView, 0, len(facts))
		for _, fact := range facts {
			view := RecruiterBriefFactView{Text: fact.Text}
			var labels []string
			for _, id := range fact.InteractionIDs {
				label := sourceLabels[id]
				if label == "" {
					label = fmt.Sprintf("Interaction #%d", id)
				}
				view.Sources = append(view.Sources, RecruiterBriefSource{
					ID: id, Label: label, Href: fmt.Sprintf("#interaction-%d", id),
				})
				labels = append(labels, label)
			}
			view.SourcesLabel = strings.Join(labels, " · ")
			out = append(out, view)
		}
		return out
	}
	for _, group := range []struct {
		title string
		facts []domain.RecruiterBriefFact
	}{
		{"Identity", brief.Data.Identity},
		{"Roles and companies", brief.Data.Roles},
		{"Compensation", brief.Data.Compensation},
		{"Preferences and constraints", brief.Data.Preferences},
		{"Promises and follow-ups", brief.Data.FollowUps},
		{"Relationship context", brief.Data.Relationship},
	} {
		facts := toView(group.facts)
		if len(facts) > 0 {
			out.Groups = append(out.Groups, RecruiterBriefGroupView{Title: group.title, Facts: facts})
		}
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
	case domain.RatingSkipped:
		return "Not rated"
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

// Option is one choice in a select or button group.
type Option struct {
	ID    string
	Label string
}

// TimelineEntry is one item in an application's timeline.
type TimelineEntry struct {
	Level         int
	Key           string
	Kind          string
	KindLabel     string
	OccurredAt    time.Time
	AtLabel       string
	Title         string
	Body          string
	NoteID        int64
	IsNote        bool
	FromLabel     string
	ToLabel       string
	OutcomeLabel  string
	IsStage       bool
	IsSubmission  bool
	IsOutcome     bool
	IsCreated     bool
	IsMeeting     bool
	MeetingStatus string
}

// RouteView is the page state for one route.
type RouteView struct {
	Tab            string
	PostingID      int64
	Posting        PostingDetail
	PostingErr     string
	ApplicationID  int64
	Application    ApplicationDetail
	ApplicationErr string
}

// MeetingView is one meeting on the application page.
type MeetingView struct {
	ID            int64
	Questions     []InterviewQuestionView
	HasQuestions  bool
	Kind          string
	KindLabel     string
	StartsAt      time.Time
	StartsLabel   string
	StartsValue   string
	Duration      int
	DurationValue string
	DurationLabel string
	Attendees     string
	Location      string
	Link          string
	HasLink       bool
	Notes         string
	Status        string
	StatusLabel   string
	StatusClass   string
	Upcoming      bool
	Cancelled     bool
}

// InterviewQuestionView is one question card on the application page.
type InterviewQuestionView struct {
	Key               string
	ID                int64
	Text              string
	Why               string
	Audience          string
	AudienceLabel     string
	MeetingKinds      []string
	MeetingKindsLabel string
	Origin            string
	Status            string
	StatusLabel       string
	StatusClass       string
	Answer            string
	HasAnswer         bool
	SupersedeReason   string
	IsPlanned         bool
	IsAsked           bool
	IsDismissed       bool
	IsSuperseded      bool
}

// SubmissionView is one browser submission attempt.
type SubmissionView struct {
	ID              int64
	ProviderLabel   string
	Status          string
	StatusLabel     string
	StartedLabel    string
	SubmittedLabel  string
	Confirmation    string
	HasConfirmation bool
	URL             string
	HasError        bool
	Error           string
}

// ApplicationDetail is the application page payload.
type ApplicationDetail struct {
	ID                     int64
	PostingID              int64
	PostingHref            string
	Title                  string
	DisplayTitle           string
	Company                string
	Role                   string
	Location               string
	WorkplaceLabel         string
	Salary                 string
	Score                  int
	HasScore               bool
	ScoreClass             string
	Verdict                string
	Summary                string
	Stage                  string
	StageLabel             string
	StageOptions           []Option
	Outcome                string
	OutcomeLabel           string
	OutcomeOptions         []Option
	AppliedLabel           string
	CreatedLabel           string
	Posting                PostingDetail
	Timeline               []TimelineEntry
	MeetingKinds           []Option
	MeetingStatuses        []Option
	UpcomingMeetings       []MeetingView
	PastMeetings           []MeetingView
	HasMeetings            bool
	Submissions            []SubmissionView
	HasSubmissions         bool
	Questions              []InterviewQuestionView
	HasQuestions           bool
	QuestionCount          int
	QuestionPlanned        int
	QuestionAsked          int
	QuestionDismissed      int
	QuestionSuperseded     int
	QuestionBusy           bool
	QuestionHasError       bool
	QuestionError          string
	QuestionStale          bool
	QuestionStateLabel     string
	QuestionStateClass     string
	QuestionActionLabel    string
	QuestionGeneratedLabel string
	QuestionCanGenerate    bool
}

func buildApplicationDetail(detail domain.ApplicationDetail) ApplicationDetail {
	posting := detail.Posting
	card := buildCard(posting)
	out := ApplicationDetail{
		ID:             detail.ID,
		PostingID:      detail.PostingID,
		PostingHref:    fmt.Sprintf("/postings/%d", detail.PostingID),
		Title:          posting.Title,
		DisplayTitle:   firstNonEmpty(posting.ATSTitle, posting.Role, posting.Title),
		Company:        firstNonEmpty(posting.ATSCompany, posting.Company),
		Role:           firstNonEmpty(posting.ATSTitle, posting.Role),
		Location:       firstNonEmpty(posting.ATSLocation, posting.Location),
		WorkplaceLabel: workplaceLabel(firstNonEmpty(posting.ATSWorkplace, posting.Workplace)),
		Salary:         firstNonEmpty(posting.ATSSalary, posting.Salary),
		Score:          card.Score,
		HasScore:       card.HasScore,
		ScoreClass:     card.ScoreClass,
		Verdict:        verdictLabel(posting),
		Stage:          detail.Stage,
		StageLabel:     domain.StageLabel(detail.Stage),
		Outcome:        detail.Outcome,
		OutcomeLabel:   domain.OutcomeLabel(detail.Outcome),
		AppliedLabel:   ageLabel(detail.AppliedAt),
		CreatedLabel:   ageLabel(detail.CreatedAt),
		Posting:        buildDetail(posting),
	}
	for _, stage := range domain.Stages {
		out.StageOptions = append(out.StageOptions, Option{ID: stage.ID, Label: stage.Label})
	}
	out.OutcomeOptions = append(out.OutcomeOptions, Option{ID: "", Label: "No outcome"})
	for _, outcome := range domain.Outcomes {
		out.OutcomeOptions = append(out.OutcomeOptions, Option{ID: outcome.ID, Label: outcome.Label})
	}
	for _, kind := range domain.MeetingKinds {
		out.MeetingKinds = append(out.MeetingKinds, Option{ID: kind.ID, Label: kind.Label})
	}
	for _, status := range domain.MeetingStatuses {
		out.MeetingStatuses = append(out.MeetingStatuses, Option{ID: status.ID, Label: status.Label})
	}
	if detail.AppliedAt.IsZero() {
		out.AppliedLabel = ""
	}

	now := time.Now()
	out.buildQuestions(detail.Questions.Questions, detail.Questions, now)
	for _, event := range detail.Events {
		entry := TimelineEntry{
			Kind:       event.Kind,
			OccurredAt: event.OccurredAt,
			AtLabel:    meetingLabel(event.OccurredAt),
			Body:       event.Body,
		}
		switch event.Kind {
		case domain.EventCreated:
			entry.IsCreated = true
			entry.KindLabel = "Created"
			entry.Title = "Application created"
		case domain.EventStageChanged:
			entry.IsStage = true
			entry.KindLabel = "Stage"
			entry.FromLabel = domain.StageLabel(event.FromStage)
			entry.ToLabel = domain.StageLabel(event.ToStage)
			entry.Title = "Moved to " + entry.ToLabel
		case domain.EventNote:
			entry.IsNote = true
			entry.KindLabel = "Note"
			entry.Title = "Note"
			entry.NoteID = event.ID
		case domain.EventSubmission:
			entry.IsSubmission = true
			entry.KindLabel = "Submission"
			entry.Title = "Application submitted"
		case domain.EventOutcome:
			entry.IsOutcome = true
			entry.KindLabel = "Outcome"
			entry.OutcomeLabel = domain.OutcomeLabel(event.Body)
			entry.Title = "Outcome: " + entry.OutcomeLabel
		default:
			entry.KindLabel = event.Kind
			entry.Title = event.Kind
		}
		out.Timeline = append(out.Timeline, entry)
	}
	for _, meeting := range detail.Meetings {
		view := buildMeeting(meeting, now)
		if view.Upcoming {
			for _, question := range out.Questions {
				if question.IsPlanned && questionMatchesMeeting(question, meeting.Kind) {
					view.Questions = append(view.Questions, question)
				}
			}
			view.HasQuestions = len(view.Questions) > 0
		}
		entry := TimelineEntry{
			Kind:          "meeting",
			KindLabel:     "Meeting",
			OccurredAt:    meeting.StartsAt,
			AtLabel:       view.StartsLabel,
			Title:         view.KindLabel + " meeting",
			Body:          meetingSummary(view),
			IsMeeting:     true,
			MeetingStatus: view.StatusLabel,
		}
		out.Timeline = append(out.Timeline, entry)
		out.HasMeetings = true
		if view.Upcoming {
			out.UpcomingMeetings = append(out.UpcomingMeetings, view)
		} else {
			out.PastMeetings = append(out.PastMeetings, view)
		}
	}
	sort.SliceStable(out.Timeline, func(i, j int) bool {
		return out.Timeline[i].OccurredAt.After(out.Timeline[j].OccurredAt)
	})
	for i := range out.Timeline {
		out.Timeline[i].Key = fmt.Sprintf("%s-%d-%d", out.Timeline[i].Kind, out.Timeline[i].OccurredAt.UnixNano(), i)
	}
	for _, submission := range detail.Submissions {
		view := SubmissionView{
			ID:              submission.ID,
			ProviderLabel:   atsLabel(submission.Provider),
			Status:          submission.Status,
			StatusLabel:     submissionStatusLabel(submission.Status),
			StartedLabel:    meetingLabel(submission.StartedAt),
			Confirmation:    submission.Confirmation,
			HasConfirmation: strings.TrimSpace(submission.Confirmation) != "",
			URL:             submission.URL,
			Error:           submission.Error,
			HasError:        strings.TrimSpace(submission.Error) != "",
		}
		if !submission.SubmittedAt.IsZero() {
			view.SubmittedLabel = meetingLabel(submission.SubmittedAt)
		}
		out.Submissions = append(out.Submissions, view)
		out.HasSubmissions = true
	}
	return out
}

func (out *ApplicationDetail) buildQuestions(questions []domain.InterviewQuestion, state domain.InterviewQuestionState, now time.Time) {
	ordered := append([]domain.InterviewQuestion(nil), questions...)
	sort.SliceStable(ordered, func(i, j int) bool {
		ri, rj := questionStatusRank(ordered[i].Status), questionStatusRank(ordered[j].Status)
		if ri != rj {
			return ri < rj
		}
		return ordered[i].ID < ordered[j].ID
	})
	for _, question := range ordered {
		view := InterviewQuestionView{
			Key:               fmt.Sprintf("question-%d", question.ID),
			ID:                question.ID,
			Text:              question.Text,
			Why:               question.Why,
			Audience:          question.Audience,
			AudienceLabel:     domain.QuestionAudienceLabel(question.Audience),
			MeetingKinds:      question.MeetingKinds,
			MeetingKindsLabel: questionMeetingKindsLabel(question.MeetingKinds),
			Origin:            question.Origin,
			Status:            question.Status,
			StatusLabel:       questionStatusLabel(question.Status),
			StatusClass:       questionStatusClass(question.Status),
			Answer:            question.Answer,
			HasAnswer:         strings.TrimSpace(question.Answer) != "",
			SupersedeReason:   question.SupersedeReason,
			IsPlanned:         question.Status == domain.QuestionPlanned,
			IsAsked:           question.Status == domain.QuestionAsked,
			IsDismissed:       question.Status == domain.QuestionDismissed,
			IsSuperseded:      question.Status == domain.QuestionSuperseded,
		}
		out.Questions = append(out.Questions, view)
		switch question.Status {
		case domain.QuestionPlanned:
			out.QuestionPlanned++
		case domain.QuestionAsked:
			out.QuestionAsked++
		case domain.QuestionDismissed:
			out.QuestionDismissed++
		case domain.QuestionSuperseded:
			out.QuestionSuperseded++
		}
	}
	out.QuestionCount = len(out.Questions)
	out.HasQuestions = out.QuestionCount > 0
	out.QuestionBusy = state.Busy
	out.QuestionStale = state.Stale
	out.QuestionCanGenerate = !state.Busy
	latest := state.LatestRun
	if latest.Status == domain.QuestionRunError {
		out.QuestionHasError = true
		out.QuestionError = latest.Error
	}
	switch {
	case state.Busy && latest.Status == domain.QuestionRunRunning:
		out.QuestionStateLabel = "Generating questions..."
		out.QuestionStateClass = "chip-warn"
	case state.Busy:
		out.QuestionStateLabel = "Queued to generate"
		out.QuestionStateClass = "chip-warn"
	case latest.Status == domain.QuestionRunError:
		out.QuestionStateLabel = "Generation failed"
		out.QuestionStateClass = "chip-error"
	case state.HasGenerated && state.Stale:
		out.QuestionStateLabel = "New context since last generation"
		out.QuestionStateClass = "chip-warn"
	case state.HasGenerated:
		out.QuestionStateLabel = "Up to date"
		out.QuestionStateClass = "chip-ok"
	default:
		out.QuestionStateLabel = "No questions yet"
		out.QuestionStateClass = ""
	}
	switch {
	case latest.Status == domain.QuestionRunError:
		out.QuestionActionLabel = "Retry generation"
	case state.HasGenerated:
		out.QuestionActionLabel = "Generate new questions"
	default:
		out.QuestionActionLabel = "Generate questions"
	}
	if !state.LastGeneratedAt.IsZero() {
		out.QuestionGeneratedLabel = "Generated " + meetingLabel(state.LastGeneratedAt)
	}
}

func questionStatusRank(status string) int {
	switch status {
	case domain.QuestionPlanned:
		return 0
	case domain.QuestionAsked:
		return 1
	case domain.QuestionDismissed:
		return 2
	default:
		return 3
	}
}

func questionStatusLabel(status string) string {
	switch status {
	case domain.QuestionPlanned:
		return "Planned"
	case domain.QuestionAsked:
		return "Asked"
	case domain.QuestionDismissed:
		return "Dismissed"
	case domain.QuestionSuperseded:
		return "Superseded"
	default:
		return status
	}
}

func questionStatusClass(status string) string {
	switch status {
	case domain.QuestionAsked:
		return "chip-ok"
	case domain.QuestionDismissed, domain.QuestionSuperseded:
		return "chip-muted"
	default:
		return "chip"
	}
}

func questionMeetingKindsLabel(kinds []string) string {
	if len(kinds) >= len(domain.MeetingKinds) {
		return "Any conversation"
	}
	labels := make([]string, 0, len(kinds))
	for _, kind := range kinds {
		labels = append(labels, domain.MeetingKindLabel(kind))
	}
	return strings.Join(labels, ", ")
}

func questionMatchesMeeting(question InterviewQuestionView, kind string) bool {
	for _, candidate := range question.MeetingKinds {
		if candidate == kind {
			return true
		}
	}
	return false
}

func buildMeeting(meeting domain.Meeting, now time.Time) MeetingView {
	view := MeetingView{
		ID:          meeting.ID,
		Kind:        meeting.Kind,
		KindLabel:   domain.MeetingKindLabel(meeting.Kind),
		StartsAt:    meeting.StartsAt,
		StartsLabel: meetingLabel(meeting.StartsAt),
		StartsValue: meeting.StartsAt.Local().Format("2006-01-02T15:04"),
		Duration:    meeting.DurationMinutes,
		Attendees:   meeting.Attendees,
		Location:    meeting.Location,
		Link:        meeting.Link,
		HasLink:     meeting.Link != "",
		Notes:       meeting.Notes,
		Status:      meeting.Status,
		StatusLabel: domain.MeetingStatusLabel(meeting.Status),
		StatusClass: meetingStatusClass(meeting.Status),
		Cancelled:   meeting.Status == domain.MeetingCancelled,
	}
	if meeting.DurationMinutes > 0 {
		view.DurationLabel = fmt.Sprintf("%d min", meeting.DurationMinutes)
	}
	view.Upcoming = meeting.Status == domain.MeetingScheduled && meeting.StartsAt.After(now)
	return view
}

func meetingSummary(view MeetingView) string {
	parts := nonEmpty(view.DurationLabel, view.Attendees, view.Location)
	if view.HasLink {
		parts = append(parts, view.Link)
	}
	summary := strings.Join(parts, " · ")
	if strings.TrimSpace(view.Notes) != "" {
		if summary != "" {
			summary += "\n"
		}
		summary += view.Notes
	}
	return summary
}

func meetingStatusClass(status string) string {
	switch status {
	case domain.MeetingDone:
		return "meeting-done"
	case domain.MeetingCancelled:
		return "meeting-cancelled"
	default:
		return "meeting-scheduled"
	}
}

func submissionStatusLabel(status string) string {
	switch status {
	case "submitted":
		return "Submitted"
	case "failed":
		return "Failed"
	case "started":
		return "Started"
	default:
		return status
	}
}

func applicationStageLabel(stage string) string {
	if strings.TrimSpace(stage) == "" {
		return "No application"
	}
	return domain.StageLabel(stage)
}

// meetingLabel formats a stored timestamp for display.
func meetingLabel(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format("Mon 2 Jan 2006 15:04")
}
