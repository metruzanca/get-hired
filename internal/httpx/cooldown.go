// Package httpx holds HTTP helpers shared by the plugin host and the core
// app. It owns upstream rate-limit detection and per-host cooldowns.
package httpx

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Cooldown records per-host retry windows learned from upstream rate limits.
// Callers check it before every outbound request, so a cooled host is not hit
// again until its window passes.
type Cooldown struct {
	mu    sync.Mutex
	until map[string]time.Time
}

func NewCooldown() *Cooldown {
	return &Cooldown{until: map[string]time.Time{}}
}

// Cooling reports whether rawURL's host is cooling and for how much longer.
func (c *Cooldown) Cooling(rawURL string) (bool, time.Duration) {
	host := cooldownKey(rawURL)
	if host == "" {
		return false, 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	until, ok := c.until[host]
	if !ok {
		return false, 0
	}
	remaining := time.Until(until)
	if remaining <= 0 {
		delete(c.until, host)
		return false, 0
	}
	return true, remaining
}

// Cool records a retry window for rawURL's host.
func (c *Cooldown) Cool(rawURL string, until time.Time) {
	host := cooldownKey(rawURL)
	if host == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if existing, ok := c.until[host]; !ok || until.After(existing) {
		c.until[host] = until
	}
}

func cooldownKey(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// RateLimitBackoff returns how long to cool a host after a rate-limited
// response. It understands Retry-After seconds, Retry-After HTTP dates, and
// x-ratelimit-reset unix timestamps.
func RateLimitBackoff(resp *http.Response) time.Duration {
	const fallback = time.Minute
	now := time.Now()
	if raw := strings.TrimSpace(resp.Header.Get("Retry-After")); raw != "" {
		if secs, err := strconv.Atoi(raw); err == nil && secs >= 0 {
			return time.Duration(secs) * time.Second
		}
		if when, err := http.ParseTime(raw); err == nil && when.After(now) {
			return when.Sub(now)
		}
	}
	if raw := strings.TrimSpace(resp.Header.Get("x-ratelimit-reset")); raw != "" {
		if secs, err := strconv.ParseInt(raw, 10, 64); err == nil {
			when := time.Unix(secs, 0)
			if when.After(now) {
				return when.Sub(now)
			}
		}
	}
	return fallback
}

// IsRateLimited reports whether a response is a rate limit. A plain 503 is not
// enough; it needs a retry hint, otherwise it is just an outage.
func IsRateLimited(resp *http.Response) bool {
	if resp.StatusCode == http.StatusTooManyRequests {
		return true
	}
	if resp.StatusCode == http.StatusServiceUnavailable {
		return resp.Header.Get("Retry-After") != "" || resp.Header.Get("x-ratelimit-reset") != ""
	}
	return false
}
