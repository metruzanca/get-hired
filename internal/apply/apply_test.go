package apply

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/metruzanca/get-hired/internal/domain"
	"github.com/metruzanca/get-hired/internal/store"
)

type fakeResumes struct{}

func (fakeResumes) EnsureResumePDF(context.Context, bool) ([]byte, string, error) {
	return []byte("%PDF-1.4\nfake resume\n"), "resume.pdf", nil
}

func TestApplyDetectsLoginPage(t *testing.T) {
	if _, err := exec.LookPath("google-chrome"); err != nil {
		t.Skip("google-chrome is not installed")
	}
	t.Setenv("GH_BROWSER_DATA_DIR", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><body><form method="POST">
			<label for="email">Email</label><input id="email" name="email" type="email">
			<label for="password">Password</label><input id="password" name="password" type="password">
			<button type="submit">Sign in</button>
		</form></body></html>`)
	}))
	defer srv.Close()

	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	if err := st.SaveSettings(ctx, store.Settings{
		OpenRouterModel: "fake", Threshold: 65, AutoAdd: true,
		ResumeJSON: `{"basics":{"name":"Ada Lovelace","email":"ada@example.com"}}`,
	}); err != nil {
		t.Fatal(err)
	}
	src, err := st.AddSource(ctx, "test", "https://example.com/jobs", "Example")
	if err != nil {
		t.Fatal(err)
	}
	upserted, err := st.UpsertPostings(ctx, src.ID, []domain.PostingInput{{ExternalID: "1", Title: "Acme | Engineer"}})
	if err != nil {
		t.Fatal(err)
	}
	postingID := upserted.NewIDs[0]
	if err := st.CompleteATSCheck(ctx, postingID, domain.ATSPosting{
		Provider: domain.ATSWorkday,
		JobID:    "R1",
		URL:      srv.URL,
		ApplyURL: srv.URL,
		Status:   domain.ATSOpen,
	}); err != nil {
		t.Fatal(err)
	}
	posting, err := st.GetPosting(ctx, postingID)
	if err != nil {
		t.Fatal(err)
	}
	application, _, err := st.EnsureApplication(ctx, posting.ID)
	if err != nil {
		t.Fatal(err)
	}
	mgr := New(st, fakeResumes{}, Options{Headless: true, Timeout: 20 * time.Second})
	defer mgr.CloseAll()
	view, err := mgr.Start(ctx, posting, application.ID)
	if err != nil {
		t.Fatal(err)
	}
	if view.State != StateNeedsLogin {
		t.Fatalf("state = %q", view.State)
	}
}

func TestApplyFlow(t *testing.T) {
	if _, err := exec.LookPath("google-chrome"); err != nil {
		t.Skip("google-chrome is not installed")
	}
	t.Setenv("GH_BROWSER_DATA_DIR", t.TempDir())
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/submit" {
			fmt.Fprint(w, `<html><body><h1>Application submitted</h1><p>Thank you for applying.</p></body></html>`)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<html><body>
			<form method="POST" action="/submit">
				<label for="first_name">First Name*</label>
				<input id="first_name" name="first_name" required>
				<label for="last_name">Last Name*</label>
				<input id="last_name" name="last_name" required>
				<label for="email">Email*</label>
				<input id="email" name="email" type="email" required>
				<label for="phone">Phone</label>
				<input id="phone" name="phone" type="tel">
				<label for="question_1">Why do you want this role?*</label>
				<textarea id="question_1" name="question_1" required></textarea>
				<label for="resume">Resume*</label>
				<input id="resume" name="resume" type="file" required>
				<button type="submit">Submit application</button>
			</form>
		</body></html>`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	cfg := store.Settings{
		OpenRouterModel: "fake",
		Threshold:       65,
		AutoAdd:         true,
		ResumeJSON: `{"basics":{"name":"Ada Lovelace","email":"ada@example.com","phone":"555-0100",
			"location":{"city":"London","countryCode":"GB"},
			"profiles":[{"network":"LinkedIn","url":"https://linkedin.com/in/ada"}]}}`,
	}
	if err := st.SaveSettings(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	src, err := st.AddSource(ctx, "test", "https://example.com/jobs", "Example")
	if err != nil {
		t.Fatal(err)
	}
	upserted, err := st.UpsertPostings(ctx, src.ID, []domain.PostingInput{{
		ExternalID: "1",
		Title:      "Acme | Engineer",
		Company:    "Acme",
		Role:       "Engineer",
	}})
	if err != nil {
		t.Fatal(err)
	}
	postingID := upserted.NewIDs[0]
	if err := st.CompleteATSCheck(ctx, postingID, domain.ATSPosting{
		Provider: domain.ATSGreenhouse,
		JobID:    "1",
		URL:      srv.URL,
		ApplyURL: srv.URL,
		Status:   domain.ATSOpen,
	}); err != nil {
		t.Fatal(err)
	}
	posting, err := st.GetPosting(ctx, postingID)
	if err != nil {
		t.Fatal(err)
	}

	application, _, err := st.EnsureApplication(ctx, posting.ID)
	if err != nil {
		t.Fatal(err)
	}
	mgr := New(st, fakeResumes{}, Options{Headless: true, Timeout: 20 * time.Second})
	defer mgr.CloseAll()
	view, err := mgr.Start(ctx, posting, application.ID)
	if err != nil {
		t.Fatal(err)
	}
	if view.State != StateNeedsAnswers {
		t.Fatalf("state = %q, fields = %+v", view.State, view.Fields)
	}
	if view.Missing != 1 {
		t.Fatalf("missing = %d, fields = %+v", view.Missing, view.Fields)
	}
	values := map[string]string{}
	for _, field := range view.Fields {
		switch field.Label {
		case "First Name*":
			if field.Value != "Ada" {
				t.Fatalf("first name = %q", field.Value)
			}
		case "Email*":
			if field.Value != "ada@example.com" {
				t.Fatalf("email = %q", field.Value)
			}
		}
		if field.NeedsInput {
			values[field.Key] = "Because I like the mission."
		}
	}
	if len(values) != 1 {
		t.Fatalf("answers = %+v", values)
	}
	view, err = mgr.Answer(ctx, view.ID, values)
	if err != nil {
		t.Fatal(err)
	}
	if view.Missing != 0 || view.State != StateReview {
		t.Fatalf("after answer: state = %q missing = %d", view.State, view.Missing)
	}
	view, err = mgr.Submit(ctx, view.ID)
	if err != nil {
		t.Fatal(err)
	}
	if view.State != StateSubmitted {
		t.Fatalf("state = %q message = %q", view.State, view.Message)
	}
	if !strings.Contains(strings.ToLower(view.Confirmation), "submitted") {
		t.Fatalf("confirmation = %q", view.Confirmation)
	}
	got, err := st.GetApplication(ctx, application.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Stage != domain.StageApplied {
		t.Fatalf("stage = %q", got.Stage)
	}
	submissions, err := st.ListSubmissions(ctx, application.ID)
	if err != nil || len(submissions) != 1 {
		t.Fatalf("submissions = %+v err = %v", submissions, err)
	}
	if submissions[0].Status != "submitted" {
		t.Fatalf("submission = %+v", submissions[0])
	}
}
