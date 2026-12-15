// Package app wires storage, plugins, and rating into the UI.
package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/metruzanca/get-hired/internal/apply"
	"github.com/metruzanca/get-hired/internal/ats"
	"github.com/metruzanca/get-hired/internal/domain"
	"github.com/metruzanca/get-hired/internal/openrouter"
	"github.com/metruzanca/get-hired/internal/pluginhost"
	"github.com/metruzanca/get-hired/internal/rating"
	"github.com/metruzanca/get-hired/internal/resume"
	"github.com/metruzanca/get-hired/internal/store"
	"github.com/metruzanca/get-hired/pluginapi"
)

// App owns the dependencies behind the procedures.
type App struct {
	Store    *store.Store
	Registry *pluginhost.Registry
	Worker   *rating.Worker
	ATS      *ats.Worker
	Apply    *apply.Manager
	PDF      *resume.PDFRenderer

	envKey     string
	syncMu     sync.Mutex
	settingsMu sync.Mutex
}

func New(st *store.Store, reg *pluginhost.Registry, worker *rating.Worker, envKey string) *App {
	a := &App{
		Store: st, Registry: reg, Worker: worker,
		PDF:    resume.NewPDFRenderer(),
		envKey: strings.TrimSpace(envKey),
	}
	a.Apply = apply.New(st, a, apply.OptionsFromEnv())
	return a
}

// SetATSWorker wires the linked-job checker. It is optional so tests and
// deployments without a checker can still run.
func (a *App) SetATSWorker(worker *ats.Worker) {
	a.ATS = worker
}

// CurrentSettings returns stored settings with the environment key applied.
func (a *App) CurrentSettings(ctx context.Context) (store.Settings, error) {
	cfg, err := a.Store.LoadSettings(ctx)
	if err != nil {
		return store.Settings{}, err
	}
	if a.envKey != "" {
		cfg.OpenRouterKey = a.envKey
	}
	return cfg, nil
}

func (a *App) SettingsFromEnv() bool { return a.envKey != "" }

func (a *App) Snapshot(ctx context.Context) (Snapshot, error) {
	cfg, err := a.CurrentSettings(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	applications, err := a.Store.ListApplications(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	postings, err := a.Store.ListPostings(ctx, 2000)
	if err != nil {
		return Snapshot{}, err
	}
	stats, err := a.Store.Stats(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	sources, err := a.Store.ListSources(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	companies, err := a.Store.ListCompanies(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	recruiters, err := a.Store.ListRecruiters(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	plugins := a.pluginRows()
	redditSession, err := a.Store.PluginSetting(ctx, "reddit", "session")
	if err != nil {
		return Snapshot{}, err
	}
	snap := buildSnapshot(
		applications, postings, stats, sources, plugins,
		a.Registry.Dir(), a.Registry.DirError(),
		cfg, a.SettingsFromEnv(),
		strings.TrimSpace(redditSession) != "",
	)
	snap.Companies, snap.CompanyStats = buildCompanies(companies)
	snap.Recruiters, snap.RecruiterStats = buildRecruiters(recruiters)
	snap.RerateSources = RerateSourceChoices(snap.Sources)
	if status, err := a.ResumePDFStatus(ctx); err != nil {
		log.Printf("resume pdf status: %v", err)
	} else {
		snap.Settings.ResumePDFReady = status.Ready
		snap.Settings.ResumePDFLabel = status.Label
		snap.Settings.ResumePDFPath = status.Path
		snap.Settings.ResumePDFError = status.Error
	}
	return snap, nil
}

func (a *App) pluginRows() []PluginRow {
	infos := a.Registry.Infos()
	out := make([]PluginRow, 0, len(infos))
	for _, info := range infos {
		out = append(out, PluginRow{
			Name:      info.Name,
			Version:   info.Version,
			Title:     info.Title,
			Summary:   info.Summary,
			Sources:   info.Sources,
			Path:      info.Path,
			Loaded:    info.Loaded,
			LoadError: info.Error,
		})
	}
	return out
}

// ---- sync ----

func (a *App) SyncSource(ctx context.Context, id int64) (SyncResult, error) {
	a.syncMu.Lock()
	defer a.syncMu.Unlock()
	return a.syncLocked(ctx, id)
}

func (a *App) syncLocked(ctx context.Context, id int64) (SyncResult, error) {
	source, err := a.Store.SourceByID(ctx, id)
	if err != nil {
		return SyncResult{}, err
	}
	if source.Plugin == domain.ManualPlugin {
		return SyncResult{}, fmt.Errorf("the manual source has no plugin to sync")
	}
	client, ok := a.Registry.Get(source.Plugin)
	if !ok {
		msg := fmt.Sprintf("plugin %q is not loaded", source.Plugin)
		_ = a.Store.MarkSourceSync(ctx, id, "", msg, time.Now())
		return SyncResult{}, fmt.Errorf("%s", msg)
	}
	fetched, err := client.Fetch(ctx, source.URL)
	if err != nil {
		_ = a.Store.MarkSourceSync(ctx, id, "", err.Error(), time.Now())
		return SyncResult{}, err
	}
	postings := make([]domain.PostingInput, 0, len(fetched.Leads))
	for _, posting := range fetched.Leads {
		postings = append(postings, convertPosting(posting))
	}
	upserted, err := a.Store.UpsertPostings(ctx, id, postings)
	if err != nil {
		_ = a.Store.MarkSourceSync(ctx, id, "", "store postings: "+err.Error(), time.Now())
		return SyncResult{}, err
	}
	if err := a.Store.MarkSourceSync(ctx, id, fetched.SourceTitle, "", time.Now()); err != nil {
		return SyncResult{}, err
	}
	if upserted.NewCount > 0 {
		a.Worker.Wake()
	}
	if a.ATS != nil && (upserted.NewCount > 0 || upserted.UpdatedCount > 0) {
		a.ATS.Wake()
	}
	label := firstNonEmpty(source.Label, source.Plugin)
	return SyncResult{
		SourceID:    id,
		SourceLabel: label,
		SourceTitle: fetched.SourceTitle,
		Fetched:     len(postings),
		New:         upserted.NewCount,
		Updated:     upserted.UpdatedCount,
		Message:     fmt.Sprintf("%s: %d new, %d updated", label, upserted.NewCount, upserted.UpdatedCount),
	}, nil
}

func (a *App) SyncAll(ctx context.Context) SyncSummary {
	a.syncMu.Lock()
	defer a.syncMu.Unlock()
	return a.syncSources(ctx, nil)
}

// SyncDue syncs only enabled sources whose last successful sync is older than
// interval. An empty or negative interval disables it.
func (a *App) SyncDue(ctx context.Context, interval time.Duration) SyncSummary {
	if interval <= 0 {
		return SyncSummary{Message: "Auto sync is off."}
	}
	a.syncMu.Lock()
	defer a.syncMu.Unlock()
	now := time.Now()
	out := a.syncSources(ctx, func(source domain.Source) bool {
		if source.LastSyncedAt.IsZero() {
			return true
		}
		return now.Sub(source.LastSyncedAt) >= interval
	})
	if len(out.Results) == 0 && len(out.Errors) == 0 {
		out.Message = "No sources are due."
	}
	return out
}

func (a *App) syncSources(ctx context.Context, due func(domain.Source) bool) SyncSummary {
	sources, err := a.Store.ListSources(ctx)
	if err != nil {
		return SyncSummary{Errors: []string{err.Error()}}
	}
	var out SyncSummary
	for _, source := range sources {
		if !source.Enabled {
			continue
		}
		if due != nil && !due(source) {
			continue
		}
		res, err := a.syncLocked(ctx, source.ID)
		if err != nil {
			label := firstNonEmpty(source.Label, source.Plugin)
			out.Errors = append(out.Errors, fmt.Sprintf("%s: %v", label, err))
			continue
		}
		out.Results = append(out.Results, res)
		out.Fetched += res.Fetched
		out.New += res.New
		out.Updated += res.Updated
	}
	switch {
	case len(out.Errors) > 0 && len(out.Results) == 0:
		out.Message = "Sync failed: " + strings.Join(out.Errors, "; ")
	case len(out.Errors) > 0:
		out.Message = fmt.Sprintf("Synced %d sources with %d errors: %d new, %d updated",
			len(out.Results), len(out.Errors), out.New, out.Updated)
	case len(out.Results) == 0:
		out.Message = "No enabled sources to sync."
	default:
		out.Message = fmt.Sprintf("Synced %d sources: %d new, %d updated", len(out.Results), out.New, out.Updated)
	}
	return out
}

func convertPosting(posting pluginapi.Lead) domain.PostingInput {
	company, role := deriveCompanyRole(posting.Title)
	return domain.PostingInput{
		ExternalID: posting.ExternalID,
		URL:        posting.URL,
		Title:      posting.Title,
		Company:    company,
		Role:       role,
		Body:       posting.Body,
		Author:     posting.Author,
		PostedAt:   posting.PostedAt,
		Links:      cleanLinks(posting.Links),
	}
}

// deriveCompanyRole splits the common HN heading shape
// "Company | Role | Location | ...". When the heading does not fit, it leaves
// the company empty and uses the heading as the role.
func deriveCompanyRole(title string) (string, string) {
	parts := strings.Split(title, "|")
	if len(parts) >= 2 {
		company := strings.TrimSpace(parts[0])
		role := strings.TrimSpace(parts[1])
		if company != "" && role != "" && len(company) <= 80 && len(role) <= 160 {
			return company, role
		}
	}
	return "", strings.TrimSpace(title)
}

func cleanLinks(links []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(links))
	for _, link := range links {
		link = strings.TrimSpace(link)
		if link == "" || seen[link] {
			continue
		}
		u, err := url.Parse(link)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			continue
		}
		seen[link] = true
		out = append(out, link)
	}
	return out
}

// EnsurePluginSources creates a source row for every source a loaded plugin
// declares. Existing rows keep their postings, enabled state, and sync history;
// their label follows the plugin's declared title.
func (a *App) EnsurePluginSources(ctx context.Context) error {
	return a.ensureSources(ctx, a.Registry.Loaded())
}

func (a *App) ensureSources(ctx context.Context, plugins []pluginhost.Info) error {
	sources, err := a.Store.ListSources(ctx)
	if err != nil {
		return err
	}
	type key struct {
		plugin string
		url    string
	}
	existing := make(map[key]domain.Source, len(sources))
	for _, src := range sources {
		existing[key{src.Plugin, src.URL}] = src
	}
	for _, info := range plugins {
		for _, declared := range info.Sources {
			rawURL := strings.TrimSpace(declared.URL)
			u, err := url.Parse(rawURL)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
				log.Printf("plugin %s: skip source %q: not a full http(s) URL", info.Name, rawURL)
				continue
			}
			label := strings.TrimSpace(declared.Title)
			if label == "" {
				label = strings.TrimSpace(info.Title)
			}
			if label == "" {
				label = info.Name
			}
			k := key{info.Name, u.String()}
			if current, ok := existing[k]; ok {
				if current.Label != label {
					if err := a.Store.UpdateSourceLabel(ctx, current.ID, label); err != nil {
						return err
					}
				}
				continue
			}
			src, err := a.Store.AddSource(ctx, info.Name, u.String(), label)
			if err != nil {
				return err
			}
			existing[k] = src
		}
	}
	return nil
}

// ---- sources ----

func (a *App) SetSourceEnabled(ctx context.Context, id int64, enabled bool) error {
	source, err := a.Store.SourceByID(ctx, id)
	if err != nil {
		return err
	}
	if source.Plugin == domain.ManualPlugin {
		return fmt.Errorf("the manual source cannot be synced or toggled")
	}
	return a.Store.SetSourceEnabled(ctx, id, enabled)
}

// ---- postings ----

func (a *App) GetPosting(ctx context.Context, id int64) (PostingDetail, error) {
	posting, err := a.Store.GetPosting(ctx, id)
	if err != nil {
		return PostingDetail{}, err
	}
	detail := buildDetail(posting)
	if app, ok, err := a.Store.OpenApplicationForPosting(ctx, id); err != nil {
		return detail, err
	} else if ok {
		detail.HasApplication = true
		detail.ApplicationID = app.ID
		detail.ApplicationHref = fmt.Sprintf("/applications/%d", app.ID)
		detail.ApplicationStage = app.Stage
		detail.ApplicationStageLabel = domain.StageLabel(app.Stage)
	}
	return detail, nil
}

// Route returns the page state for one path. The client calls it on navigation.
func (a *App) Route(ctx context.Context, path string) (RouteView, error) {
	out := RouteView{Tab: routeTab(path)}
	switch out.Tab {
	case "posting":
		out.PostingID = routeID(path)
		if out.PostingID != 0 {
			detail, err := a.GetPosting(ctx, out.PostingID)
			if err != nil {
				out.PostingErr = err.Error()
			} else {
				out.Posting = detail
			}
		}
	case "application":
		out.ApplicationID = routeID(path)
		if out.ApplicationID != 0 {
			detail, err := a.GetApplication(ctx, out.ApplicationID)
			if err != nil {
				out.ApplicationErr = err.Error()
			} else {
				out.Application = detail
			}
		}
	}
	return out, nil
}

func routeTab(path string) string {
	switch {
	case path == "/postings":
		return "postings"
	case strings.HasPrefix(path, "/postings/"):
		return "posting"
	case strings.HasPrefix(path, "/applications/"):
		return "application"
	case path == "/sources":
		return "sources"
	case path == "/companies":
		return "companies"
	case path == "/recruiters":
		return "recruiters"
	case path == "/settings":
		return "settings"
	default:
		return "board"
	}
}

func routeID(path string) int64 {
	trimmed := strings.TrimRight(path, "/")
	idx := strings.LastIndex(trimmed, "/")
	if idx < 0 || idx == len(trimmed)-1 {
		return 0
	}
	id, err := strconv.ParseInt(trimmed[idx+1:], 10, 64)
	if err != nil || id <= 0 {
		return 0
	}
	return id
}

func (a *App) GetApplication(ctx context.Context, id int64) (ApplicationDetail, error) {
	detail, err := a.Store.GetApplicationDetail(ctx, id)
	if err != nil {
		return ApplicationDetail{}, err
	}
	return buildApplicationDetail(detail), nil
}

func (a *App) MoveApplication(ctx context.Context, id int64, stage string) error {
	return a.Store.MoveApplication(ctx, id, stage)
}

func (a *App) SetApplicationOutcome(ctx context.Context, id int64, outcome string) error {
	return a.Store.SetApplicationOutcome(ctx, id, outcome)
}

func (a *App) SetPostingHidden(ctx context.Context, id int64, hidden bool) error {
	return a.Store.SetPostingHidden(ctx, id, hidden)
}

// AddApplicationNote validates and appends a note, returning the stored event.
func (a *App) AddApplicationNote(ctx context.Context, applicationID int64, body string) (domain.ApplicationEvent, error) {
	if len(body) > 32<<10 {
		return domain.ApplicationEvent{}, fmt.Errorf("note is larger than 32 KB")
	}
	return a.Store.AddNote(ctx, applicationID, body)
}

func (a *App) AddNote(ctx context.Context, applicationID int64, body string) (ApplicationDetail, error) {
	if _, err := a.AddApplicationNote(ctx, applicationID, body); err != nil {
		return ApplicationDetail{}, err
	}
	return a.GetApplication(ctx, applicationID)
}

func (a *App) UpdateNote(ctx context.Context, applicationID, noteID int64, body string) (ApplicationDetail, error) {
	if len(body) > 32<<10 {
		return ApplicationDetail{}, fmt.Errorf("note is larger than 32 KB")
	}
	if err := a.Store.UpdateNote(ctx, noteID, body); err != nil {
		return ApplicationDetail{}, err
	}
	return a.GetApplication(ctx, applicationID)
}

func (a *App) DeleteNote(ctx context.Context, applicationID, noteID int64) (ApplicationDetail, error) {
	if err := a.Store.DeleteNote(ctx, noteID); err != nil {
		return ApplicationDetail{}, err
	}
	return a.GetApplication(ctx, applicationID)
}

// ScheduleApplicationMeeting validates and stores a meeting, returning the
// stored row. It advances an Applied application to Interviewing.
func (a *App) ScheduleApplicationMeeting(ctx context.Context, applicationID int64, in domain.MeetingInput) (domain.Meeting, error) {
	in, err := normalizeMeetingInput(in)
	if err != nil {
		return domain.Meeting{}, err
	}
	return a.Store.AddMeeting(ctx, applicationID, in)
}

func (a *App) AddMeeting(ctx context.Context, applicationID int64, in domain.MeetingInput) (ApplicationDetail, error) {
	if _, err := a.ScheduleApplicationMeeting(ctx, applicationID, in); err != nil {
		return ApplicationDetail{}, err
	}
	return a.GetApplication(ctx, applicationID)
}

func (a *App) UpdateMeeting(ctx context.Context, applicationID, meetingID int64, in domain.MeetingInput) (ApplicationDetail, error) {
	in, err := normalizeMeetingInput(in)
	if err != nil {
		return ApplicationDetail{}, err
	}
	if err := a.Store.UpdateMeeting(ctx, meetingID, in); err != nil {
		return ApplicationDetail{}, err
	}
	return a.GetApplication(ctx, applicationID)
}

func (a *App) DeleteMeeting(ctx context.Context, applicationID, meetingID int64) (ApplicationDetail, error) {
	if err := a.Store.DeleteMeeting(ctx, meetingID); err != nil {
		return ApplicationDetail{}, err
	}
	return a.GetApplication(ctx, applicationID)
}

func normalizeMeetingInput(in domain.MeetingInput) (domain.MeetingInput, error) {
	in.Attendees = strings.TrimSpace(in.Attendees)
	in.Location = strings.TrimSpace(in.Location)
	in.Link = strings.TrimSpace(in.Link)
	in.Notes = strings.TrimSpace(in.Notes)
	if len(in.Attendees) > 500 || len(in.Location) > 500 {
		return domain.MeetingInput{}, fmt.Errorf("meeting details are too long")
	}
	if len(in.Notes) > 32<<10 {
		return domain.MeetingInput{}, fmt.Errorf("meeting notes are larger than 32 KB")
	}
	if in.Link != "" {
		url, err := normalizeWebsite(in.Link)
		if err != nil {
			return domain.MeetingInput{}, fmt.Errorf("meeting link: %w", err)
		}
		in.Link = url
	}
	return in, nil
}

func (a *App) DeletePosting(ctx context.Context, id int64) error {
	return a.Store.DeletePosting(ctx, id)
}

// ---- companies ----

func (a *App) GetCompany(ctx context.Context, id int64) (CompanyDetail, error) {
	detail, err := a.Store.GetCompany(ctx, id)
	if err != nil {
		return CompanyDetail{}, err
	}
	return buildCompanyDetail(detail), nil
}

func (a *App) CreateCompany(ctx context.Context, name, website, notes string) (CompanyCreated, error) {
	website, err := normalizeWebsite(website)
	if err != nil {
		return CompanyCreated{}, err
	}
	if len(notes) > 64<<10 {
		return CompanyCreated{}, fmt.Errorf("company notes are larger than 64 KB")
	}
	res, err := a.Store.CreateCompany(ctx, store.CompanyInput{
		Name:    strings.TrimSpace(name),
		Website: website,
		Notes:   strings.TrimSpace(notes),
	})
	if err != nil {
		return CompanyCreated{}, err
	}
	return CompanyCreated{ID: res.ID, Created: res.Created}, nil
}

func (a *App) SaveCompany(ctx context.Context, id int64, website, notes string) error {
	website, err := normalizeWebsite(website)
	if err != nil {
		return err
	}
	if len(notes) > 64<<10 {
		return fmt.Errorf("company notes are larger than 64 KB")
	}
	return a.Store.SaveCompany(ctx, id, website, strings.TrimSpace(notes))
}

func (a *App) RenameCompany(ctx context.Context, id int64, name string) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, fmt.Errorf("company name is empty")
	}
	return a.Store.RenameCompany(ctx, id, name)
}

func normalizeWebsite(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return "", fmt.Errorf("website must be a full http:// or https:// URL")
	}
	return u.String(), nil
}

// ---- recruiters ----

func (a *App) CreateRecruiter(ctx context.Context, in domain.RecruiterInput) (RecruiterCreated, error) {
	in, err := normalizeRecruiterInput(in)
	if err != nil {
		return RecruiterCreated{}, err
	}
	res, err := a.Store.CreateRecruiter(ctx, in)
	if err != nil {
		return RecruiterCreated{}, err
	}
	return RecruiterCreated{ID: res.ID, Created: res.Created}, nil
}

func (a *App) SaveRecruiter(ctx context.Context, id int64, in domain.RecruiterInput) error {
	in, err := normalizeRecruiterInput(in)
	if err != nil {
		return err
	}
	return a.Store.SaveRecruiter(ctx, id, in)
}

func (a *App) DeleteRecruiter(ctx context.Context, id int64) error {
	return a.Store.DeleteRecruiter(ctx, id)
}

func (a *App) GetRecruiter(ctx context.Context, id int64) (RecruiterDetail, error) {
	detail, err := a.Store.GetRecruiter(ctx, id)
	if err != nil {
		return RecruiterDetail{}, err
	}
	return buildRecruiterDetail(detail), nil
}

func (a *App) SetPostingRecruiter(ctx context.Context, postingID, recruiterID int64) error {
	return a.Store.SetPostingRecruiter(ctx, postingID, recruiterID)
}

func (a *App) CreateManualPosting(ctx context.Context, in domain.ManualPostingInput) (int64, error) {
	in, err := normalizeManualPostingInput(in)
	if err != nil {
		return 0, err
	}
	id, err := a.Store.CreateManualPosting(ctx, in)
	if err != nil {
		return 0, err
	}
	if a.Worker != nil {
		a.Worker.Wake()
	}
	if a.ATS != nil {
		a.ATS.Wake()
	}
	return id, nil
}

// PastePosting creates a posting from copied job text and queues a rating. The
// rating fills in the company, role, and other fields, then replaces the
// temporary title with the company and role. Pasting the same text again
// returns the existing posting.
func (a *App) PastePosting(ctx context.Context, text string, recruiterID int64) (PasteResult, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return PasteResult{}, fmt.Errorf("paste a job posting first")
	}
	if len(text) > 64<<10 {
		return PasteResult{}, fmt.Errorf("posting is larger than 64 KB")
	}
	externalID := "paste-" + messageHash(text)
	if id, ok, err := a.Store.FindManualPostingByExternalID(ctx, externalID); err != nil {
		return PasteResult{}, err
	} else if ok {
		posting, err := a.Store.GetPosting(ctx, id)
		if err != nil {
			return PasteResult{}, err
		}
		return PasteResult{
			PostingID:    posting.ID,
			PostingHref:  fmt.Sprintf("/postings/%d", posting.ID),
			PostingTitle: posting.Title,
			Created:      false,
		}, nil
	}

	cfg, err := a.CurrentSettings(ctx)
	if err != nil {
		return PasteResult{}, err
	}
	if strings.TrimSpace(cfg.OpenRouterKey) == "" {
		return PasteResult{}, fmt.Errorf("add an OpenRouter API key in Settings to paste a job posting")
	}
	if strings.TrimSpace(cfg.ResumeJSON) == "" {
		return PasteResult{}, fmt.Errorf("paste a master resume in Settings so AI can fill the posting fields")
	}

	in := domain.ManualPostingInput{
		ExternalID:       externalID,
		Title:            temporaryPostingTitle(),
		TitlePlaceholder: true,
		Body:             text,
		RecruiterID:      recruiterID,
	}
	in, err = normalizeManualPostingInput(in)
	if err != nil {
		return PasteResult{}, err
	}
	id, err := a.Store.CreateManualPosting(ctx, in)
	if err != nil {
		return PasteResult{}, err
	}
	if a.Worker != nil {
		a.Worker.Wake()
	}
	if a.ATS != nil {
		a.ATS.Wake()
	}
	return PasteResult{
		PostingID:    id,
		PostingHref:  fmt.Sprintf("/postings/%d", id),
		PostingTitle: in.Title,
		Created:      true,
	}, nil
}

var pasteTitleAdjectives = []string{
	"amber", "bright", "calm", "clear", "crisp", "eager", "fresh", "gentle",
	"lucky", "mellow", "quiet", "rapid", "steady", "sunny", "swift", "warm",
}

var pasteTitleNouns = []string{
	"badger", "comet", "falcon", "heron", "lark", "otter", "pine", "river",
	"robin", "sparrow", "tiger", "willow", "wren", "finch", "marten", "osprey",
}

func temporaryPostingTitle() string {
	var buf [2]byte
	_, _ = rand.Read(buf[:])
	return fmt.Sprintf("Pasted posting - %s-%s",
		pasteTitleAdjectives[int(buf[0])%len(pasteTitleAdjectives)],
		pasteTitleNouns[int(buf[1])%len(pasteTitleNouns)])
}

// ImportRecruiterMessage reads a pasted LinkedIn or email recruiter message,
// extracts the sender and role, and creates the recruiter and posting. The
// same message pasted again returns the existing posting.
func (a *App) ImportRecruiterMessage(ctx context.Context, text string) (ImportResult, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return ImportResult{}, fmt.Errorf("paste a recruiter message first")
	}
	if len(text) > 64<<10 {
		return ImportResult{}, fmt.Errorf("message is larger than 64 KB")
	}
	externalID := "import-" + messageHash(text)
	if id, ok, err := a.Store.FindManualPostingByExternalID(ctx, externalID); err != nil {
		return ImportResult{}, err
	} else if ok {
		posting, err := a.Store.GetPosting(ctx, id)
		if err != nil {
			return ImportResult{}, err
		}
		return ImportResult{
			PostingID:       posting.ID,
			PostingHref:     fmt.Sprintf("/postings/%d", posting.ID),
			PostingTitle:    posting.Title,
			Company:         posting.Company,
			RecruiterID:     posting.RecruiterID,
			RecruiterName:   posting.RecruiterName,
			RecruiterAgency: posting.RecruiterAgency,
			PostingCreated:  false,
		}, nil
	}

	cfg, err := a.CurrentSettings(ctx)
	if err != nil {
		return ImportResult{}, err
	}
	if strings.TrimSpace(cfg.OpenRouterKey) == "" {
		return ImportResult{}, fmt.Errorf("add an OpenRouter API key in Settings to import recruiter messages")
	}
	client := a.openRouterClient(cfg)
	extraction, err := client.ExtractMessage(ctx, text)
	if err != nil {
		return ImportResult{}, err
	}
	if !extraction.IsJobPost {
		reason := strings.TrimSpace(extraction.Reason)
		if reason == "" {
			reason = "the message does not describe a role"
		}
		return ImportResult{}, fmt.Errorf("not a job posting: %s", reason)
	}
	recruiterName := strings.TrimSpace(extraction.Recruiter.Name)
	if recruiterName == "" {
		return ImportResult{}, fmt.Errorf("could not identify the recruiter in this message")
	}
	title := firstNonEmpty(extraction.Posting.Title, extraction.Posting.Role)
	if title == "" {
		return ImportResult{}, fmt.Errorf("could not identify the role in this message")
	}

	recruiter, err := a.Store.CreateRecruiter(ctx, domain.RecruiterInput{
		Name:   recruiterName,
		Agency: extraction.Recruiter.Agency,
		Email:  extraction.Recruiter.Email,
		Phone:  extraction.Recruiter.Phone,
		URL:    cleanOptionalURL(extraction.Recruiter.URL),
		Notes:  extraction.Recruiter.Notes,
	})
	if err != nil {
		return ImportResult{}, err
	}

	company := cleanCompanyName(extraction.Posting.Company)
	if strings.EqualFold(company, strings.TrimSpace(extraction.Recruiter.Agency)) {
		company = ""
	}
	in := domain.ManualPostingInput{
		ExternalID:  externalID,
		Title:       title,
		Company:     company,
		Role:        extraction.Posting.Role,
		Location:    extraction.Posting.Location,
		Workplace:   extraction.Posting.Workplace,
		Salary:      extraction.Posting.Salary,
		URL:         cleanOptionalURL(extraction.Posting.URL),
		Body:        text,
		Author:      recruiterName,
		RecruiterID: recruiter.ID,
	}
	in, err = normalizeManualPostingInput(in)
	if err != nil {
		return ImportResult{}, err
	}
	id, err := a.Store.CreateManualPosting(ctx, in)
	if err != nil {
		return ImportResult{}, err
	}
	if a.Worker != nil {
		a.Worker.Wake()
	}
	if a.ATS != nil {
		a.ATS.Wake()
	}
	return ImportResult{
		PostingID:        id,
		PostingHref:      fmt.Sprintf("/postings/%d", id),
		PostingTitle:     in.Title,
		Company:          in.Company,
		RecruiterID:      recruiter.ID,
		RecruiterName:    recruiterName,
		RecruiterAgency:  extraction.Recruiter.Agency,
		RecruiterCreated: recruiter.Created,
		PostingCreated:   true,
	}, nil
}

// UpdatePosting saves the editable fields of a posting and queues a fresh
// rating when the content changed.
func (a *App) UpdatePosting(ctx context.Context, id int64, in domain.PostingUpdate) (PostingDetail, error) {
	normalized, err := normalizePostingUpdate(in)
	if err != nil {
		return PostingDetail{}, err
	}
	urlChanged, err := a.Store.UpdatePosting(ctx, id, normalized)
	if err != nil {
		return PostingDetail{}, err
	}
	if a.Worker != nil {
		a.Worker.Wake()
	}
	if urlChanged && a.ATS != nil {
		a.ATS.Wake()
	}
	return a.GetPosting(ctx, id)
}

func normalizePostingUpdate(in domain.PostingUpdate) (domain.PostingUpdate, error) {
	normalized, err := normalizeManualPostingInput(domain.ManualPostingInput{
		Title:     in.Title,
		Company:   in.Company,
		Role:      in.Role,
		Location:  in.Location,
		Workplace: in.Workplace,
		Salary:    in.Salary,
		URL:       in.URL,
		Body:      in.Body,
	})
	if err != nil {
		return domain.PostingUpdate{}, err
	}
	return domain.PostingUpdate{
		Title:     normalized.Title,
		Company:   normalized.Company,
		Role:      normalized.Role,
		Location:  normalized.Location,
		Workplace: normalized.Workplace,
		Salary:    normalized.Salary,
		URL:       normalized.URL,
		Body:      normalized.Body,
	}, nil
}

func (a *App) openRouterClient(cfg store.Settings) *openrouter.Client {
	client := openrouter.New(cfg.OpenRouterKey, cfg.OpenRouterModel)
	if base := strings.TrimSpace(os.Getenv("GH_OPENROUTER_BASE_URL")); base != "" {
		client.BaseURL = base
	}
	return client
}

// cleanCompanyName drops placeholders a recruiter may use when the employer is
// withheld, so the posting keeps an honest unknown company.
func cleanCompanyName(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "confidential", "confidential company", "unknown", "undisclosed",
		"n/a", "na", "tbd", "not specified", "a startup", "stealth",
		"stealth startup", "unnamed":
		return ""
	}
	return strings.TrimSpace(name)
}

func cleanOptionalURL(raw string) string {
	u, err := normalizeWebsite(raw)
	if err != nil {
		return ""
	}
	return u
}

func messageHash(text string) string {
	normalized := strings.Join(strings.Fields(strings.ToLower(text)), " ")
	sum := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(sum[:])
}

func normalizeRecruiterInput(in domain.RecruiterInput) (domain.RecruiterInput, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Agency = strings.TrimSpace(in.Agency)
	in.Email = strings.TrimSpace(in.Email)
	in.Phone = strings.TrimSpace(in.Phone)
	in.Notes = strings.TrimSpace(in.Notes)
	if in.Name == "" {
		return domain.RecruiterInput{}, fmt.Errorf("recruiter name is empty")
	}
	if len(in.Name) > 200 || len(in.Agency) > 200 {
		return domain.RecruiterInput{}, fmt.Errorf("recruiter name or agency is too long")
	}
	if len(in.Email) > 320 || len(in.Phone) > 100 {
		return domain.RecruiterInput{}, fmt.Errorf("recruiter contact details are too long")
	}
	if len(in.Notes) > 64<<10 {
		return domain.RecruiterInput{}, fmt.Errorf("recruiter notes are larger than 64 KB")
	}
	url, err := normalizeWebsite(in.URL)
	if err != nil {
		return domain.RecruiterInput{}, err
	}
	in.URL = url
	return in, nil
}

func normalizeManualPostingInput(in domain.ManualPostingInput) (domain.ManualPostingInput, error) {
	in.Title = strings.TrimSpace(in.Title)
	in.Company = strings.TrimSpace(in.Company)
	in.Role = strings.TrimSpace(in.Role)
	in.Location = strings.TrimSpace(in.Location)
	in.Salary = strings.TrimSpace(in.Salary)
	in.Body = strings.TrimSpace(in.Body)
	if in.Title == "" {
		return domain.ManualPostingInput{}, fmt.Errorf("posting title is empty")
	}
	if len(in.Title) > 300 {
		return domain.ManualPostingInput{}, fmt.Errorf("posting title is too long")
	}
	if len(in.Company) > 300 || len(in.Role) > 300 || len(in.Location) > 300 || len(in.Salary) > 200 {
		return domain.ManualPostingInput{}, fmt.Errorf("posting details are too long")
	}
	if len(in.Body) > 64<<10 {
		return domain.ManualPostingInput{}, fmt.Errorf("posting notes are larger than 64 KB")
	}
	url, err := normalizeWebsite(in.URL)
	if err != nil {
		return domain.ManualPostingInput{}, fmt.Errorf("job URL: %w", err)
	}
	in.URL = url
	workplace, err := normalizeWorkplaceInput(in.Workplace)
	if err != nil {
		return domain.ManualPostingInput{}, err
	}
	in.Workplace = workplace
	return in, nil
}

func normalizeWorkplaceInput(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "unknown":
		return "", nil
	case "remote":
		return "remote", nil
	case "hybrid":
		return "hybrid", nil
	case "onsite", "on-site", "on site":
		return "onsite", nil
	default:
		return "", fmt.Errorf("workplace must be remote, hybrid, or onsite")
	}
}

// ---- applications ----

// ApplyView is the apply drawer payload.
type ApplyView = apply.View

// ApplyField is one application question.
type ApplyField = apply.Field

// ApplyOption is one selectable answer.
type ApplyOption = apply.Option

func (a *App) StartApplication(ctx context.Context, postingID int64) (ApplyView, error) {
	posting, err := a.Store.GetPosting(ctx, postingID)
	if err != nil {
		return ApplyView{}, err
	}
	application, _, err := a.Store.EnsureApplication(ctx, postingID)
	if err != nil {
		return ApplyView{}, err
	}
	return a.Apply.Start(ctx, posting, application.ID)
}

func (a *App) AnswerApplication(ctx context.Context, sessionID string, fields []ApplyField) (ApplyView, error) {
	values := make(map[string]string, len(fields))
	for _, field := range fields {
		if field.IsFile {
			continue
		}
		values[field.Key] = field.Value
	}
	return a.Apply.Answer(ctx, sessionID, values)
}

func (a *App) SubmitApplication(ctx context.Context, sessionID string) (ApplyView, error) {
	return a.Apply.Submit(ctx, sessionID)
}

func (a *App) ConfirmApplication(ctx context.Context, sessionID string) (ApplyView, error) {
	return a.Apply.Confirm(ctx, sessionID)
}

func (a *App) CancelApplication(ctx context.Context, sessionID string) error {
	return a.Apply.Cancel(ctx, sessionID)
}

func (a *App) CloseApplications() {
	if a.Apply != nil {
		a.Apply.CloseAll()
	}
}

// ---- linked jobs ----

// RecheckPostingATS queues one posting's linked job for a fresh check.
func (a *App) RecheckPostingATS(ctx context.Context, id int64) error {
	if err := a.Store.SetPostingATSPending(ctx, id); err != nil {
		return err
	}
	if a.ATS != nil {
		a.ATS.Wake()
	}
	return nil
}

// RecheckAllATS queues every posting for a fresh linked-job check.
func (a *App) RecheckAllATS(ctx context.Context) (int64, error) {
	n, err := a.Store.QueueAllATSChecks(ctx)
	if err != nil {
		return 0, err
	}
	if a.ATS != nil {
		a.ATS.Wake()
	}
	return n, nil
}

// ---- rating ----

func (a *App) RatePosting(ctx context.Context, id int64) error {
	if err := a.Store.SetPostingRatingPending(ctx, id); err != nil {
		return err
	}
	a.Worker.Wake()
	return nil
}

func (a *App) RateAll(ctx context.Context) (int, error) {
	n, err := a.Store.ResetRatings(ctx, false)
	if err != nil {
		return 0, err
	}
	a.Worker.Wake()
	return n, nil
}

func (a *App) RetryFailed(ctx context.Context) (int, error) {
	n, err := a.Store.ResetRatings(ctx, true)
	if err != nil {
		return 0, err
	}
	a.Worker.Wake()
	return n, nil
}

// ---- settings ----

func (a *App) SaveSettings(ctx context.Context, in SettingsInput) error {
	threshold, err := strconv.Atoi(strings.TrimSpace(in.Threshold))
	if err != nil || threshold < 0 || threshold > 100 {
		return fmt.Errorf("match threshold must be a number between 0 and 100")
	}
	model := strings.TrimSpace(in.Model)
	if model == "" {
		return fmt.Errorf("OpenRouter model is empty")
	}
	if strings.TrimSpace(in.ResumeJSON) != "" {
		if _, err := resume.Parse(in.ResumeJSON); err != nil {
			return err
		}
	}
	matchingNotes, err := normalizeMatchingNotes(in.MatchingNotes)
	if err != nil {
		return err
	}
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	current, err := a.Store.LoadSettings(ctx)
	if err != nil {
		return err
	}
	key := current.OpenRouterKey
	switch {
	case in.ClearKey:
		key = ""
	case strings.TrimSpace(in.APIKey) != "":
		key = strings.TrimSpace(in.APIKey)
	}
	cfg := store.Settings{
		OpenRouterKey:   key,
		OpenRouterModel: model,
		Threshold:       threshold,
		AutoAdd:         in.AutoAdd,
		ResumeJSON:      strings.TrimSpace(in.ResumeJSON),
		MatchingNotes:   matchingNotes,
		Preferences:     strings.TrimSpace(in.Preferences),
	}
	if err := a.Store.SaveSettings(ctx, cfg); err != nil {
		return err
	}
	session := strings.TrimSpace(in.RedditSession)
	if in.ClearRedditSession {
		session = ""
	} else if session == "" {
		session, err = a.Store.PluginSetting(ctx, "reddit", "session")
		if err != nil {
			return err
		}
	}
	if err := a.Store.SetPluginSetting(ctx, "reddit", "session", session); err != nil {
		return err
	}
	_ = a.Store.SetRatingError(ctx, "")
	if a.Worker != nil {
		a.Worker.Wake()
	}
	return nil
}

const MaxMatchingNotesBytes = 32 << 10

func normalizeMatchingNotes(raw string) (string, error) {
	notes := strings.TrimSpace(raw)
	if len(notes) > MaxMatchingNotesBytes {
		return "", fmt.Errorf("matching notes are larger than 32 KB")
	}
	return notes, nil
}

// GetMatchingNotes returns the freeform context used alongside the resume.
func (a *App) GetMatchingNotes(ctx context.Context) (string, error) {
	cfg, err := a.Store.LoadSettings(ctx)
	if err != nil {
		return "", err
	}
	return cfg.MatchingNotes, nil
}

// SetMatchingNotes replaces the freeform matching context.
func (a *App) SetMatchingNotes(ctx context.Context, raw string) (string, error) {
	notes, err := normalizeMatchingNotes(raw)
	if err != nil {
		return "", err
	}
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	cfg, err := a.Store.LoadSettings(ctx)
	if err != nil {
		return "", err
	}
	cfg.MatchingNotes = notes
	if err := a.Store.SaveSettings(ctx, cfg); err != nil {
		return "", err
	}
	if a.Worker != nil {
		a.Worker.Wake()
	}
	return notes, nil
}

// AppendMatchingNotes adds a paragraph to the existing matching context.
func (a *App) AppendMatchingNotes(ctx context.Context, raw string) (string, error) {
	addition, err := normalizeMatchingNotes(raw)
	if err != nil {
		return "", err
	}
	if addition == "" {
		return "", fmt.Errorf("matching notes are empty")
	}
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	cfg, err := a.Store.LoadSettings(ctx)
	if err != nil {
		return "", err
	}
	updated := addition
	if existing := strings.TrimSpace(cfg.MatchingNotes); existing != "" {
		updated = existing + "\n\n" + addition
	}
	if len(updated) > MaxMatchingNotesBytes {
		return "", fmt.Errorf("matching notes would be larger than 32 KB")
	}
	cfg.MatchingNotes = updated
	if err := a.Store.SaveSettings(ctx, cfg); err != nil {
		return "", err
	}
	if a.Worker != nil {
		a.Worker.Wake()
	}
	return updated, nil
}

func (a *App) TestOpenRouter(ctx context.Context, in SettingsInput) (KeyTest, error) {
	cfg, err := a.CurrentSettings(ctx)
	if err != nil {
		return KeyTest{}, err
	}
	key := strings.TrimSpace(in.APIKey)
	if key == "" {
		key = cfg.OpenRouterKey
	}
	if key == "" {
		return KeyTest{Message: "Add an API key first."}, nil
	}
	model := strings.TrimSpace(in.Model)
	if model == "" {
		model = cfg.OpenRouterModel
	}
	client := openrouter.New(key, model)
	if base := strings.TrimSpace(os.Getenv("GH_OPENROUTER_BASE_URL")); base != "" {
		client.BaseURL = base
	}
	info, err := client.CheckKey(ctx)
	if err != nil {
		return KeyTest{Message: err.Error()}, nil
	}
	out := KeyTest{OK: true, Label: info.Label, FreeTier: info.FreeTier}
	if info.Limit > 0 {
		out.Usage = fmt.Sprintf("$%.2f used of $%.2f", info.Usage, info.Limit)
	} else {
		out.Usage = fmt.Sprintf("$%.2f used, no hard limit", info.Usage)
	}
	out.SummaryLabel = "Key works"
	if out.Label != "" {
		out.SummaryLabel += ": " + out.Label
	}
	if out.Usage != "" {
		out.SummaryLabel += " · " + out.Usage
	}
	return out, nil
}

// ResumeSummary returns a short summary of the stored resume.
func (a *App) ResumeSummary(ctx context.Context) (resume.Summary, error) {
	cfg, err := a.Store.LoadSettings(ctx)
	if err != nil {
		return resume.Summary{}, err
	}
	return resume.Parse(cfg.ResumeJSON)
}

const resumePDFKind = "resume_pdf"

// ResumePDFStatus reports whether the cached application PDF matches the
// current master resume. It never renders.
func (a *App) ResumePDFStatus(ctx context.Context) (ResumePDFView, error) {
	cfg, err := a.Store.LoadSettings(ctx)
	if err != nil {
		return ResumePDFView{}, err
	}
	path := resume.PDFPath()
	if strings.TrimSpace(cfg.ResumeJSON) == "" {
		return ResumePDFView{Label: "Add a master resume first.", Path: path}, nil
	}
	file, err := a.Store.GetFile(ctx, resumePDFKind)
	if errors.Is(err, sql.ErrNoRows) {
		return ResumePDFView{Label: "Not generated yet.", Stale: true, Path: path}, nil
	}
	if err != nil {
		return ResumePDFView{}, err
	}
	key := a.PDF.CacheKey(cfg.ResumeJSON)
	if file.SHA256 != key {
		return ResumePDFView{Label: "Out of date.", Stale: true, SizeLabel: sizeLabel(len(file.Data)), Path: path}, nil
	}
	return ResumePDFView{
		Ready:          true,
		Name:           firstNonEmpty(file.Name, "resume.pdf"),
		Label:          firstNonEmpty(file.Name, "resume.pdf") + " · " + sizeLabel(len(file.Data)),
		Path:           path,
		SizeLabel:      sizeLabel(len(file.Data)),
		GeneratedLabel: syncedLabel(file.UpdatedAt),
	}, nil
}

// GenerateResumePDF renders and caches a fresh PDF regardless of the cache.
func (a *App) GenerateResumePDF(ctx context.Context) (ResumePDFView, error) {
	if _, _, err := a.EnsureResumePDF(ctx, true); err != nil {
		return ResumePDFView{Stale: true, Error: err.Error()}, nil
	}
	return a.ResumePDFStatus(ctx)
}

// EnsureResumePDF returns the cached PDF, rendering it when the resume has
// changed or force is set.
func (a *App) EnsureResumePDF(ctx context.Context, force bool) ([]byte, string, error) {
	cfg, err := a.Store.LoadSettings(ctx)
	if err != nil {
		return nil, "", err
	}
	if strings.TrimSpace(cfg.ResumeJSON) == "" {
		return nil, "", fmt.Errorf("add a master resume before applying")
	}
	if _, err := resume.Parse(cfg.ResumeJSON); err != nil {
		return nil, "", err
	}
	key := a.PDF.CacheKey(cfg.ResumeJSON)
	if !force {
		if file, err := a.Store.GetFile(ctx, resumePDFKind); err == nil && file.SHA256 == key && len(file.Data) > 0 {
			if err := resume.WritePDF(file.Data); err != nil {
				log.Printf("resume pdf copy: %v", err)
			}
			return file.Data, firstNonEmpty(file.Name, "resume.pdf"), nil
		}
	}
	pdf, err := a.PDF.Render(ctx, cfg.ResumeJSON)
	if err != nil {
		return nil, "", err
	}
	name := "resume.pdf"
	if err := a.Store.SaveFile(ctx, resumePDFKind, name, "application/pdf", key, pdf); err != nil {
		return nil, "", err
	}
	if err := resume.WritePDF(pdf); err != nil {
		log.Printf("resume pdf copy: %v", err)
	}
	return pdf, name, nil
}

func sizeLabel(n int) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
