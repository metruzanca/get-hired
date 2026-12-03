# get hired

A pluggable personal job board. Source plugins ingest job posts, OpenRouter
rates each one against a master resume, and the board keeps the strongest
matches in front of you while everything else waits in a searchable backlog.

## What it does

- **Kanban board** with six stages: New, Shortlist, Applied, Interviewing,
  Offer, Closed.
- **Backlog** for every ingested post. Low match scores and non-job comments
  stay here, sorted by score, so nothing is discarded and the board stays
  focused.
- **Companies tab** that groups leads from every source under one company,
  keeps company notes and a company applied date, and supports search, manual
  entries, and company merges.
- **AI rating** with one structured OpenRouter call per post. The result
  includes a score, a short summary, strengths, gaps, red flags, and extracted
  company, role, location, salary, workplace, seniority, tech stack, and visa
  details.
- **Automatic promotion.** A real job post at or above the threshold moves to
  the board. Moving a lead out of New locks it active so later ratings cannot
  demote it.
- **Pluggable sources** over `hashicorp/go-plugin` and gRPC. Plugins run out of
  process, use a host-mediated HTTP client, declare their API version, and
  declare the sources they read.
- **Bundled Hacker News plugin** that follows the newest
  `Ask HN: Who is hiring?` thread from the `whoishiring` profile and ingests
  every top-level comment. The thread lands on the first business day of each
  month around 11am Eastern, when 600+ companies post remote engineering,
  product, ops, and marketing roles in the comments. Founders answer DMs
  themselves, and most of these posts never reach LinkedIn.
- **Bundled Reddit plugin** that reads five remote and hiring subreddits:
  `r/RemoteJobs`, `r/forhire`, `r/remotework`, `r/cscareerquestions`, and
  `r/digitalnomad`. It keeps `[Hiring]` posts from `r/forhire` and filters
  hiring words from the two discussion-heavy subreddits.

## Requirements

- Go 1.27 or newer.
- The latest gothic checkout next to this repository:

  ```
  ~/dev/gothic
  ~/dev/get-hired
  ```

  `go.mod` uses `replace github.com/metruzanca/gothic => ../gothic`. If your
  checkout is elsewhere, update that line. The generated `.gth` artifacts are
  committed, but `make generate` needs the checkout to regenerate them.

## Quick start

```sh
make build
./get-hired
```

Open <http://localhost:8080>. The app binds `0.0.0.0:8080` by default so a
tailnet device can reach it. Set `GH_ADDR` or `PORT` to change that.

1. Open **Settings**.
2. Paste your master resume as JSON Resume into the resume box, or copy
   [`resume.example.json`](resume.example.json) as a starting point.
3. Add an OpenRouter API key and pick a model. The default is
   `deepseek/deepseek-v4.1-flash`.
4. Open **Sources** and click **Sync** on the Hacker News source.

On startup, every loaded plugin's declared sources are added to the database.
New leads start in the backlog and are rated in the background.

## How a sync works

1. The host asks the source's plugin for every page of leads.
2. The plugin uses `Host.Do` for HTTP, so the host applies its user agent,
   timeout, response cap, and per-host rate-limit cooldown. A plugin may ask for
   a different user agent per request.
3. New leads are inserted and existing ones have their raw post fields
   refreshed. Stage, priority, and an existing rating are never reset.
4. The rating worker claims pending leads, calls OpenRouter, stores the result,
   links a job posting to its company, and promotes or keeps the lead according
   to the threshold.
5. The UI polls a snapshot while ratings are in progress.

The HN plugin declares one source, the profile URL
(`https://news.ycombinator.com/submitted?id=whoishiring`). It follows the newest
hiring thread each time, so next month's thread is picked up automatically.

Set `GH_SYNC_INTERVAL` to sync automatically, for example `GH_SYNC_INTERVAL=3h`.
On startup the app syncs sources whose last sync is older than the interval,
then repeats on that interval while it runs. Empty or `0` leaves sync manual.
Intervals shorter than a minute are clamped to one minute.

## Ratings

The worker sends the full resume JSON, optional matching preferences, and the
post to the selected model. The response is a JSON schema with these fields:

- `is_job_posting` and a 0-100 `score`
- `verdict` and a short `summary`
- extracted `company`, `role`, `location`, `workplace`, `salary`, `seniority`,
  `tech_stack`, and `visa`
- up to four strengths, four gaps, and three red flags

Ratings run with bounded concurrency and retry transient upstream failures.
OpenRouter rate limits pause the worker and surface the reason in the UI.
Tokens and reported cost are stored per lead and totaled in Settings.

Reasoning models can spend the whole output budget before writing JSON. The
client starts with 4096 output tokens and retries once with 8192 and reasoning
disabled when the model returns empty or truncated content. A failed rating
keeps the raw model output so the lead drawer can show what went wrong.

The default threshold is 65. Change it in Settings, then use **Re-rate all** if
you want the new threshold applied to existing scores.

## Companies

Companies group leads across sources by a normalized name and company aliases.
A company is created when a rating marks a post as a job and extracts a company
name. Unrated leads and posts marked as not a job do not create companies.
Existing rated leads are backfilled once on the schema 2 migration.

A company carries notes, a website, and a company applied date. The applied date
is manual and independent of lead stages. If a lead is in Applied, Interviewing,
or Offer but the company has no applied date, the company detail suggests one.
Moving a lead never sets or clears the company applied date.

The Companies tab searches company names, company aliases, websites, and notes.
It filters by all companies, companies with a company applied date, companies
without one, or companies with an open lead. You can add a company manually for
an application that happened before the app. Renaming a company to an existing
name performs a company merge: leads, notes, the earliest applied date, and
aliases move to the surviving company.

See [`docs/companies.md`](docs/companies.md) for the identity and merge rules.

## Configuration

All variables are optional. See [`.env.example`](.env.example).

| Variable | Default | Purpose |
| --- | --- | --- |
| `GH_DB` | `./data/get-hired.db` | SQLite database file |
| `GH_ADDR` | `0.0.0.0:8080` | Listen address |
| `PORT` | empty | Overrides the port in `GH_ADDR` |
| `GH_PLUGINS_DIR` | `./plugins` | Directory scanned for plugin executables |
| `OPENROUTER_API_KEY` | empty | Overrides the key stored in Settings |
| `GH_OPENROUTER_BASE_URL` | OpenRouter | Optional compatible base URL |
| `GH_RATING_CONCURRENCY` | `3` | Concurrent rating calls |
| `GH_SYNC_INTERVAL` | empty | Auto sync interval, for example `3h`. Empty or `0` is manual |

There is no authentication. Run it on a trusted machine and network, or put
it behind your own proxy.

## Plugins

Plugin binaries live in `GH_PLUGINS_DIR`. The host skips directories and
non-executable files, starts each executable, verifies the go-plugin handshake
and `pluginapi.APIVersion`, and records load failures in the Sources page.

The bundled plugin sources live in
[`plugins/hn-whoishiring`](plugins/hn-whoishiring) and
[`plugins/reddit`](plugins/reddit). `make build` compiles them to
`plugins/get-hired-plugin-hn-whoishiring` and
`plugins/get-hired-plugin-reddit`.

The domain vocabulary is in [`GLOSSARY.md`](GLOSSARY.md). The plugin API is a
small gRPC service:

```go
type Leads interface {
	Meta() Meta
	Fetch(ctx context.Context, req FetchRequest, h Host) (FetchResult, error)
}

type Host interface {
	Do(ctx context.Context, req HTTPRequest) (HTTPResponse, error)
	Setting(ctx context.Context, key string) (string, error)
	Logf(format string, args ...any)
}
```

A plugin returns leads with a durable `ExternalID`, a URL, a heading, the full
post text, an author, a posted time, and extracted links. The host deduplicates
on `(source, external ID)`. See [`docs/plugins.md`](docs/plugins.md) for the
wire protocol, pagination, error types, and a minimal plugin.

### Reddit setup

Reddit serves subreddit listing pages only to a signed-in browser, so the
plugin needs a `reddit_session` cookie. The plugin loads and declares its
sources without one, but every sync fails until a session is added.

1. Sign in at `old.reddit.com`.
2. Open your browser's developer tools, find the `reddit_session` cookie, and
   copy its value.
3. Open **Settings**, paste the value under **Reddit**, and save.

The session is stored in the local SQLite database and passed to the plugin
through the host settings API. It is never logged. When it expires, the
Sources page reports a login error; replace the session in Settings. A session
file at `${XDG_CONFIG_HOME:-~/.config}/get-hired/reddit-session` still works as
a fallback.

## Manual search workflows

Some useful sources cannot be honest plugins. Search those by hand and add a
company manually when a lead is worth tracking.

### LinkedIn early applicants

The LinkedIn guest job endpoint returns `429` to a non-browser User-Agent, and
scraping LinkedIn violates their terms. get hired does not read it.

1. Open a private window and stay logged out.
2. Search your job title plus `remote` and set Date posted to Past 24 hours.
3. In the URL, change `r86400` to `r3600`. The `r` value is the window in
   seconds, so `r3600` is one hour.
4. Append `&f_EA=true` for jobs tagged "Be an early applicant".

Fewer applicants means fewer people ahead of you. Apply from that page, then
add the company manually if you want to track it.

### TrueUp portfolio boards

[TrueUp](https://www.trueup.io/jobs) aggregates the portfolio job boards of
Sequoia, a16z, First Round, Y Combinator, and other investors. Startup roles
often appear there before they reach LinkedIn.

TrueUp's search is authenticated, its company pages sit behind Cloudflare, and
its public jobs page returns the same 15 featured roles with no filters. get
hired cannot reproduce that search, so open the site and search manually.

### SEC Form D funding signals

Form D filings are public and often precede hiring by two to four weeks. The
plugin is not built yet. See [`docs/edgar-formd.md`](docs/edgar-formd.md) for
the verified data sources, the filter rules, and the open design decision.

## Data and privacy

- The SQLite database holds sources, leads, companies, settings, the resume
  copy, and ratings.
- Company notes and the company applied date stay local. They are not sent to
  OpenRouter.
- The resume, matching preferences, and post text are sent to OpenRouter for
  rating. The app does not send anything else.
- The API key and the Reddit session are stored in SQLite. `OPENROUTER_API_KEY`
  takes precedence over the stored OpenRouter key.
- Plugin subprocesses receive a minimal environment. Server secrets such as
  `OPENROUTER_API_KEY` are not passed to them.
- The app does not delete old leads when a new HN thread appears. Everything
  stays available in the backlog.

## Development

```sh
make generate   # regenerate app_gothic.go and app_gothic.js
make build      # generate, build the app, build plugins
make dev        # build and run
make test       # root module and nested modules
make fmt
make vet
```

The generated `app_gothic.go` and `app_gothic.js` files are committed. Edit
`app.gth` and `components.gth`, never the generated files.

Project layout:

```
app.gth                  model, messages, update, App view
components.gth           pure components
main.go                  wiring, plugins, server, procedures
internal/store           SQLite schema and queries
internal/pluginhost      loader, host-mediated HTTP, cooldown
internal/openrouter      chat client, prompt, response parsing
internal/rating          background worker
internal/app             app service and view models
pluginapi                nested module: handshake, proto, gRPC wrapper
plugins/hn-whoishiring   bundled Hacker News source
plugins/reddit           bundled Reddit subreddit source
docs/                    architecture, companies, plugin authoring, and ADRs
GLOSSARY.md              domain vocabulary
```

## Limitations

- Single user, no authentication.
- Sync is manual unless `GH_SYNC_INTERVAL` is set. The interval is global, not
  per source, so a short interval rechecks every source.
- Plugins are trusted local executables. Only run plugins you built or reviewed.
- Companies come only from rated job postings. If ratings are not configured,
  the Companies tab stays empty until you add companies manually.
- The company applied date is manual. A lead's Applied stage does not set it.
- There is no LinkedIn or TrueUp ingestion. See
  [Manual search workflows](#manual-search-workflows) for the by-hand process.
- The board and backlog load into memory. Both are fine for the few hundred
  posts a monthly HN thread produces, not for a large continuous feed.
- The gothic client subset has some sharp edges with local slice copies and
  reassignments. The update code avoids them, and `docs/architecture.md`
  records the patterns that are safe.
