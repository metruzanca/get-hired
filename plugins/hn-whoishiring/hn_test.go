package main

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/metruzanca/get-hired/pluginapi"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestFindLatestHiringThread(t *testing.T) {
	id, title, err := findLatestHiringThread(readFixture(t, "submitted.html"))
	if err != nil {
		t.Fatal(err)
	}
	if id != "1" {
		t.Fatalf("id = %q, want 1", id)
	}
	if !strings.Contains(title, "Who is hiring?") {
		t.Fatalf("title = %q", title)
	}
}

func TestFindLatestHiringThreadMissing(t *testing.T) {
	_, _, err := findLatestHiringThread([]byte(`<html><body><a href="item?id=9">Ask HN: Who wants to be hired?</a></body></html>`))
	if err == nil {
		t.Fatal("expected an error")
	}
}

func TestParseThread(t *testing.T) {
	title, leads, err := parseThread(readFixture(t, "thread.html"))
	if err != nil {
		t.Fatal(err)
	}
	if title != "Ask HN: Who is hiring? (December 2026)" {
		t.Fatalf("title = %q", title)
	}
	if len(leads) != 2 {
		t.Fatalf("len(leads) = %d, want 2", len(leads))
	}

	first := leads[0]
	if first.ExternalID != "100" {
		t.Errorf("external id = %q", first.ExternalID)
	}
	if first.URL != "https://news.ycombinator.com/item?id=100" {
		t.Errorf("url = %q", first.URL)
	}
	if first.Author != "alice" {
		t.Errorf("author = %q", first.Author)
	}
	if first.Title != "Acme | Backend Engineer | Remote (US) | $150k-$180k" {
		t.Errorf("title = %q", first.Title)
	}
	if !strings.Contains(first.Body, "We build things with Go and Postgres.\n\nApply:") {
		t.Errorf("body did not keep paragraph breaks:\n%s", first.Body)
	}
	if len(first.Links) != 1 || first.Links[0] != "https://acme.example/jobs" {
		t.Errorf("links = %#v", first.Links)
	}
	wantTime := time.Date(2026, 12, 1, 16, 25, 7, 0, time.UTC)
	if !first.PostedAt.Equal(wantTime) {
		t.Errorf("posted = %s, want %s", first.PostedAt, wantTime)
	}

	second := leads[1]
	if second.ExternalID != "102" {
		t.Errorf("second external id = %q", second.ExternalID)
	}
	if !strings.Contains(second.Body, "Globex & Co") {
		t.Errorf("html entities not decoded: %q", second.Body)
	}
	if len(second.Links) != 1 {
		t.Errorf("links should be deduplicated: %#v", second.Links)
	}
}

type fakeHost struct {
	pages map[string][]byte
	reqs  []string
}

func (f *fakeHost) Do(_ context.Context, req pluginapi.HTTPRequest) (pluginapi.HTTPResponse, error) {
	f.reqs = append(f.reqs, req.URL)
	page, ok := f.pages[req.URL]
	if !ok {
		return pluginapi.HTTPResponse{Status: 404}, nil
	}
	return pluginapi.HTTPResponse{Status: 200, Body: page}, nil
}

func (f *fakeHost) Logf(string, ...any) {}

func (f *fakeHost) Setting(context.Context, string) (string, error) { return "", nil }

func TestFetchFromProfile(t *testing.T) {
	host := &fakeHost{pages: map[string][]byte{
		"https://news.ycombinator.com/submitted?id=whoishiring": readFixture(t, "submitted.html"),
		"https://news.ycombinator.com/item?id=1":                readFixture(t, "thread.html"),
	}}
	res, err := (HackerNews{}).Fetch(context.Background(), pluginapi.FetchRequest{
		SourceURL: "https://news.ycombinator.com/submitted?id=whoishiring",
	}, host)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Leads) != 2 {
		t.Fatalf("len(leads) = %d", len(res.Leads))
	}
	if res.SourceTitle != "Ask HN: Who is hiring? (December 2026)" {
		t.Fatalf("source title = %q", res.SourceTitle)
	}
	if len(host.reqs) != 2 {
		t.Fatalf("requests = %#v", host.reqs)
	}
}

func TestFetchFromThread(t *testing.T) {
	host := &fakeHost{pages: map[string][]byte{
		"https://news.ycombinator.com/item?id=100": readFixture(t, "thread.html"),
	}}
	res, err := (HackerNews{}).Fetch(context.Background(), pluginapi.FetchRequest{
		SourceURL: "https://news.ycombinator.com/item?id=100",
	}, host)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Leads) != 2 {
		t.Fatalf("len(leads) = %d", len(res.Leads))
	}
}

func TestFetchRejectsOtherSites(t *testing.T) {
	_, err := (HackerNews{}).Fetch(context.Background(), pluginapi.FetchRequest{
		SourceURL: "https://example.com/jobs",
	}, &fakeHost{})
	if err == nil {
		t.Fatal("expected an error")
	}
}

func TestFetchRateLimit(t *testing.T) {
	_, err := (HackerNews{}).Fetch(context.Background(), pluginapi.FetchRequest{
		SourceURL: "https://news.ycombinator.com/submitted?id=whoishiring",
	}, &rateLimitHost{})
	if err == nil {
		t.Fatal("expected an error")
	}
	var rl *pluginapi.RateLimit
	if !errors.As(err, &rl) {
		t.Fatalf("error = %v, want RateLimit", err)
	}
}

type rateLimitHost struct{ fakeHost }

func (r *rateLimitHost) Do(context.Context, pluginapi.HTTPRequest) (pluginapi.HTTPResponse, error) {
	return pluginapi.HTTPResponse{Status: 429, RateLimited: true, RetryAfter: time.Minute}, nil
}
