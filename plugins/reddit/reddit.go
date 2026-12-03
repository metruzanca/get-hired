package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"

	"github.com/metruzanca/get-hired/pluginapi"
	oldreddit "github.com/metruzanca/old-reddit-client"
)

// minRequestInterval keeps automated reads gentle. Reddit's HTML pages do not
// publish a quota, and the host already cools a host after a 429.
const minRequestInterval = time.Second

// sessionPath is the file the plugin reads the reddit_session cookie from. It
// is a variable so tests can point at a temporary file.
var sessionPath = defaultSessionPath()

// Reddit reads job leads from subreddit listing pages. Reddit serves those
// pages only to a signed-in browser, so the plugin needs a reddit_session
// cookie copied from a logged-in session.
type Reddit struct{}

func (Reddit) Meta() pluginapi.Meta {
	return pluginapi.Meta{
		Name:       "reddit",
		APIVersion: pluginapi.APIVersion,
		Title:      "Reddit",
		Summary: "Remote and hiring subreddits. Reddit requires a signed-in " +
			"session, so copy a reddit_session cookie from a logged-in browser " +
			"to the session file. Listings are login-gated and the plugin reads " +
			"them through old-reddit-client.",
		Sources: []pluginapi.Source{
			{Title: "r/RemoteJobs", URL: "https://old.reddit.com/r/RemoteJobs/new/"},
			{Title: "r/forhire", URL: "https://old.reddit.com/r/forhire/new/"},
			{Title: "r/remotework", URL: "https://old.reddit.com/r/remotework/new/"},
			{Title: "r/cscareerquestions", URL: "https://old.reddit.com/r/cscareerquestions/new/"},
			{Title: "r/digitalnomad", URL: "https://old.reddit.com/r/digitalnomad/new/"},
		},
	}
}

func (r Reddit) Fetch(ctx context.Context, req pluginapi.FetchRequest, host pluginapi.Host) (pluginapi.FetchResult, error) {
	sub, ok := subredditOf(req.SourceURL)
	if !ok {
		return pluginapi.FetchResult{}, fmt.Errorf("this plugin only reads reddit subreddit listings")
	}

	target := strings.TrimSpace(req.SourceURL)
	if req.PageURL != "" {
		target = req.PageURL
	}

	client, err := newClient(ctx, host)
	if err != nil {
		return pluginapi.FetchResult{}, err
	}
	page, err := client.Listing(ctx, target)
	if err != nil {
		return pluginapi.FetchResult{}, mapRedditError(err)
	}

	leads := make([]pluginapi.Lead, 0, len(page.Posts))
	for _, post := range page.Posts {
		if !keepPost(sub, post) {
			continue
		}
		leads = append(leads, leadFor(post))
	}

	// Two pages per sync catches bursts without reading the whole subreddit.
	next := ""
	if req.PageURL == "" {
		next = page.NextPageURL
	}

	label := "r/" + sub
	host.Logf("%s: read %d posts, kept %d leads", label, len(page.Posts), len(leads))
	return pluginapi.FetchResult{
		Leads:       leads,
		SourceTitle: label,
		NextPageURL: next,
	}, nil
}

func newClient(ctx context.Context, host pluginapi.Host) (*oldreddit.Client, error) {
	session, err := configuredSession(ctx, host)
	if err != nil {
		return nil, err
	}
	client := oldreddit.New(oldreddit.Config{
		Transport: &hostTransport{host: host},
		UserAgent: oldreddit.DefaultUserAgent,
		Logger:    host.Logf,
	})
	client.SetAuth(oldreddit.Auth{Session: session})
	return client, nil
}

// configuredSession prefers the value stored in the app settings and falls
// back to the session file for a manually configured install.
func configuredSession(ctx context.Context, host pluginapi.Host) (string, error) {
	if session, err := host.Setting(ctx, "session"); err != nil {
		return "", fmt.Errorf("read reddit session setting: %w", err)
	} else if strings.TrimSpace(session) != "" {
		return strings.TrimSpace(session), nil
	}
	return readSession(host)
}

func readSession(host pluginapi.Host) (string, error) {
	path := sessionPath
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("reddit session is not set: add the reddit_session cookie in Settings, or write it to %s and run chmod 600 on it", path)
		}
		return "", fmt.Errorf("read reddit session file %s: %w", path, err)
	}
	session := strings.TrimSpace(string(data))
	if session == "" {
		return "", fmt.Errorf("reddit session is not set: add the reddit_session cookie in Settings, or write it to %s", path)
	}
	if info, statErr := os.Stat(path); statErr == nil {
		if mode := info.Mode().Perm(); mode&0o077 != 0 {
			host.Logf("warning: %s is readable by other users; run chmod 600 %s", path, path)
		}
	}
	return session, nil
}

func defaultSessionPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = filepath.Join(os.Getenv("HOME"), ".config")
	}
	return filepath.Join(dir, "get-hired", "reddit-session")
}

func subredditOf(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || !oldreddit.IsRedditHost(u.Hostname()) {
		return "", false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 || !strings.EqualFold(parts[0], "r") || strings.TrimSpace(parts[1]) == "" {
		return "", false
	}
	return parts[1], true
}

func keepPost(sub string, post oldreddit.Post) bool {
	if strings.TrimSpace(post.Fullname) == "" || strings.TrimSpace(post.Title) == "" {
		return false
	}
	author := strings.ToLower(strings.TrimSpace(post.Author))
	if author == "" || author == "[deleted]" {
		return false
	}
	title := strings.ToLower(post.Title)
	switch strings.ToLower(sub) {
	case "forhire":
		return strings.Contains(title, "[hiring]") && !strings.Contains(title, "[for hire]")
	case "cscareerquestions", "digitalnomad":
		return looksLikeHiring(title)
	default:
		return true
	}
}

func looksLikeHiring(title string) bool {
	for _, phrase := range []string{
		"[hiring]", "now hiring", "we're hiring", "we are hiring", "is hiring",
		"looking to hire", "looking for a", "open role", "open position",
		"job opening", "job opportunity", "hiring a", "hiring an",
	} {
		if strings.Contains(title, phrase) {
			return true
		}
	}
	return false
}

func leadFor(post oldreddit.Post) pluginapi.Lead {
	body := htmlText(post.BodyHTML)
	if body == "" {
		body = strings.TrimSpace(post.Destination)
	}
	return pluginapi.Lead{
		ExternalID: post.Fullname,
		URL:        post.Permalink,
		Title:      strings.TrimSpace(post.Title),
		Body:       body,
		Author:     post.Author,
		PostedAt:   post.PublishedAt,
		Links:      postLinks(post),
	}
}

func postLinks(post oldreddit.Post) []string {
	out := make([]string, 0, 4)
	seen := map[string]bool{}
	add := func(raw string) {
		raw = strings.TrimSpace(raw)
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return
		}
		if oldreddit.IsRedditHost(u.Hostname()) || oldreddit.IsRedditMediaHost(u.Hostname()) {
			return
		}
		key := u.String()
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, key)
	}
	for _, link := range anchors(post.BodyHTML) {
		add(link)
	}
	add(post.Destination)
	if len(out) > 20 {
		out = out[:20]
	}
	return out
}

func anchors(fragment string) []string {
	if strings.TrimSpace(fragment) == "" {
		return nil
	}
	doc, err := html.Parse(strings.NewReader(fragment))
	if err != nil {
		return nil
	}
	var out []string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "a" {
			for _, attr := range n.Attr {
				if strings.EqualFold(attr.Key, "href") {
					out = append(out, attr.Val)
					break
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return out
}

func htmlText(fragment string) string {
	if strings.TrimSpace(fragment) == "" {
		return ""
	}
	doc, err := html.Parse(strings.NewReader(fragment))
	if err != nil {
		return ""
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		switch n.Type {
		case html.TextNode:
			b.WriteString(n.Data)
			return
		case html.ElementNode:
			switch n.Data {
			case "script", "style", "noscript":
				return
			case "br", "p", "div", "li", "tr", "blockquote", "h1", "h2", "h3", "h4", "h5", "h6":
				b.WriteString("\n")
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if n.Type == html.ElementNode {
			switch n.Data {
			case "p", "div", "li", "tr", "blockquote", "h1", "h2", "h3", "h4", "h5", "h6":
				b.WriteString("\n")
			}
		}
	}
	walk(doc)
	return normalizeText(b.String())
}

func normalizeText(s string) string {
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	blank := false
	for _, line := range lines {
		line = strings.Join(strings.Fields(line), " ")
		if line == "" {
			if len(out) > 0 && !blank {
				out = append(out, "")
				blank = true
			}
			continue
		}
		out = append(out, line)
		blank = false
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return strings.Join(out, "\n")
}

func mapRedditError(err error) error {
	if errors.Is(err, oldreddit.ErrLoginRequired) || errors.Is(err, oldreddit.ErrNotConfigured) {
		return fmt.Errorf("reddit login required: add a fresh reddit_session cookie in Settings, or write it to %s and run chmod 600 on it", sessionPath)
	}
	var gone *oldreddit.GoneError
	if errors.As(err, &gone) {
		return &pluginapi.StatusError{Code: http.StatusNotFound}
	}
	var httpErr *oldreddit.HTTPError
	if errors.As(err, &httpErr) {
		switch httpErr.StatusCode {
		case http.StatusTooManyRequests:
			return &pluginapi.RateLimit{Status: http.StatusTooManyRequests, RetryAfter: httpErr.RetryAfter}
		case http.StatusUnauthorized, http.StatusForbidden:
			return fmt.Errorf("reddit rejected the request with status %d: add a fresh reddit_session cookie in Settings, or check the session file", httpErr.StatusCode)
		}
		return &pluginapi.StatusError{Code: httpErr.StatusCode}
	}
	return err
}

// hostTransport routes old-reddit-client requests through the host, which owns
// timeout, redirects, the response cap, and rate limiting.
type hostTransport struct {
	host pluginapi.Host

	mu   sync.Mutex
	last time.Time
}

func (t *hostTransport) Do(ctx context.Context, req oldreddit.Request) (oldreddit.Response, error) {
	if err := t.wait(ctx); err != nil {
		return oldreddit.Response{}, err
	}
	headers := make(map[string]string, len(req.Header))
	for key, values := range req.Header {
		if len(values) == 0 {
			continue
		}
		if strings.EqualFold(key, "Cookie") {
			headers[key] = strings.Join(values, "; ")
			continue
		}
		headers[key] = values[0]
	}
	resp, err := t.host.Do(ctx, pluginapi.HTTPRequest{
		Method:    req.Method,
		URL:       req.URL,
		Headers:   headers,
		Body:      req.Body,
		UserAgent: req.Header.Get("User-Agent"),
	})
	if err != nil {
		return oldreddit.Response{}, err
	}
	header := http.Header{}
	for key, value := range resp.Headers {
		header.Set(key, value)
	}
	if resp.RateLimited && resp.RetryAfter > 0 && header.Get("Retry-After") == "" {
		seconds := int(resp.RetryAfter.Round(time.Second) / time.Second)
		header.Set("Retry-After", strconv.Itoa(seconds))
	}
	return oldreddit.Response{
		Status: resp.Status,
		Header: header,
		Body:   resp.Body,
	}, nil
}

func (t *hostTransport) wait(ctx context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.last.IsZero() {
		if wait := minRequestInterval - time.Since(t.last); wait > 0 {
			timer := time.NewTimer(wait)
			defer timer.Stop()
			select {
			case <-timer.C:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	t.last = time.Now()
	return nil
}
