// Package apply drives the browser through ATS application forms. It fills
// known fields, surfaces the rest to the app, and records the submission.
package apply

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/metruzanca/get-hired/internal/ats"
	"github.com/metruzanca/get-hired/internal/browser"
	"github.com/metruzanca/get-hired/internal/domain"
	"github.com/metruzanca/get-hired/internal/resume"
	"github.com/metruzanca/get-hired/internal/store"
)

// States for one application session.
const (
	StateNeedsLogin   = "needs_login"
	StateNeedsAnswers = "needs_answers"
	StateReview       = "review"
	StateSubmitted    = "submitted"
	StateFailed       = "failed"
	StateCancelled    = "cancelled"
)

// ResumeSource supplies the cached application PDF.
type ResumeSource interface {
	EnsureResumePDF(ctx context.Context, force bool) ([]byte, string, error)
}

// Options controls browser launches.
type Options struct {
	Headless   bool
	ChromePath string
	Timeout    time.Duration
}

// OptionsFromEnv reads the apply environment switches.
func OptionsFromEnv() Options {
	return Options{
		Headless:   envBool("GH_APPLY_HEADLESS"),
		ChromePath: strings.TrimSpace(os.Getenv("GH_CHROME_PATH")),
		Timeout:    30 * time.Second,
	}
}

func envBool(key string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// View is the apply drawer payload.
type View struct {
	ID            string
	PostingID     int64
	Provider      string
	ProviderLabel string
	State         string
	StateLabel    string
	URL           string
	Title         string
	Fields        []Field
	Missing       int
	Message       string
	Error         string
	Confirmation  string
}

type session struct {
	id           string
	postingID    int64
	appID        int64
	provider     string
	browser      *browser.Session
	fields       []browser.Field
	values       map[string]string
	state        string
	message      string
	confirmation string
	resumeName   string
	resumePDF    []byte
	createdAt    time.Time
}

// Manager owns the interactive application sessions. Applications are
// intentionally serialized: a person is answering one form at a time.
type Manager struct {
	mu       sync.Mutex
	opMu     sync.Mutex
	sessions map[string]*session
	store    *store.Store
	resumes  ResumeSource
	opts     Options
}

func New(st *store.Store, resumes ResumeSource, opts Options) *Manager {
	if opts.Timeout <= 0 {
		opts.Timeout = 30 * time.Second
	}
	return &Manager{
		sessions: map[string]*session{},
		store:    st,
		resumes:  resumes,
		opts:     opts,
	}
}

// Start opens the application page and pre-fills what the resume provides.
func (m *Manager) Start(ctx context.Context, posting domain.Posting) (View, error) {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	ref, ok := ats.Detect(posting.ATSApplyURL)
	if !ok && posting.ATSURL != "" {
		ref, ok = ats.Detect(posting.ATSURL)
	}
	if !ok && posting.ATSProvider != "" && strings.TrimSpace(posting.ATSApplyURL) != "" {
		// The ATS worker may have resolved an embedded or custom-domain link
		// that Detect cannot parse from the stored URL alone.
		ref = ats.Ref{
			Provider: posting.ATSProvider,
			JobID:    posting.ATSJobID,
			URL:      firstNonEmpty(posting.ATSURL, posting.ATSApplyURL),
			ApplyURL: posting.ATSApplyURL,
		}
		ok = true
	}
	if !ok {
		return View{}, fmt.Errorf("this posting does not have a supported application link")
	}
	if posting.ATSProvider != "" && posting.ATSProvider != ref.Provider {
		return View{}, fmt.Errorf("the linked job provider changed, re-check the posting first")
	}

	m.mu.Lock()
	for _, existing := range m.sessions {
		if existing.postingID == posting.ID && existing.state != StateFailed && existing.state != StateSubmitted && existing.state != StateCancelled {
			view := viewFor(existing)
			m.mu.Unlock()
			return view, nil
		}
	}
	m.mu.Unlock()

	pdf, resumeName, err := m.resumes.EnsureResumePDF(ctx, false)
	if err != nil {
		return View{}, err
	}
	cfg, err := m.store.LoadSettings(ctx)
	if err != nil {
		return View{}, err
	}
	profile := resume.ProfileFromJSON(cfg.ResumeJSON)
	saved, err := m.savedAnswers(ctx)
	if err != nil {
		return View{}, err
	}

	profileDir := browser.ProfileDir(ref.Provider)
	if ref.Provider == domain.ATSWorkday && ref.Tenant != "" {
		profileDir = browser.ProfileDir("workday", ref.Tenant)
	}
	b, err := browser.Launch(ctx, browser.Options{
		Headless:   m.opts.Headless,
		ChromePath: m.opts.ChromePath,
		ProfileDir: profileDir,
		Timeout:    m.opts.Timeout,
	})
	if err != nil {
		return View{}, err
	}

	applyURL := applicationURL(ref, posting.ATSApplyURL)
	appID, err := m.store.CreateApplication(ctx, posting.ID, ref.Provider, applyURL)
	if err != nil {
		b.Close()
		return View{}, err
	}
	s := &session{
		id:         fmt.Sprintf("%d-%d", time.Now().UnixNano(), posting.ID),
		postingID:  posting.ID,
		appID:      appID,
		provider:   ref.Provider,
		browser:    b,
		values:     map[string]string{},
		state:      StateNeedsAnswers,
		resumeName: resumeName,
		resumePDF:  pdf,
		createdAt:  time.Now(),
	}

	if err := b.Goto(applyURL); err != nil {
		b.Close()
		return View{}, fmt.Errorf("open application: %w", err)
	}
	b.Wait(1500)
	if _, err := m.loadPage(ctx, s, profile, saved); err != nil {
		b.Close()
		return View{}, err
	}

	m.mu.Lock()
	m.sessions[s.id] = s
	m.mu.Unlock()
	return viewFor(s), nil
}

// Answer fills the user's answers, advances to a new page when needed, and
// remembers reusable answers.
func (m *Manager) Answer(ctx context.Context, id string, values map[string]string) (View, error) {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.mu.Lock()
	s, ok := m.sessions[id]
	m.mu.Unlock()
	if !ok {
		return View{}, fmt.Errorf("application session not found or expired")
	}
	if s.state == StateSubmitted || s.state == StateCancelled {
		return viewFor(s), nil
	}
	for key, value := range values {
		s.values[key] = strings.TrimSpace(value)
	}
	if err := m.remember(ctx, s, values); err != nil {
		log.Printf("apply: remember answers: %v", err)
	}
	cfg, err := m.store.LoadSettings(ctx)
	if err != nil {
		return View{}, err
	}
	saved, _ := m.savedAnswers(ctx)
	if _, err := m.loadPage(ctx, s, resume.ProfileFromJSON(cfg.ResumeJSON), saved); err != nil {
		return View{}, err
	}
	return viewFor(s), nil
}

// Submit clicks the primary button. A continue button advances the wizard and
// returns the next page; a submit button waits for the confirmation.
func (m *Manager) Submit(ctx context.Context, id string) (View, error) {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.mu.Lock()
	s, ok := m.sessions[id]
	m.mu.Unlock()
	if !ok {
		return View{}, fmt.Errorf("application session not found or expired")
	}
	if s.state == StateSubmitted {
		return viewFor(s), nil
	}
	if err := s.browser.Fill(s.fields, s.values); err != nil {
		s.message = err.Error()
	}
	if err := uploadResume(s.browser, s.fields, s.resumeName, s.resumePDF); err != nil {
		s.message = firstNonEmpty(s.message, err.Error())
	}
	buttons, err := s.browser.DiscoverButtons()
	if err != nil {
		return View{}, err
	}
	button, ok := browser.SubmitButton(buttons)
	if !ok {
		s.message = "No submit or continue button was found. Use the browser window to finish, then click Confirm submitted."
		s.state = StateReview
		return viewFor(s), nil
	}
	label := strings.ToLower(strings.TrimSpace(button.Label))
	advancing := strings.Contains(label, "continue") || strings.Contains(label, "next") || strings.Contains(label, "save")
	if err := s.browser.Click(button.Selector); err != nil {
		return View{}, fmt.Errorf("click %s: %w", button.Label, err)
	}
	s.browser.Wait(2500)
	if advancing && !strings.Contains(label, "submit") {
		cfg, _ := m.store.LoadSettings(ctx)
		saved, _ := m.savedAnswers(ctx)
		if _, err := m.loadPage(ctx, s, resume.ProfileFromJSON(cfg.ResumeJSON), saved); err != nil {
			return View{}, err
		}
		if s.state == StateNeedsLogin {
			s.message = "The next step needs attention in the browser. Finish it or sign in, then click Check again."
		} else {
			s.message = "Next page loaded. Answer any new questions and continue."
		}
		return viewFor(s), nil
	}
	s.browser.Wait(2500)
	body, _ := s.browser.Page().InnerText("body")
	if submittedText(body) {
		return m.finalize(ctx, s, firstNonEmpty(confirmationText(body), "Application submitted."))
	}
	s.state = StateReview
	s.message = "The browser is open. Check the page for validation errors or a final confirmation, then click Confirm submitted."
	return viewFor(s), nil
}

// Confirm manually records an application the user finished in the browser.
func (m *Manager) Confirm(ctx context.Context, id string) (View, error) {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.mu.Lock()
	s, ok := m.sessions[id]
	m.mu.Unlock()
	if !ok {
		return View{}, fmt.Errorf("application session not found or expired")
	}
	return m.finalize(ctx, s, "Marked submitted by the user.")
}

// Cancel closes the browser and marks the attempt cancelled.
func (m *Manager) Cancel(ctx context.Context, id string) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.mu.Lock()
	s, ok := m.sessions[id]
	if ok {
		delete(m.sessions, id)
	}
	m.mu.Unlock()
	if !ok {
		return nil
	}
	if s.browser != nil {
		s.browser.Close()
	}
	return m.store.FailApplication(ctx, s.appID, "cancelled by user")
}

// Status returns the current view for a session.
func (m *Manager) Status(id string) (View, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return View{}, false
	}
	return viewFor(s), true
}

// CloseAll closes every open browser. It is called on shutdown.
func (m *Manager) CloseAll() {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.mu.Lock()
	sessions := make([]*session, 0, len(m.sessions))
	for _, s := range m.sessions {
		sessions = append(sessions, s)
	}
	m.sessions = map[string]*session{}
	m.mu.Unlock()
	for _, s := range sessions {
		if s.browser != nil {
			s.browser.Close()
		}
	}
}

func (m *Manager) finalize(ctx context.Context, s *session, confirmation string) (View, error) {
	s.confirmation = confirmation
	s.state = StateSubmitted
	answers, _ := json.Marshal(s.values)
	if err := m.store.CompleteApplication(ctx, s.appID, confirmation, string(answers)); err != nil {
		return View{}, err
	}
	if err := m.store.MovePosting(ctx, s.postingID, domain.StageApplied); err != nil {
		log.Printf("apply: move posting %d to applied: %v", s.postingID, err)
	}
	if posting, err := m.store.GetPosting(ctx, s.postingID); err == nil && posting.CompanyID != 0 {
		if company, err := m.store.GetCompany(ctx, posting.CompanyID); err == nil && company.AppliedOn == "" {
			_ = m.store.SetCompanyApplied(ctx, posting.CompanyID, time.Now().Format("2006-01-02"))
		}
	}
	if s.browser != nil {
		s.browser.Close()
		s.browser = nil
	}
	m.mu.Lock()
	delete(m.sessions, s.id)
	m.mu.Unlock()
	return viewFor(s), nil
}

// loadPage prepares the current page, discovers its fields, pre-fills what it
// can, and updates the session state. It returns true when the browser needs
// the user, such as a login or an apply-choice page.
func (m *Manager) loadPage(ctx context.Context, s *session, profile resume.Profile, saved map[string]string) (bool, error) {
	if s.provider == domain.ATSWorkday {
		prepareWorkday(s.browser, s.resumeName, s.resumePDF)
	}
	s.browser.Wait(500)
	if looksLikeLogin(s.browser) {
		s.fields = nil
		s.state = StateNeedsLogin
		s.message = m.loginMessage("Sign in to the employer site in the browser window, then click Check again.")
		return true, nil
	}
	fields, err := s.browser.DiscoverFields()
	if err != nil {
		return false, err
	}
	if len(fields) == 0 {
		s.browser.Wait(1500)
		fields, err = s.browser.DiscoverFields()
		if err != nil {
			return false, err
		}
	}
	if len(fields) == 0 {
		s.fields = nil
		s.state = StateNeedsLogin
		s.message = m.loginMessage("Use the browser window to choose an application option, sign in, or finish the current step, then click Check again.")
		return true, nil
	}
	s.fields = fields
	for _, field := range fields {
		if _, exists := s.values[field.Key]; exists {
			continue
		}
		if value, ok := matchField(field, profile, saved); ok {
			s.values[field.Key] = value
		}
	}
	if err := s.browser.Fill(fields, s.values); err != nil {
		s.message = err.Error()
	}
	if err := uploadResume(s.browser, fields, s.resumeName, s.resumePDF); err != nil {
		s.message = firstNonEmpty(s.message, err.Error())
	}
	if refreshed, err := s.browser.DiscoverFields(); err == nil && len(refreshed) > 0 {
		s.fields = refreshed
	}
	updateState(s)
	return false, nil
}

func (m *Manager) loginMessage(message string) string {
	if m.opts.Headless {
		return message + " The application browser is running headless; unset GH_APPLY_HEADLESS to see it."
	}
	return message
}

func looksLikeLogin(b *browser.Session) bool {
	url := strings.ToLower(b.URL())
	for _, marker := range []string{"/login", "/signin", "/sign-in", "/register", "/create-account"} {
		if strings.Contains(url, marker) {
			return true
		}
	}
	if b.HasSelector("input[type=password]") {
		return true
	}
	return false
}

func (m *Manager) remember(ctx context.Context, s *session, values map[string]string) error {
	if len(values) == 0 {
		return nil
	}
	byKey := map[string]browser.Field{}
	for _, field := range s.fields {
		byKey[field.Key] = field
	}
	var answers []store.ApplicationAnswer
	for key, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		field, ok := byKey[key]
		if !ok || field.Type == "file" {
			continue
		}
		answers = append(answers, store.ApplicationAnswer{
			Key:       questionKey(field),
			Text:      field.Label,
			FieldType: field.Type,
			Answer:    value,
		})
	}
	return m.store.SaveApplicationAnswers(ctx, answers)
}

func (m *Manager) savedAnswers(ctx context.Context) (map[string]string, error) {
	list, err := m.store.ListApplicationAnswers(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(list))
	for _, answer := range list {
		out[answer.Key] = answer.Answer
	}
	return out, nil
}

func viewFor(s *session) View {
	view := View{
		ID:            s.id,
		PostingID:     s.postingID,
		Provider:      s.provider,
		ProviderLabel: providerLabel(s.provider),
		State:         s.state,
		StateLabel:    stateLabel(s.state),
		Message:       s.message,
		Confirmation:  s.confirmation,
	}
	if s.browser != nil {
		view.URL = s.browser.URL()
	}
	for index, field := range s.fields {
		value := s.values[field.Key]
		if value == "" {
			value = field.Value
		}
		isFile := field.Type == "file"
		if isFile && !relevantFileField(field.Label) {
			continue
		}
		needs := field.Required && strings.TrimSpace(value) == "" && !isFile
		if field.Type == "checkbox" && value != "" {
			needs = false
		}
		note := ""
		if isFile {
			if strings.Contains(strings.ToLower(field.Label), "cover") {
				note = "Add a cover letter in the browser window."
			} else {
				note = "Your generated resume PDF is attached automatically."
			}
		}
		out := Field{
			Index:       index,
			Key:         field.Key,
			Label:       field.Label,
			Type:        field.Type,
			Value:       value,
			Placeholder: field.Placeholder,
			Section:     field.Section,
			Required:    field.Required,
			Prefilled:   strings.TrimSpace(value) != "",
			NeedsInput:  needs,
			IsFile:      isFile,
			Note:        note,
		}
		for _, opt := range field.Options {
			out.Options = append(out.Options, Option{Label: opt.Label, Value: opt.Value})
		}
		if needs {
			view.Missing++
		}
		view.Fields = append(view.Fields, out)
	}
	return view
}

func providerLabel(provider string) string {
	switch provider {
	case domain.ATSGreenhouse:
		return "Greenhouse"
	case domain.ATSAshby:
		return "Ashby"
	case domain.ATSWorkday:
		return "Workday"
	default:
		return provider
	}
}

func stateLabel(state string) string {
	switch state {
	case StateNeedsLogin:
		return "Needs attention"
	case StateNeedsAnswers:
		return "Needs answers"
	case StateReview:
		return "Review"
	case StateSubmitted:
		return "Submitted"
	case StateFailed:
		return "Failed"
	case StateCancelled:
		return "Cancelled"
	default:
		return state
	}
}

func updateState(s *session) {
	view := viewFor(s)
	if view.Missing > 0 {
		s.state = StateNeedsAnswers
	} else {
		s.state = StateReview
	}
}

func applicationURL(ref ats.Ref, fallback string) string {
	if ref.Provider == domain.ATSGreenhouse && ref.Board != "" && ref.JobID != "" {
		return "https://boards.greenhouse.io/embed/job_app?for=" + ref.Board + "&token=" + ref.JobID
	}
	if strings.TrimSpace(fallback) != "" {
		return fallback
	}
	return ref.ApplyURL
}

func relevantFileField(label string) bool {
	label = strings.ToLower(label)
	for _, token := range []string{"resume", "cv", "curriculum", "cover letter", "attach"} {
		if strings.Contains(label, token) {
			return true
		}
	}
	return false
}

func uploadResume(b *browser.Session, fields []browser.Field, name string, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	var chosen *browser.Field
	for i := range fields {
		field := &fields[i]
		if field.Type != "file" {
			continue
		}
		label := strings.ToLower(field.Label)
		if strings.Contains(label, "resume") || strings.Contains(label, "cv") || strings.Contains(label, "curriculum") {
			chosen = field
			break
		}
	}
	if chosen == nil {
		for i := range fields {
			if fields[i].Type != "file" {
				continue
			}
			if strings.Contains(strings.ToLower(fields[i].Label), "cover") {
				continue
			}
			chosen = &fields[i]
			break
		}
	}
	if chosen == nil {
		return nil
	}
	if name == "" {
		name = "resume.pdf"
	}
	return b.UploadFile(*chosen, name, "application/pdf", data)
}

func prepareWorkday(b *browser.Session, resumeName string, resumePDF []byte) {
	// Never click an Apply button while a form is on screen. On the final
	// wizard page it is the submit button.
	if fields, err := b.DiscoverFields(); err == nil && len(fields) > 0 {
		return
	}
	b.SetOneShotFile(resumeName, "application/pdf", resumePDF)
	click := func(match func(string) bool) bool {
		buttons, err := b.DiscoverButtons()
		if err != nil {
			return false
		}
		for _, button := range buttons {
			if match(strings.ToLower(strings.TrimSpace(button.Label))) {
				if b.Click(button.Selector) == nil {
					b.Wait(2000)
					return true
				}
			}
		}
		return false
	}
	// Workday can parse the uploaded resume into My Information and My
	// Experience. Try that before asking the user to retype their history.
	autofill := func(label string) bool {
		return strings.Contains(label, "autofill with resume") || strings.Contains(label, "autofill resume")
	}
	lastApplication := func(label string) bool {
		return strings.Contains(label, "last application") || strings.Contains(label, "previous application")
	}
	manual := func(label string) bool {
		return strings.Contains(label, "apply manually") || strings.Contains(label, "apply manually instead")
	}
	if click(autofill) {
		return
	}
	if click(lastApplication) {
		return
	}
	if click(manual) {
		return
	}
	// Some tenants show one Apply button first, then the choice page.
	if click(func(label string) bool { return label == "apply" }) {
		if click(autofill) || click(lastApplication) {
			return
		}
		click(manual)
	}
}

func submittedText(body string) bool {
	body = strings.ToLower(body)
	for _, phrase := range []string{
		"application submitted", "application received", "successfully submitted",
		"thank you for applying", "thanks for applying", "we have received your application",
		"your application has been submitted",
	} {
		if strings.Contains(body, phrase) {
			return true
		}
	}
	return false
}

func confirmationText(body string) string {
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if len(line) < 4 || len(line) > 200 {
			continue
		}
		lower := strings.ToLower(line)
		if strings.Contains(lower, "submitted") || strings.Contains(lower, "received your application") || strings.Contains(lower, "thank you for applying") {
			return line
		}
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// ErrNoSession is returned when a session has expired.
var ErrNoSession = errors.New("application session not found or expired")
