//go:generate go run github.com/metruzanca/gothic/cmd/gothic generate .

package main

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/metruzanca/cathedral"
	"github.com/metruzanca/get-hired/internal/app"
	"github.com/metruzanca/get-hired/internal/ats"
	"github.com/metruzanca/get-hired/internal/brief"
	"github.com/metruzanca/get-hired/internal/domain"
	mcpserver "github.com/metruzanca/get-hired/internal/mcp"
	"github.com/metruzanca/get-hired/internal/pluginhost"
	"github.com/metruzanca/get-hired/internal/questions"
	"github.com/metruzanca/get-hired/internal/rating"
	"github.com/metruzanca/get-hired/internal/store"
	"github.com/metruzanca/gothic"
)

//go:embed style.css
var styleCSS []byte

//go:embed favicon.svg
var faviconSVG []byte

type procedures struct {
	app *app.App
}

func (p procedures) Snapshot(ctx context.Context) (app.Snapshot, error) {
	return p.app.Snapshot(ctx)
}

func (p procedures) SyncAll(ctx context.Context) (app.SyncSummary, error) {
	return p.app.SyncAll(ctx), nil
}

func (p procedures) SyncSource(ctx context.Context, id int64) (app.SyncResult, error) {
	return p.app.SyncSource(ctx, id)
}

func (p procedures) Route(ctx context.Context, path string) (app.RouteView, error) {
	return p.app.Route(ctx, path)
}

func (p procedures) GetPosting(ctx context.Context, id int64) (app.PostingDetail, error) {
	return p.app.GetPosting(ctx, id)
}

func (p procedures) MoveApplication(ctx context.Context, id int64, stage string) error {
	return p.app.MoveApplication(ctx, id, stage)
}

func (p procedures) SetApplicationOutcome(ctx context.Context, id int64, outcome string) error {
	return p.app.SetApplicationOutcome(ctx, id, outcome)
}

func (p procedures) SetPostingHidden(ctx context.Context, id int64, hidden bool) error {
	return p.app.SetPostingHidden(ctx, id, hidden)
}

func (p procedures) GetApplication(ctx context.Context, id int64) (app.ApplicationDetail, error) {
	return p.app.GetApplication(ctx, id)
}

func (p procedures) AddNote(ctx context.Context, applicationID int64, body string) (app.ApplicationDetail, error) {
	return p.app.AddNote(ctx, applicationID, body)
}

func (p procedures) UpdateNote(ctx context.Context, applicationID int64, noteID int64, body string) (app.ApplicationDetail, error) {
	return p.app.UpdateNote(ctx, applicationID, noteID, body)
}

func (p procedures) DeleteNote(ctx context.Context, applicationID int64, noteID int64) (app.ApplicationDetail, error) {
	return p.app.DeleteNote(ctx, applicationID, noteID)
}

func (p procedures) AddMeeting(ctx context.Context, applicationID int64, kind string, startsAt string, duration string, attendees string, location string, link string, notes string) (app.ApplicationDetail, error) {
	in, err := meetingInput(kind, startsAt, duration, attendees, location, link, notes)
	if err != nil {
		return app.ApplicationDetail{}, err
	}
	return p.app.AddMeeting(ctx, applicationID, in)
}

func (p procedures) UpdateMeeting(ctx context.Context, applicationID int64, meetingID int64, kind string, startsAt string, duration string, attendees string, location string, link string, notes string, status string) (app.ApplicationDetail, error) {
	in, err := meetingInput(kind, startsAt, duration, attendees, location, link, notes)
	if err != nil {
		return app.ApplicationDetail{}, err
	}
	in.Status = status
	return p.app.UpdateMeeting(ctx, applicationID, meetingID, in)
}

func (p procedures) DeleteMeeting(ctx context.Context, applicationID int64, meetingID int64) (app.ApplicationDetail, error) {
	return p.app.DeleteMeeting(ctx, applicationID, meetingID)
}

func (p procedures) GenerateInterviewQuestions(ctx context.Context, applicationID int64) (app.ApplicationDetail, error) {
	return p.app.GenerateInterviewQuestionsAndWait(ctx, applicationID)
}

func (p procedures) UpdateInterviewQuestionText(ctx context.Context, applicationID int64, questionID int64, text string) (app.ApplicationDetail, error) {
	return p.app.UpdateInterviewQuestionText(ctx, applicationID, questionID, text)
}

func (p procedures) AskInterviewQuestion(ctx context.Context, applicationID int64, questionID int64, answer string) (app.ApplicationDetail, error) {
	return p.app.AskInterviewQuestion(ctx, applicationID, questionID, answer)
}

func (p procedures) DismissInterviewQuestion(ctx context.Context, applicationID int64, questionID int64) (app.ApplicationDetail, error) {
	return p.app.DismissInterviewQuestion(ctx, applicationID, questionID)
}

func (p procedures) RestoreInterviewQuestion(ctx context.Context, applicationID int64, questionID int64) (app.ApplicationDetail, error) {
	return p.app.RestoreInterviewQuestion(ctx, applicationID, questionID)
}

func meetingInput(kind, startsAt, duration, attendees, location, link, notes string) (domain.MeetingInput, error) {
	starts, err := time.ParseInLocation("2006-01-02T15:04", startsAt, time.Local)
	if err != nil {
		return domain.MeetingInput{}, fmt.Errorf("meeting needs a date and time")
	}
	minutes := 0
	if raw := strings.TrimSpace(duration); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return domain.MeetingInput{}, fmt.Errorf("meeting duration must be minutes")
		}
		minutes = n
	}
	return domain.MeetingInput{
		Kind: kind, StartsAt: starts, DurationMinutes: minutes,
		Attendees: attendees, Location: location, Link: link, Notes: notes,
	}, nil
}

func (p procedures) StartApplication(ctx context.Context, postingID int64) (app.ApplyView, error) {
	return p.app.StartApplication(ctx, postingID)
}

func (p procedures) AnswerApplication(ctx context.Context, sessionID string, fields []app.ApplyField) (app.ApplyView, error) {
	return p.app.AnswerApplication(ctx, sessionID, fields)
}

func (p procedures) SubmitApplication(ctx context.Context, sessionID string) (app.ApplyView, error) {
	return p.app.SubmitApplication(ctx, sessionID)
}

func (p procedures) ConfirmApplication(ctx context.Context, sessionID string) (app.ApplyView, error) {
	return p.app.ConfirmApplication(ctx, sessionID)
}

func (p procedures) CancelApplication(ctx context.Context, sessionID string) error {
	return p.app.CancelApplication(ctx, sessionID)
}

func (p procedures) RecheckPostingATS(ctx context.Context, id int64) error {
	return p.app.RecheckPostingATS(ctx, id)
}

func (p procedures) RecheckAllATS(ctx context.Context) (int64, error) {
	return p.app.RecheckAllATS(ctx)
}

func (p procedures) RatePosting(ctx context.Context, id int64) error {
	return p.app.RatePosting(ctx, id)
}

func (p procedures) RateAll(ctx context.Context) (int, error) {
	return p.app.RateAll(ctx)
}

func (p procedures) RetryFailed(ctx context.Context) (int, error) {
	return p.app.RetryFailed(ctx)
}

func (p procedures) PreviewRerate(ctx context.Context, source string, postedFrom string, postedTo string, onlyJobPostings bool, includeHidden bool) (app.ReratePreview, error) {
	return p.app.PreviewRerate(ctx, app.RerateQuery{
		Source: source, PostedFrom: postedFrom, PostedTo: postedTo,
		OnlyJobPostings: onlyJobPostings, IncludeHidden: includeHidden,
	})
}

func (p procedures) RerateMatching(ctx context.Context, source string, postedFrom string, postedTo string, onlyJobPostings bool, includeHidden bool) (int, error) {
	return p.app.RerateMatching(ctx, app.RerateQuery{
		Source: source, PostedFrom: postedFrom, PostedTo: postedTo,
		OnlyJobPostings: onlyJobPostings, IncludeHidden: includeHidden,
	})
}

func (p procedures) DeletePosting(ctx context.Context, id int64) error {
	return p.app.DeletePosting(ctx, id)
}

func (p procedures) PastePosting(ctx context.Context, text string, recruiterID int64) (app.PasteResult, error) {
	return p.app.PastePosting(ctx, text, recruiterID)
}

func (p procedures) UpdatePosting(ctx context.Context, id int64, title string, company string, role string, location string, workplace string, salary string, jobURL string, body string) (app.PostingDetail, error) {
	return p.app.UpdatePosting(ctx, id, domain.PostingUpdate{
		Title:     title,
		Company:   company,
		Role:      role,
		Location:  location,
		Workplace: workplace,
		Salary:    salary,
		URL:       jobURL,
		Body:      body,
	})
}

func (p procedures) CreateRecruiter(ctx context.Context, name string, agency string, email string, phone string, url string, notes string) (app.RecruiterCreated, error) {
	return p.app.CreateRecruiter(ctx, domain.RecruiterInput{
		Name: name, Agency: agency, Email: email, Phone: phone, URL: url, Notes: notes,
	})
}

func (p procedures) SaveRecruiter(ctx context.Context, id int64, name string, agency string, email string, phone string, url string, notes string) error {
	return p.app.SaveRecruiter(ctx, id, domain.RecruiterInput{
		Name: name, Agency: agency, Email: email, Phone: phone, URL: url, Notes: notes,
	})
}

func (p procedures) DeleteRecruiter(ctx context.Context, id int64) error {
	return p.app.DeleteRecruiter(ctx, id)
}

func (p procedures) GetRecruiter(ctx context.Context, id int64) (app.RecruiterDetail, error) {
	return p.app.GetRecruiter(ctx, id)
}

func (p procedures) SetPostingRecruiter(ctx context.Context, postingID int64, recruiterID int64) error {
	return p.app.SetPostingRecruiter(ctx, postingID, recruiterID)
}

func (p procedures) SaveRecruiterInteraction(ctx context.Context, id int64, recruiterID int64, kind string, direction string, occurredAt string, subject string, content string, notes string) (app.RecruiterDetail, error) {
	occurred, err := time.ParseInLocation("2006-01-02T15:04", strings.TrimSpace(occurredAt), time.Local)
	if err != nil {
		return app.RecruiterDetail{}, fmt.Errorf("interaction needs a date and time")
	}
	return p.app.SaveRecruiterInteraction(ctx, id, recruiterID, domain.RecruiterInteractionInput{
		Kind: kind, Direction: direction, OccurredAt: occurred,
		Subject: subject, Content: content, Notes: notes,
	})
}

func (p procedures) DeleteRecruiterInteraction(ctx context.Context, id int64) (app.RecruiterDetail, error) {
	return p.app.DeleteRecruiterInteractionAndReload(ctx, id)
}

func (p procedures) RefreshRecruiterBrief(ctx context.Context, recruiterID int64) (app.RecruiterDetail, error) {
	return p.app.RefreshRecruiterBriefAndWait(ctx, recruiterID)
}

func (p procedures) GetCompany(ctx context.Context, id int64) (app.CompanyDetail, error) {
	return p.app.GetCompany(ctx, id)
}

func (p procedures) CreateCompany(ctx context.Context, name string, website string, notes string) (app.CompanyCreated, error) {
	return p.app.CreateCompany(ctx, name, website, notes)
}

func (p procedures) SaveCompany(ctx context.Context, id int64, website string, notes string) error {
	return p.app.SaveCompany(ctx, id, website, notes)
}

func (p procedures) RenameCompany(ctx context.Context, id int64, name string) (int64, error) {
	return p.app.RenameCompany(ctx, id, name)
}

func (p procedures) SaveSettings(
	ctx context.Context,
	key string,
	clearKey bool,
	model string,
	threshold string,
	autoAdd bool,
	resumeJSON string,
	matchingNotes string,
	preferences string,
	redditSession string,
	clearRedditSession bool,
) error {
	return p.app.SaveSettings(ctx, app.SettingsInput{
		APIKey:             key,
		ClearKey:           clearKey,
		Model:              model,
		Threshold:          threshold,
		AutoAdd:            autoAdd,
		ResumeJSON:         resumeJSON,
		MatchingNotes:      matchingNotes,
		Preferences:        preferences,
		RedditSession:      redditSession,
		ClearRedditSession: clearRedditSession,
	})
}

func (p procedures) TestOpenRouter(ctx context.Context, key string, model string) (app.KeyTest, error) {
	return p.app.TestOpenRouter(ctx, app.SettingsInput{APIKey: key, Model: model})
}

func (p procedures) GenerateResumePDF(ctx context.Context) (app.ResumePDFView, error) {
	return p.app.GenerateResumePDF(ctx)
}

func (p procedures) SetSourceEnabled(ctx context.Context, id int64, enabled bool) error {
	return p.app.SetSourceEnabled(ctx, id, enabled)
}

const extraHead = `<script>
(() => {
  document.addEventListener("dragover", (event) => {
    const target = event.target;
    if (target instanceof Element && target.closest("[data-drop-stage]")) {
      event.preventDefault();
    }
  });
  document.addEventListener("dragstart", (event) => {
    const target = event.target;
    if (!(target instanceof Element)) return;
    const card = target.closest("[data-drag-posting]");
    if (!card || !event.dataTransfer) return;
    event.dataTransfer.setData("text/plain", card.getAttribute("data-drag-posting") || "");
    event.dataTransfer.effectAllowed = "move";
  });
  setInterval(() => {
    if (!document.querySelector("[data-auto-refresh]")) return;
    const trigger = document.querySelector("[data-refresh-trigger]");
    if (trigger) trigger.click();
  }, 4000);
})();
</script>`

func main() {
	st, err := store.Open(env("GH_DB", "./data/get-hired.db"))
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer st.Close()

	httpClient := &http.Client{Timeout: 30 * time.Second}
	cool := pluginhost.NewCooldown()
	registry := pluginhost.LoadWithSettings(env("GH_PLUGINS_DIR", "./plugins"), httpClient, cool,
		func(ctx context.Context, plugin, key string) (string, error) {
			return st.PluginSetting(ctx, plugin, key)
		})
	defer registry.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var application *app.App
	worker := rating.New(st, func(ctx context.Context) (store.Settings, error) {
		return application.CurrentSettings(ctx)
	}, envInt("GH_RATING_CONCURRENCY", 3))
	atsWorker := ats.New(st, ats.NewChecker(httpClient))
	briefWorker := brief.New(st, func(ctx context.Context) (store.Settings, error) {
		return application.CurrentSettings(ctx)
	})
	questionWorker := questions.New(st, func(ctx context.Context) (store.Settings, error) {
		return application.CurrentSettings(ctx)
	})
	application = app.New(st, registry, worker, os.Getenv("OPENROUTER_API_KEY"))
	application.SetATSWorker(atsWorker)
	application.SetBriefWorker(briefWorker)
	application.SetQuestionWorker(questionWorker)
	defer application.CloseApplications()
	worker.Start(ctx)
	defer worker.Stop()
	atsWorker.Start(ctx)
	defer atsWorker.Stop()
	briefWorker.Start(ctx)
	defer briefWorker.Stop()
	questionWorker.Start(ctx)
	defer questionWorker.Stop()

	if err := application.EnsurePluginSources(ctx); err != nil {
		log.Printf("ensure plugin sources: %v", err)
	}
	startAutoSync(ctx, application, syncInterval())

	addr := env("GH_ADDR", "0.0.0.0:8080")
	if port := strings.TrimSpace(os.Getenv("PORT")); port != "" {
		addr = "0.0.0.0:" + port
	}

	s := cathedral.NewServer(cathedral.WithAddr(addr), cathedral.WithHealth(cathedral.HealthPath))
	username := strings.TrimSpace(os.Getenv("GH_USERNAME"))
	password := os.Getenv("GH_PASSWORD")
	if username != "" || password != "" {
		if username == "" || password == "" {
			log.Fatal("GH_USERNAME and GH_PASSWORD must both be set to enable auth")
		}
		s.Use(newAuthGate(username, password, assetHref("/style.css", styleCSS)).middleware)
	}
	RegisterProcedures(s, procedures{app: application})
	s.Handle("/mcp", mcpserver.NewHandler(application, os.Getenv("GH_MCP_TOKEN")))
	s.Asset("/style.css", styleCSS)
	s.Asset("/favicon.svg", faviconSVG)
	s.MountApp("/", gothic.NewAppFunc(func(r *http.Request) Model {
		return NewModel(application, r.URL.Path)
	}), gothic.WithDocument(gothic.Document{
		Title:       "get hired",
		SiteName:    "get hired",
		Description: "A pluggable personal job board with AI match ratings.",
		Icons:       []gothic.Icon{{Href: "/favicon.svg", Type: "image/svg+xml"}},
		Styles:      []string{assetHref("/style.css", styleCSS)},
		ExtraHead:   extraHead,
	}))

	if err := s.Run(context.Background()); err != nil {
		if strings.Contains(err.Error(), "address already in use") {
			log.Fatalf("%v\nset GH_ADDR to another address, for example GH_ADDR=0.0.0.0:8788", err)
		}
		log.Fatal(err)
	}
}

func assetHref(path string, data []byte) string {
	sum := sha256.Sum256(data)
	return path + "?v=" + hex.EncodeToString(sum[:6])
}

func env(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func envInt(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return fallback
	}
	return n
}

// syncInterval parses GH_SYNC_INTERVAL. An empty or invalid value disables
// automatic sync. Intervals shorter than a minute are clamped so a typo cannot
// hammer every source.
func syncInterval() time.Duration {
	raw := strings.TrimSpace(os.Getenv("GH_SYNC_INTERVAL"))
	if raw == "" {
		return 0
	}
	interval, err := time.ParseDuration(raw)
	if err != nil || interval <= 0 {
		log.Printf("GH_SYNC_INTERVAL %q is not a positive duration, auto sync is off", raw)
		return 0
	}
	if interval < time.Minute {
		log.Printf("GH_SYNC_INTERVAL %q is shorter than a minute, using 1m", raw)
		return time.Minute
	}
	return interval
}

func startAutoSync(ctx context.Context, application *app.App, interval time.Duration) {
	if interval <= 0 {
		return
	}
	go func() {
		run := func() {
			summary := application.SyncDue(ctx, interval)
			if len(summary.Results) > 0 || len(summary.Errors) > 0 {
				log.Printf("auto sync: %s", summary.Message)
			}
			for _, failure := range summary.Errors {
				log.Printf("auto sync error: %s", failure)
			}
		}
		run()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				run()
			}
		}
	}()
}
