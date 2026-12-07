# Writing a plugin

A plugin is an executable that get hired starts and talks to over gRPC through
[`hashicorp/go-plugin`](https://github.com/hashicorp/go-plugin). Plugins keep
site-specific parsing out of the core app.

## Where plugins live

The host scans `GH_PLUGINS_DIR` (default `./plugins`) for executable files. It
skips directories. A plugin needs no manifest:

```
plugins/
  hn-whoishiring/                       source module (directory)
  get-hired-plugin-hn-whoishiring       executable (built)
```

Build a plugin for the host platform:

```sh
cd plugins/hn-whoishiring
go build -o ../get-hired-plugin-hn-whoishiring .
```

Restart the app after adding or replacing a binary. There is no hot reload.

## A minimal plugin

```go
package main

import (
	"context"
	"net/url"

	goplugin "github.com/hashicorp/go-plugin"
	"github.com/metruzanca/get-hired/pluginapi"
)

type Example struct{}

func (Example) Meta() pluginapi.Meta {
	return pluginapi.Meta{
		Name:       "example",
		APIVersion: pluginapi.APIVersion,
		Title:      "Example",
		Summary:    "Reads jobs from Example.",
		Sources: []pluginapi.Source{
			{Title: "Example jobs", URL: "https://example.com/jobs"},
		},
	}
}

func (Example) Fetch(ctx context.Context, req pluginapi.FetchRequest, h pluginapi.Host) (pluginapi.FetchResult, error) {
	resp, err := h.Do(ctx, pluginapi.HTTPRequest{Method: "GET", URL: req.SourceURL})
	if err != nil {
		return pluginapi.FetchResult{}, err
	}
	if resp.RateLimited {
		return pluginapi.FetchResult{}, &pluginapi.RateLimit{
			Status: resp.Status, RetryAfter: resp.RetryAfter,
		}
	}
	postings := parse(resp.Body, resp.Status)
	return pluginapi.FetchResult{Postings: postings, SourceTitle: "Example jobs"}, nil
}

func main() {
	goplugin.Serve(&goplugin.ServeConfig{
		HandshakeConfig: pluginapi.Handshake,
		Plugins:         pluginapi.PluginSet(&Example{}),
		GRPCServer:      goplugin.DefaultGRPCServer,
	})
}
```

`parse` returns `[]pluginapi.Posting`:

```go
pluginapi.Posting{
	ExternalID: "job-123",                  // durable identity within the source
	URL:        "https://example.com/jobs/123",
	Title:      "Acme | Backend Engineer",
	Body:       "Full posting as plain text.",
	Author:     "alice",
	PostedAt:   time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
	Links:      []string{"https://acme.example/apply"},
}
```

`ExternalID` must stay stable for the same post across fetches. The host
deduplicates on `(source, ExternalID)` and refreshes the raw fields on a
re-sync.

## The API

`pluginapi` is a nested module:

```go
const APIVersion = "0.4"

type Postings interface {
	Meta() Meta
	Fetch(ctx context.Context, req FetchRequest, h Host) (FetchResult, error)
}

type Host interface {
	Do(ctx context.Context, req HTTPRequest) (HTTPResponse, error)
	Setting(ctx context.Context, key string) (string, error)
	Logf(format string, args ...any)
}
```

`Meta`:

- `Name`: identifies the plugin and is stored on each source row.
- `APIVersion`: must equal `pluginapi.APIVersion`.
- `Title`: the plugin's display name, for example `Hacker News`.
- `Summary`: a short description shown on the Sources page.
- `Sources`: the sources the plugin reads. Each `pluginapi.Source` has a
  `Title` and a `URL`. The host creates one source row per entry on startup.
  A plugin can declare several sources, for example multiple searches or
  subreddits, and adding them is a plugin-side change.

`FetchRequest` carries `SourceURL` (one of the URLs the plugin declared) and
`PageURL` (the next page returned by the previous call, empty on the first).

`FetchResult` carries the postings, a human `SourceTitle` (a thread title, a board
name), and an optional `NextPageURL`. When `NextPageURL` is non-empty, the host
calls `Fetch` again with `PageURL` set, up to 20 pages. Postings are deduplicated
by `ExternalID` across pages.

## HTTP goes through the host

Use `h.Do` for every outbound request. The host owns:

- The default user agent. A plugin may ask for a different identity with
  `HTTPRequest.UserAgent`; the host still applies its timeout, redirect
  policy, response cap, and rate limiting. A `User-Agent` header from the
  plugin is ignored.
- The HTTP client timeout and redirect policy.
- A 16 MiB response cap.
- Rate-limit detection and per-host cooling.

`HTTPResponse` includes `Status`, `Headers`, `Body`, `RateLimited`, and
`RetryAfter`. A cooled host is refused locally with a 429-shaped response and
`RateLimited=true`; the plugin should return a `RateLimit` error if it cannot
serve from its own cache.

`Host.Logf` writes a line to the app log prefixed with the plugin name. Plugin
stdout and stderr are not forwarded, so use `Host.Logf` for diagnostics.

## Errors

Return one of the API error types so the host can show a useful message:

```go
&pluginapi.RateLimit{Status: 429, RetryAfter: time.Minute}
&pluginapi.StatusError{Code: 404}
fmt.Errorf("parse page: %w", err)
```

`RateLimit` records the retry window on the source. `StatusError` surfaces the
upstream status. Any other error is stored as the source's `last_error`.

## Handshake and versioning

`pluginapi.Handshake` is shared:

```go
goplugin.HandshakeConfig{
	ProtocolVersion:  1,
	MagicCookieKey:   "GET_HIRED_PLUGIN",
	MagicCookieValue: "get-hired-plugin-v1",
}
```

The host refuses a plugin whose `Meta().APIVersion` does not match its own.
Breaking changes bump `APIVersion` and rebuild every plugin. The host and
plugin modules do not need matching toolchains, because the gRPC boundary
decouples them.

## The Host service lifecycle

The host serves one `Host` service per plugin over the gRPC broker and reuses
it for the plugin's lifetime. The plugin dials that service once and caches the
connection. This avoids a new broker server per fetch.

## The bundled Hacker News plugin

The source is `Ask HN: Who is hiring?`. On the first business day of every
month, around 11am Eastern, the `whoishiring` bot posts the thread and 600+
companies drop remote engineering, product, ops, and marketing roles directly
in the comments. Founders respond to your DMs themselves, and most of these
posts never get syndicated to LinkedIn.

`plugins/hn-whoishiring` declares one source,
`https://news.ycombinator.com/submitted?id=whoishiring`. The plugin fetches that
profile page, picks the newest submission title matching
`Ask HN: Who is hiring?`, then fetches that thread. Its `Fetch` also accepts an
item URL (`https://news.ycombinator.com/item?id=<id>`) or a user URL, but the
bundled `Meta` declares only the profile source.

For a thread it parses the HTML and keeps only top-level comments (`indent=0`).
Each top-level comment becomes one posting. Nested replies, deleted comments, and
flagged comments are skipped. The first line becomes the title, the full text
becomes the body, and external links are collected. The source title is the
thread title.

The parser uses `golang.org/x/net/html`. Tests use small fixtures in
`plugins/hn-whoishiring/testdata`.

## The bundled Reddit plugin

`plugins/reddit` reads five subreddit listing pages:

- `r/RemoteJobs`
- `r/forhire`
- `r/remotework`
- `r/cscareerquestions`
- `r/digitalnomad`

Reddit serves listing pages only to a signed-in browser, so the plugin needs a
`reddit_session` cookie. Add it on the Settings page. The host passes it to the
plugin through `Host.Setting`; the cookie is never logged. When the cookie
expires, Reddit answers with its login wall and the plugin reports that a fresh
cookie is needed. A session file at
`${XDG_CONFIG_HOME:-~/.config}/get-hired/reddit-session` is still accepted as a
fallback.

The plugin uses
[`github.com/metruzanca/old-reddit-client`](https://github.com/metruzanca/old-reddit-client)
and routes its requests through `Host.Do` with a replaceable transport. Reddit
rejects a generic User-Agent, so the transport sets
`HTTPRequest.UserAgent` to the client's browser identity. The host still owns
timeouts, redirects, the response cap, and rate limiting.

Each sync reads up to two listing pages per source, with at least one second
between requests. `r/forhire` keeps only `[Hiring]` titles. The two
discussion-heavy subreddits keep only titles that read like a hiring post.
Self-post text becomes the posting body; link posts use the destination URL.
Tests use synthetic listing fixtures. A live run needs a session in Settings.

## Settings

The host can serve per-plugin configuration through `Host.Setting`. The app
stores these values in the `settings` table under
`plugin:<plugin>:<key>`; an unknown key returns an empty string. The bundled
Reddit plugin uses the `session` key for its `reddit_session` cookie. The value
is set in the Settings page and never written to a plugin file.

## Environment

Plugin subprocesses receive only:

```
PATH, HOME, TMPDIR, LANG, LC_ALL, TZ
XDG_CONFIG_HOME
HTTP_PROXY, HTTPS_PROXY, NO_PROXY, ALL_PROXY
http_proxy, https_proxy, no_proxy, all_proxy
SSL_CERT_FILE, SSL_CERT_DIR
```

The app's API keys and database path are not passed. A plugin that needs
configuration should read it through `Host.Setting`; the app stores the value
in its own database and never puts it in the plugin environment.

## Notes

- Plugins are trusted local executables. Only run binaries you built or
  reviewed.
- A plugin that fails the handshake, has no name, or has a mismatched API
  version is skipped and listed on the Sources page.
- Plugins load in filename order.
- No hot reload. Restart the app after changing a binary.
