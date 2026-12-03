// Package pluginapi defines the contract between get-hired and its source
// plugins. A plugin is an executable that get-hired starts and talks to over
// gRPC through hashicorp/go-plugin. Breaking changes bump APIVersion.
package pluginapi

import (
	"context"
	"time"
)

// APIVersion is the plugin API version. The host refuses a plugin whose
// Meta().APIVersion differs.
const APIVersion = "0.4"

// Meta describes a plugin to the host.
type Meta struct {
	// Name identifies the plugin and is stored on a source row.
	Name string
	// APIVersion must equal APIVersion for the host to load the plugin.
	APIVersion string
	// Title is the display name for the plugin, for example "Hacker News".
	Title string
	// Summary is a short description shown on the Sources page.
	Summary string
	// Sources are the sources this plugin declares. Each one becomes a row
	// on the Sources page.
	Sources []Source
}

// Source is one source URL a plugin declares.
type Source struct {
	// Title is the display label for the source.
	Title string
	// URL is the source URL the plugin fetches leads from.
	URL string
}

// Lead is one job posting a plugin found.
type Lead struct {
	// ExternalID is the plugin's durable identity for this lead within the
	// source. Re-fetching the source must produce the same value for the same
	// post.
	ExternalID string
	// URL is the permalink to the original post.
	URL string
	// Title is the display heading, usually the first line of the post.
	Title string
	// Body is the full post as plain text.
	Body string
	// Author is the site-specific poster name, when known.
	Author string
	// PostedAt is when the post was created. Zero means unknown.
	PostedAt time.Time
	// Links are external URLs found in the post.
	Links []string
}

// FetchRequest asks a plugin for one batch of leads.
type FetchRequest struct {
	// SourceURL is the URL the user configured for the source.
	SourceURL string
	// PageURL is the next page returned by a previous Fetch. Empty on the
	// first call.
	PageURL string
}

// FetchResult is one batch of leads.
type FetchResult struct {
	Leads []Lead
	// SourceTitle is the human title of the fetched thing, for example the
	// Hacker News thread title.
	SourceTitle string
	// NextPageURL asks the host for another page when non-empty.
	NextPageURL string
}

// Leads is implemented by every source plugin.
type Leads interface {
	// Meta describes the plugin. The host checks APIVersion before using it.
	Meta() Meta
	// Fetch returns leads for a source URL. Use Host.Do for every outbound
	// request so the host can pace it and apply its user agent.
	Fetch(ctx context.Context, req FetchRequest, h Host) (FetchResult, error)
}

// Host is the set of calls a plugin may make back into get-hired.
type Host interface {
	// Do performs an HTTP request through the host. The host owns the user
	// agent, timeout, redirect policy, response size cap, and rate limiting.
	Do(ctx context.Context, req HTTPRequest) (HTTPResponse, error)
	// Setting returns a configuration value the app stores for this plugin.
	// An unknown key returns an empty value.
	Setting(ctx context.Context, key string) (string, error)
	// Logf writes a line to the get-hired log, prefixed with the plugin name.
	Logf(format string, args ...any)
}

// HTTPRequest is a host-mediated outbound request.
type HTTPRequest struct {
	Method string
	URL    string
	// Headers are added to the request. The host overrides User-Agent.
	Headers map[string]string
	Body    []byte
	// NoRedirect returns the first 3xx response instead of following it.
	NoRedirect bool
	// UserAgent overrides the host's default identity for this request. Empty
	// keeps the default. The host still owns timeout, redirects, the response
	// cap, and rate limiting. A User-Agent in Headers is ignored.
	UserAgent string
}

// HTTPResponse is a host-mediated response. The body is read fully and capped
// by the host.
type HTTPResponse struct {
	Status  int
	Headers map[string]string
	Body    []byte
	// RateLimited means the host saw a 429 or a 503 with a retry hint and
	// cooled the request host. The response is still returned so a plugin can
	// recover from its own cache.
	RateLimited bool
	// RetryAfter is the host's cooling window when RateLimited is true.
	RetryAfter time.Duration
}
