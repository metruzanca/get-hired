package main

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/metruzanca/get-hired/pluginapi"
)

// HackerNews reads Hacker News "Who is hiring?" threads. A source can be the
// whoishiring submissions page (the plugin follows the newest hiring thread)
// or any HN item URL (the plugin reads that thread directly).
type HackerNews struct{}

func (HackerNews) Meta() pluginapi.Meta {
	return pluginapi.Meta{
		Name:       "hn-whoishiring",
		APIVersion: pluginapi.APIVersion,
		Title:      "Hacker News",
		Summary: "Hacker News \"Ask HN: Who is hiring?\". First business day of " +
			"every month, around 11am Eastern. The whoishiring bot posts the " +
			"thread and 600+ companies drop remote engineering, product, ops, " +
			"and marketing roles directly in the comments. Founders respond to " +
			"your DMs themselves. Most of these never get syndicated to LinkedIn.",
		Sources: []pluginapi.Source{
			{
				Title: "Hacker News: Who is hiring?",
				URL:   "https://news.ycombinator.com/submitted?id=whoishiring",
			},
		},
	}
}

func (h HackerNews) Fetch(ctx context.Context, req pluginapi.FetchRequest, host pluginapi.Host) (pluginapi.FetchResult, error) {
	u, err := url.Parse(strings.TrimSpace(req.SourceURL))
	if err != nil {
		return pluginapi.FetchResult{}, fmt.Errorf("invalid source URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return pluginapi.FetchResult{}, fmt.Errorf("source URL must start with http:// or https://")
	}
	if hostOf(u) != "news.ycombinator.com" {
		return pluginapi.FetchResult{}, fmt.Errorf("this plugin only reads news.ycombinator.com URLs")
	}

	threadID := ""
	sourceTitle := ""
	switch u.Path {
	case "/submitted":
		page, err := fetch(ctx, host, u.String())
		if err != nil {
			return pluginapi.FetchResult{}, err
		}
		threadID, sourceTitle, err = findLatestHiringThread(page)
		if err != nil {
			return pluginapi.FetchResult{}, err
		}
	case "/item":
		threadID = u.Query().Get("id")
		if threadID == "" {
			return pluginapi.FetchResult{}, fmt.Errorf("HN item URL is missing the id parameter")
		}
	case "/user":
		profile := "https://news.ycombinator.com/submitted?id=" + url.QueryEscape(u.Query().Get("id"))
		page, err := fetch(ctx, host, profile)
		if err != nil {
			return pluginapi.FetchResult{}, err
		}
		threadID, sourceTitle, err = findLatestHiringThread(page)
		if err != nil {
			return pluginapi.FetchResult{}, err
		}
	default:
		return pluginapi.FetchResult{}, fmt.Errorf("unsupported HN URL %q: use a /submitted?id= profile or an /item?id= thread", u.Path)
	}

	threadURL := "https://news.ycombinator.com/item?id=" + url.QueryEscape(threadID)
	page, err := fetch(ctx, host, threadURL)
	if err != nil {
		return pluginapi.FetchResult{}, err
	}
	threadTitle, leads, err := parseThread(page)
	if err != nil {
		return pluginapi.FetchResult{}, err
	}
	if threadTitle != "" {
		sourceTitle = threadTitle
	}
	if sourceTitle == "" {
		sourceTitle = "Hacker News thread " + threadID
	}
	host.Logf("read %s: %d top-level posts", sourceTitle, len(leads))
	return pluginapi.FetchResult{
		Leads:       leads,
		SourceTitle: sourceTitle,
	}, nil
}

func hostOf(u *url.URL) string {
	host := strings.ToLower(u.Hostname())
	return strings.TrimPrefix(host, "www.")
}

func fetch(ctx context.Context, host pluginapi.Host, rawURL string) ([]byte, error) {
	resp, err := host.Do(ctx, pluginapi.HTTPRequest{
		Method: "GET",
		URL:    rawURL,
		Headers: map[string]string{
			"Accept": "text/html,application/xhtml+xml",
		},
	})
	if err != nil {
		return nil, err
	}
	if resp.RateLimited {
		return nil, &pluginapi.RateLimit{Status: resp.Status, RetryAfter: resp.RetryAfter}
	}
	if resp.Status < 200 || resp.Status >= 300 {
		return nil, &pluginapi.StatusError{Code: resp.Status}
	}
	return resp.Body, nil
}

var hiringTitle = regexp.MustCompile(`(?i)^ask hn:\s*who is hiring\?`)

// findLatestHiringThread returns the first (newest) matching submission on a
// whoishiring submissions page.
func findLatestHiringThread(page []byte) (string, string, error) {
	doc, err := html.Parse(strings.NewReader(string(page)))
	if err != nil {
		return "", "", fmt.Errorf("parse HN submissions page: %w", err)
	}
	var foundID, foundTitle string
	walk(doc, func(n *html.Node) bool {
		if foundID != "" {
			return false
		}
		if n.Type != html.ElementNode || n.Data != "a" {
			return true
		}
		href := attr(n, "href")
		if !strings.HasPrefix(href, "item?id=") {
			return true
		}
		title := strings.TrimSpace(nodeText(n))
		if !hiringTitle.MatchString(title) {
			return true
		}
		id := strings.TrimPrefix(href, "item?id=")
		if i := strings.IndexAny(id, "&#"); i >= 0 {
			id = id[:i]
		}
		foundID = id
		foundTitle = title
		return false
	})
	if foundID == "" {
		return "", "", fmt.Errorf("no 'Ask HN: Who is hiring?' submission found on the profile page")
	}
	return foundID, foundTitle, nil
}

// parseThread reads the top-level comments from an HN item page. Replies are
// ignored because they are not job posts.
func parseThread(page []byte) (string, []pluginapi.Lead, error) {
	doc, err := html.Parse(strings.NewReader(string(page)))
	if err != nil {
		return "", nil, fmt.Errorf("parse HN thread page: %w", err)
	}
	title := pageTitle(doc)
	var leads []pluginapi.Lead
	seen := map[string]bool{}

	walk(doc, func(n *html.Node) bool {
		if n.Type != html.ElementNode || n.Data != "tr" {
			return true
		}
		if !hasClass(n, "athing") || !hasClass(n, "comtr") {
			return true
		}
		id := attr(n, "id")
		if id == "" || seen[id] {
			return true
		}
		ind := findFirst(n, func(c *html.Node) bool {
			return c.Type == html.ElementNode && c.Data == "td" && hasClass(c, "ind")
		})
		if ind == nil || attr(ind, "indent") != "0" {
			return true
		}
		text := findFirst(n, func(c *html.Node) bool {
			return c.Type == html.ElementNode && c.Data == "div" && hasClass(c, "commtext")
		})
		if text == nil {
			return true
		}
		body := htmlText(text)
		if body == "" || body == "[deleted]" || body == "[flagged]" {
			return true
		}
		seen[id] = true
		leads = append(leads, pluginapi.Lead{
			ExternalID: id,
			URL:        "https://news.ycombinator.com/item?id=" + id,
			Title:      firstLine(body),
			Body:       body,
			Author:     commentAuthor(n),
			PostedAt:   commentTime(n),
			Links:      collectLinks(text),
		})
		return true
	})
	if len(leads) == 0 {
		return title, nil, fmt.Errorf("no top-level comments found in the HN thread")
	}
	return title, leads, nil
}

func pageTitle(doc *html.Node) string {
	var title string
	walk(doc, func(n *html.Node) bool {
		if n.Type == html.ElementNode && n.Data == "title" {
			title = strings.TrimSpace(nodeText(n))
			return false
		}
		return true
	})
	return strings.TrimSuffix(title, " | Hacker News")
}

func commentAuthor(n *html.Node) string {
	head := findFirst(n, func(c *html.Node) bool {
		return c.Type == html.ElementNode && c.Data == "span" && hasClass(c, "comhead")
	})
	if head == nil {
		return ""
	}
	link := findFirst(head, func(c *html.Node) bool {
		return c.Type == html.ElementNode && c.Data == "a" && strings.HasPrefix(attr(c, "href"), "user?id=")
	})
	if link == nil {
		return ""
	}
	return strings.TrimSpace(nodeText(link))
}

func commentTime(n *html.Node) time.Time {
	age := findFirst(n, func(c *html.Node) bool {
		return c.Type == html.ElementNode && c.Data == "span" && hasClass(c, "age")
	})
	if age == nil {
		return time.Time{}
	}
	raw := attr(age, "title")
	if raw == "" {
		return time.Time{}
	}
	t, err := time.ParseInLocation("2006-01-02T15:04:05", raw, time.UTC)
	if err != nil {
		return time.Time{}
	}
	return t
}

// htmlText renders a comment's HTML as readable plain text. Paragraphs become
// blank lines and line breaks become newlines; links stay in the post's text
// and are also collected separately.
func htmlText(root *html.Node) string {
	var b strings.Builder
	var walkNode func(*html.Node)
	walkNode = func(n *html.Node) {
		switch n.Type {
		case html.TextNode:
			b.WriteString(n.Data)
			return
		case html.ElementNode:
			switch n.Data {
			case "p":
				b.WriteString("\n\n")
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walkNode(c)
				}
				b.WriteString("\n\n")
				return
			case "br":
				b.WriteString("\n")
				return
			case "div", "li", "tr", "blockquote", "pre", "h1", "h2", "h3":
				b.WriteString("\n")
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walkNode(c)
				}
				b.WriteString("\n")
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walkNode(c)
		}
	}
	walkNode(root)
	return normalizeText(b.String())
}

// normalizeText trims lines, collapses runs of spaces, and keeps at most one
// blank line between paragraphs.
func normalizeText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.ReplaceAll(s, "\u00a0", " ")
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
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func firstLine(body string) string {
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if len(line) > 160 {
			line = line[:160]
			if i := strings.LastIndex(line, " "); i > 80 {
				line = line[:i]
			}
			line += "..."
		}
		return line
	}
	return "Hacker News post"
}

func collectLinks(root *html.Node) []string {
	var out []string
	seen := map[string]bool{}
	walk(root, func(n *html.Node) bool {
		if n.Type != html.ElementNode || n.Data != "a" {
			return true
		}
		href := strings.TrimSpace(attr(n, "href"))
		if !externalLink(href) || seen[href] {
			return true
		}
		seen[href] = true
		out = append(out, href)
		return true
	})
	return out
}

func externalLink(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	host := hostOf(u)
	if host == "news.ycombinator.com" || host == "hn.algolia.com" {
		return false
	}
	return u.Hostname() != ""
}

func walk(n *html.Node, fn func(*html.Node) bool) {
	if !fn(n) {
		return
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walk(c, fn)
	}
}

func findFirst(n *html.Node, pred func(*html.Node) bool) *html.Node {
	if pred(n) {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := findFirst(c, pred); found != nil {
			return found
		}
	}
	return nil
}

func nodeText(n *html.Node) string {
	var b strings.Builder
	var walkNode func(*html.Node)
	walkNode = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walkNode(c)
		}
	}
	walkNode(n)
	return b.String()
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func hasClass(n *html.Node, class string) bool {
	for _, c := range strings.Fields(attr(n, "class")) {
		if c == class {
			return true
		}
	}
	return false
}
