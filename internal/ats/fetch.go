package ats

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/metruzanca/get-hired/internal/httpx"
	"golang.org/x/net/html"
)

const (
	maxResponseBytes = 8 << 20
	userAgent        = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	minHostInterval  = time.Second
)

// RateLimitError is returned when an upstream asks us to slow down. The worker
// treats it as an error and retries after the normal backoff.
type RateLimitError struct {
	URL        string
	Status     int
	RetryAfter time.Duration
}

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("rate limited by %s (status %d), retry after %s", e.URL, e.Status, e.RetryAfter.Round(time.Second))
}

// Fetcher is a small polite HTTP client for public ATS endpoints.
type Fetcher struct {
	client *http.Client
	cool   *httpx.Cooldown

	mu   sync.Mutex
	last map[string]time.Time
}

func NewFetcher(client *http.Client) *Fetcher {
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	return &Fetcher{
		client: client,
		cool:   httpx.NewCooldown(),
		last:   map[string]time.Time{},
	}
}

// Get returns the response body and status. A 404 is returned normally so the
// caller can treat it as a closed posting.
func (f *Fetcher) Get(ctx context.Context, rawURL string) ([]byte, int, error) {
	if cooling, remaining := f.cool.Cooling(rawURL); cooling {
		return nil, http.StatusTooManyRequests, &RateLimitError{URL: rawURL, Status: http.StatusTooManyRequests, RetryAfter: remaining}
	}
	if err := f.wait(ctx, rawURL); err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json, text/html;q=0.9, */*;q=0.8")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if int64(len(body)) > maxResponseBytes {
		return nil, resp.StatusCode, fmt.Errorf("response from %s is larger than %d bytes", rawURL, maxResponseBytes)
	}
	if httpx.IsRateLimited(resp) {
		backoff := httpx.RateLimitBackoff(resp)
		f.cool.Cool(rawURL, time.Now().Add(backoff))
		return body, resp.StatusCode, &RateLimitError{URL: rawURL, Status: resp.StatusCode, RetryAfter: backoff}
	}
	if resp.StatusCode >= 500 {
		return body, resp.StatusCode, fmt.Errorf("%s returned status %d", rawURL, resp.StatusCode)
	}
	return body, resp.StatusCode, nil
}

func (f *Fetcher) wait(ctx context.Context, rawURL string) error {
	host := hostOf(rawURL)
	if host == "" {
		return nil
	}
	f.mu.Lock()
	last := f.last[host]
	now := time.Now()
	if last.IsZero() || now.Sub(last) >= minHostInterval {
		f.last[host] = now
		f.mu.Unlock()
		return nil
	}
	wait := minHostInterval - now.Sub(last)
	f.last[host] = now.Add(wait)
	f.mu.Unlock()

	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func hostOf(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

func htmlToText(fragment string) string {
	fragment = strings.TrimSpace(fragment)
	if fragment == "" {
		return ""
	}
	doc, err := html.Parse(strings.NewReader(fragment))
	if err != nil {
		return normalizeText(fragment)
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
			case "script", "style", "noscript", "svg":
				return
			case "br":
				b.WriteString("\n")
			case "p", "div", "li", "tr", "blockquote", "h1", "h2", "h3", "h4", "h5", "h6":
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
	return normalizeText(html.UnescapeString(b.String()))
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
