package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/metruzanca/get-hired/pluginapi"
	oldreddit "github.com/metruzanca/old-reddit-client"
)

const listingFixture = `<!doctype html>
<html><body>
<div id="siteTable" class="sitetable linklisting">
  <div class="thing link" data-fullname="t3_aaa111" data-permalink="/r/RemoteJobs/comments/aaa111/senior_go_engineer/" data-url="https://example.com/jobs/go" data-author="alice" data-subreddit="RemoteJobs" data-type="self" data-timestamp="1795500000">
    <a class="title" href="https://www.reddit.com/r/RemoteJobs/comments/aaa111/senior_go_engineer/">[Hiring] Senior Go Engineer (Remote)</a>
    <div class="usertext-body"><div class="md">
      <p>We are hiring a Go engineer for our platform team.</p>
      <p>Apply at <a href="https://example.com/apply">example.com/apply</a></p>
    </div></div>
    <time datetime="2026-12-01T12:00:00Z"></time>
  </div>
  <div class="thing link" data-fullname="t3_bbb222" data-permalink="/r/RemoteJobs/comments/bbb222/platform_role/" data-url="https://jobs.example.org/platform" data-author="bob" data-subreddit="RemoteJobs" data-type="link" data-timestamp="1795500100">
    <a class="title" href="https://www.reddit.com/r/RemoteJobs/comments/bbb222/platform_role/">Platform Engineer at Example Org</a>
    <time datetime="2026-12-01T12:05:00Z"></time>
  </div>
  <div class="thing link" data-fullname="t3_ccc333" data-permalink="/r/RemoteJobs/comments/ccc333/deleted/" data-author="[deleted]" data-subreddit="RemoteJobs" data-type="self" data-timestamp="1795500200">
    <a class="title" href="https://www.reddit.com/r/RemoteJobs/comments/ccc333/deleted/">Deleted post</a>
  </div>
</div>
</body></html>`

func TestKeepPost(t *testing.T) {
	tests := []struct {
		name string
		sub  string
		post oldreddit.Post
		want bool
	}{
		{
			name: "remote jobs keeps any post",
			sub:  "RemoteJobs",
			post: oldreddit.Post{Fullname: "t3_1", Title: "Backend role", Author: "alice"},
			want: true,
		},
		{
			name: "deleted author skipped",
			sub:  "RemoteJobs",
			post: oldreddit.Post{Fullname: "t3_1", Title: "Backend role", Author: "[deleted]"},
			want: false,
		},
		{
			name: "forhire keeps hiring tag",
			sub:  "forhire",
			post: oldreddit.Post{Fullname: "t3_1", Title: "[Hiring] Go engineer", Author: "alice"},
			want: true,
		},
		{
			name: "forhire drops for hire tag",
			sub:  "forhire",
			post: oldreddit.Post{Fullname: "t3_1", Title: "[For Hire] Go engineer", Author: "alice"},
			want: false,
		},
		{
			name: "cscareerquestions keeps hiring post",
			sub:  "cscareerquestions",
			post: oldreddit.Post{Fullname: "t3_1", Title: "We're hiring new grads", Author: "alice"},
			want: true,
		},
		{
			name: "cscareerquestions drops discussion",
			sub:  "cscareerquestions",
			post: oldreddit.Post{Fullname: "t3_1", Title: "How do I negotiate salary?", Author: "alice"},
			want: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := keepPost(tt.sub, tt.post); got != tt.want {
				t.Fatalf("keepPost = %t, want %t", got, tt.want)
			}
		})
	}
}

func TestHTMLTextAndLinks(t *testing.T) {
	body := `<p>First&nbsp;line</p><p>Second <strong>bold</strong> line</p><a href="https://example.com/apply">apply</a>`
	got := htmlText(body)
	if !strings.Contains(got, "First line") || !strings.Contains(got, "Second bold line") {
		t.Fatalf("htmlText = %q", got)
	}
	if strings.Contains(got, "<") {
		t.Fatalf("htmlText kept markup: %q", got)
	}
}

func TestLeadFor(t *testing.T) {
	post := oldreddit.Post{
		Fullname:    "t3_aaa111",
		Title:       "[Hiring] Senior Go Engineer",
		Permalink:   "https://www.reddit.com/r/RemoteJobs/comments/aaa111/senior_go_engineer/",
		Destination: "https://example.com/jobs/go",
		Author:      "alice",
		PublishedAt: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC),
		BodyHTML:    `<p>We are hiring.</p><p><a href="https://example.com/apply">Apply</a></p>`,
	}
	lead := leadFor(post)
	if lead.ExternalID != "t3_aaa111" {
		t.Fatalf("external id = %q", lead.ExternalID)
	}
	if !strings.Contains(lead.Body, "We are hiring.") {
		t.Fatalf("body = %q", lead.Body)
	}
	if !contains(lead.Links, "https://example.com/apply") {
		t.Fatalf("links = %v", lead.Links)
	}
	if !contains(lead.Links, "https://example.com/jobs/go") {
		t.Fatalf("links = %v", lead.Links)
	}
}

func TestSubredditOf(t *testing.T) {
	tests := map[string]string{
		"https://old.reddit.com/r/RemoteJobs/new/": "RemoteJobs",
		"https://www.reddit.com/r/forhire/":        "forhire",
	}
	for raw, want := range tests {
		got, ok := subredditOf(raw)
		if !ok || got != want {
			t.Fatalf("subredditOf(%q) = %q, %t", raw, got, ok)
		}
	}
	if _, ok := subredditOf("https://example.com/r/RemoteJobs/new/"); ok {
		t.Fatal("expected a non-reddit URL to be rejected")
	}
}

func TestFetchReadsListingThroughHost(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "reddit-session")
	if err := os.WriteFile(path, []byte("session-value\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldPath := sessionPath
	sessionPath = path
	defer func() { sessionPath = oldPath }()

	host := &fakeHost{body: []byte(listingFixture), status: 200}
	got, err := (Reddit{}).Fetch(context.Background(), pluginapi.FetchRequest{
		SourceURL: "https://old.reddit.com/r/RemoteJobs/new/",
	}, host)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Leads) != 2 {
		t.Fatalf("leads = %d: %+v", len(got.Leads), got.Leads)
	}
	if got.SourceTitle != "r/RemoteJobs" {
		t.Fatalf("source title = %q", got.SourceTitle)
	}
	if host.last.UserAgent != oldreddit.DefaultUserAgent {
		t.Fatalf("user agent = %q", host.last.UserAgent)
	}
	if host.last.Headers["Cookie"] != "reddit_session=session-value" {
		t.Fatalf("cookie = %q", host.last.Headers["Cookie"])
	}
}

func TestFetchUsesConfiguredSession(t *testing.T) {
	oldPath := sessionPath
	sessionPath = filepath.Join(t.TempDir(), "missing")
	defer func() { sessionPath = oldPath }()

	host := &fakeHost{body: []byte(listingFixture), status: 200, setting: "from-settings"}
	if _, err := (Reddit{}).Fetch(context.Background(), pluginapi.FetchRequest{
		SourceURL: "https://old.reddit.com/r/RemoteJobs/new/",
	}, host); err != nil {
		t.Fatal(err)
	}
	if host.last.Headers["Cookie"] != "reddit_session=from-settings" {
		t.Fatalf("cookie = %q", host.last.Headers["Cookie"])
	}
}

func TestFetchSecondPageDoesNotAskForAnother(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "reddit-session")
	if err := os.WriteFile(path, []byte("session-value"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldPath := sessionPath
	sessionPath = path
	defer func() { sessionPath = oldPath }()

	host := &fakeHost{body: []byte(listingFixture), status: 200}
	got, err := (Reddit{}).Fetch(context.Background(), pluginapi.FetchRequest{
		SourceURL: "https://old.reddit.com/r/RemoteJobs/new/",
		PageURL:   "https://old.reddit.com/r/RemoteJobs/new/?count=25&after=t3_ccc333",
	}, host)
	if err != nil {
		t.Fatal(err)
	}
	if got.NextPageURL != "" {
		t.Fatalf("next page = %q", got.NextPageURL)
	}
}

func TestFetchMissingSession(t *testing.T) {
	oldPath := sessionPath
	sessionPath = filepath.Join(t.TempDir(), "missing")
	defer func() { sessionPath = oldPath }()

	_, err := (Reddit{}).Fetch(context.Background(), pluginapi.FetchRequest{
		SourceURL: "https://old.reddit.com/r/RemoteJobs/new/",
	}, &fakeHost{})
	if err == nil || !strings.Contains(err.Error(), "session is not set") {
		t.Fatalf("error = %v", err)
	}
}

func TestMapRedditError(t *testing.T) {
	var rl *pluginapi.RateLimit
	err := mapRedditError(&oldreddit.HTTPError{
		StatusCode: 429,
		RetryAfter: time.Minute,
	})
	if !errors.As(err, &rl) || rl.RetryAfter != time.Minute {
		t.Fatalf("error = %#v", err)
	}

	err = mapRedditError(oldreddit.ErrLoginRequired)
	if err == nil || !strings.Contains(err.Error(), "login required") {
		t.Fatalf("error = %v", err)
	}

	err = mapRedditError(&oldreddit.HTTPError{StatusCode: 403})
	if err == nil || !strings.Contains(err.Error(), "reddit rejected") {
		t.Fatalf("error = %v", err)
	}
}

type fakeHost struct {
	body       []byte
	status     int
	headers    map[string]string
	rateLimit  bool
	retryAfter time.Duration
	setting    string
	settingErr error
	last       pluginapi.HTTPRequest
}

func (f *fakeHost) Do(_ context.Context, req pluginapi.HTTPRequest) (pluginapi.HTTPResponse, error) {
	f.last = req
	status := f.status
	if status == 0 {
		status = 200
	}
	return pluginapi.HTTPResponse{
		Status:      status,
		Headers:     f.headers,
		Body:        f.body,
		RateLimited: f.rateLimit,
		RetryAfter:  f.retryAfter,
	}, nil
}

func (f *fakeHost) Setting(context.Context, string) (string, error) {
	return f.setting, f.settingErr
}

func (f *fakeHost) Logf(string, ...any) {}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
