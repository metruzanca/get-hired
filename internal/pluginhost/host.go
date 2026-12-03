package pluginhost

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/metruzanca/get-hired/pluginapi"
)

// maxResponseBytes caps a brokered plugin response. Plugins are trusted, but a
// buggy one should not be able to exhaust the host's memory.
const maxResponseBytes int64 = 16 << 20

// UserAgent is the default identity the host sends. A plugin may request a
// different identity per request through HTTPRequest.UserAgent.
const UserAgent = "get-hired/0.1 (personal job board)"

// Host implements pluginapi.Host for one plugin. Every outbound request goes
// through here, so the host owns the user agent, timeouts, response cap, and
// per-host cooldown.
type Host struct {
	client  *http.Client
	cool    *Cooldown
	name    string
	setting func(context.Context, string) (string, error)
}

func NewHost(client *http.Client, cool *Cooldown, name string) *Host {
	return &Host{client: client, cool: cool, name: name}
}

// SetSettingProvider wires the per-plugin configuration lookup. The registry
// sets it when it loads a plugin.
func (h *Host) SetSettingProvider(f func(context.Context, string) (string, error)) {
	h.setting = f
}

// Setting returns a configuration value the app stores for this plugin.
func (h *Host) Setting(ctx context.Context, key string) (string, error) {
	if h.setting == nil {
		return "", nil
	}
	return h.setting(ctx, key)
}

func (h *Host) Do(ctx context.Context, req pluginapi.HTTPRequest) (pluginapi.HTTPResponse, error) {
	method := req.Method
	if method == "" {
		method = http.MethodGet
	}
	if h.cool != nil {
		if cooling, remaining := h.cool.Cooling(req.URL); cooling {
			return pluginapi.HTTPResponse{
				Status:      http.StatusTooManyRequests,
				RateLimited: true,
				RetryAfter:  remaining,
			}, nil
		}
	}

	httpReq, err := http.NewRequestWithContext(ctx, method, req.URL, strings.NewReader(string(req.Body)))
	if err != nil {
		return pluginapi.HTTPResponse{}, err
	}
	// The host owns the default User-Agent. A plugin may ask for a specific
	// identity, which is still subject to the host's timeout, redirect,
	// response cap, and rate limiting.
	agent := strings.TrimSpace(req.UserAgent)
	if agent == "" {
		agent = UserAgent
	}
	httpReq.Header.Set("User-Agent", agent)
	for k, v := range req.Headers {
		if strings.EqualFold(k, "User-Agent") {
			continue
		}
		httpReq.Header.Set(k, v)
	}

	client := h.client
	if req.NoRedirect {
		c := *h.client
		c.CheckRedirect = func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}
		client = &c
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return pluginapi.HTTPResponse{}, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return pluginapi.HTTPResponse{}, err
	}
	if int64(len(body)) > maxResponseBytes {
		return pluginapi.HTTPResponse{}, fmt.Errorf("response exceeds %d bytes", maxResponseBytes)
	}

	if IsRateLimited(resp) {
		backoff := RateLimitBackoff(resp)
		if h.cool != nil {
			h.cool.Cool(req.URL, time.Now().Add(backoff))
		}
		log.Printf("plugin %s: upstream rate limited %s, cooling %s", h.name, req.URL, backoff.Round(time.Second))
		return pluginapi.HTTPResponse{
			Status:      resp.StatusCode,
			Headers:     headerMap(resp.Header),
			Body:        body,
			RateLimited: true,
			RetryAfter:  backoff,
		}, nil
	}

	return pluginapi.HTTPResponse{
		Status:  resp.StatusCode,
		Headers: headerMap(resp.Header),
		Body:    body,
	}, nil
}

func (h *Host) Logf(format string, args ...any) {
	log.Printf("plugin %s: %s", h.name, fmt.Sprintf(format, args...))
}

func headerMap(h http.Header) map[string]string {
	out := make(map[string]string, len(h))
	for k, v := range h {
		if len(v) > 0 {
			out[k] = v[0]
		}
	}
	return out
}
