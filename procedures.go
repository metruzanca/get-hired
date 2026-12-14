//go:generate go run github.com/metruzanca/gothic/cmd/gothic generate .

package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/metruzanca/get-hired/internal/app"
	"github.com/metruzanca/get-hired/internal/domain"
)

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

func (p procedures) DeletePosting(ctx context.Context, id int64) error {
	return p.app.DeletePosting(ctx, id)
}

func (p procedures) PastePosting(ctx context.Context, text string, recruiterID int64) (app.PasteResult, error) {
	return p.app.PastePosting(ctx, text, recruiterID)
}

func (p procedures) ImportRecruiterMessage(ctx context.Context, text string) (app.ImportResult, error) {
	return p.app.ImportRecruiterMessage(ctx, text)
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
