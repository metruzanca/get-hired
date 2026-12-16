# get hired

A pluggable personal job search funnel. Source plugins ingest job postings,
OpenRouter rates each one against a master resume plus optional matching notes,
and qualifying postings become applications the board tracks from planning to
outcome. Postings and applications are separate: the posting holds the job
description and AI insights, the application holds your stage, meetings, notes,
and timeline.

<img width="1712" height="1113" alt="image" src="https://github.com/user-attachments/assets/e20b0854-7c12-4d1f-a006-b5e0b7ec1980" />


## What it does

- **Kanban board** of applications in five stages: To apply, Applied,
  Interviewing, Offer, Closed.
- **Postings library** for every ingested post. Low match scores and non-job
  comments stay here, sorted by score, so nothing is discarded. Hide a posting
  to keep it out of view without deleting it.
- **Applications** that link back to their posting and track the stage, outcome,
  meeting schedule, notes, and a full timeline. One posting can be applied to
  more than once over time; only one application is open at a time.
- **Meeting tracking** with kind, start, duration, attendees, location or link,
  status, and notes. Scheduling on an Applied application moves it to
  Interviewing.
- **Companies tab** that groups postings from every source under one company,
  keeps company notes, derives the applied date from the earliest application,
  and supports search, manual entries, and company merges.
- **Recruiters tab** that tracks the person or agency who supplied a posting, with
  contact details, notes, and the postings attributed to them.
- **Paste job entry** from the postings library, Sources page, or a recruiter.
  Paste text from a job board, company site, or message. AI fills in the fields
  and rates the match. Start an application from the posting when you decide to
  pursue it.
- **AI rating** with one structured OpenRouter call per post. The result
  includes a score, a short summary, strengths, gaps, red flags, and extracted
  company, role, location, salary, workplace, job URL, seniority, tech stack,
  and visa details.
- **Auto-add.** A real job post at or above the threshold becomes a To apply
  application if the posting has no open application. Re-rates never duplicate
  or remove an application.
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
- **Linked job verification** for Ashby, Greenhouse, and Workday links. The app
  fetches the public posting, marks it open or closed, and shows the verified
  description and details.
- **Application prefill** that opens the application in Chrome, fills the
  resume-derived fields, attaches a generated PDF, and brings employer-specific
  questions back into the apply drawer.

## Requirements

- Go 1.27 or newer.
- Node.js 18 or newer for the resume PDF renderer. `make resume-tools`
  installs the pinned `resume-cli` package. The browser automation downloads
  its own Playwright driver on first use, but it drives your system Chrome.
- Docker if you want to build the production image locally.

## Quick start

```sh
make build
make resume-tools   # once, for application PDFs
./get-hired
```

Open <http://localhost:8080>. The app binds `0.0.0.0:8080` by default so a
tailnet device can reach it. Set `GH_ADDR` or `PORT` to change that.

1. Open **Settings**.
2. Paste your master resume as JSON Resume into the resume box, or copy
   [`resume.example.json`](resume.example.json) as a starting point. Add any
   side projects or extra skills in **Matching notes**.
3. Add an OpenRouter API key and pick a model. The default is
   `deepseek/deepseek-v4.1-flash`.
4. Open **Sources** and click **Sync** on the Hacker News source.

On startup, every loaded plugin's declared sources are added to the database.
New postings start in the postings library and are rated in the background.

## Deployment

Production runs on Railway from the `metruzanca/get-hired` GitHub repository.
Push to `main` and Railway builds the `Dockerfile` and deploys it. The image
bundles the app, both plugins, Chromium, and the pinned resume renderer.

The production database and browser state live on a Railway volume mounted at
`/data`:

- `/data/get-hired.db`
- `/data/browser`
- `/data/resume.pdf`

Do not delete the volume. Railway health checks use `/healthz`.

Set `GH_USERNAME` and `GH_PASSWORD` on the service to protect the app with a
session login page at `/`. If either is empty, the app runs without
authentication.

To restore a database, upload it to `/data/import.db` on the volume and restart
the service. The container entrypoint replaces the live database before the app
starts.

## MCP

get-hired serves a remote Model Context Protocol endpoint at
`https://<your-app-domain>/mcp`, so opencode, Claude Code, and other MCP clients
can read and update the same data as the UI.

Enable it by setting `GH_MCP_TOKEN` on the service and redeploying. Generate a
token with `openssl rand -hex 32`. When the variable is empty, `/mcp` returns
404. The token is separate from `GH_USERNAME` and `GH_PASSWORD`: every MCP
request needs `Authorization: Bearer <token>`, and a browser login cookie does
not authorize MCP. Change the variable to rotate the token and revoke old
clients.

The server uses stateless Streamable HTTP. Tools:

- Read: `overview`, `search_postings`, `get_posting`, `list_applications`,
  `get_application`, `list_companies`, `get_company`, `list_recruiters`,
  `get_recruiter`, `get_matching_notes`, `preview_rerate_postings`,
  `list_recruiter_interactions`, `get_recruiter_interaction`,
  `get_recruiter_brief`.
- Write: `add_posting`, `create_application`, `move_application`,
  `close_application`, `add_application_note`, `schedule_meeting`,
  `set_posting_hidden`, `set_matching_notes`, `append_matching_notes`,
  `rerate_postings`, `create_recruiter`, `add_recruiter_interaction`,
  `update_recruiter_interaction`, `refresh_recruiter_brief`.

Matching notes are the one settings field exposed to agents. Agents can read
them, replace them, or append a paragraph without touching the resume,
preferences, key, or other settings. Changing notes affects future ratings;
existing ratings are not re-run and the note tools do not call OpenRouter or
spend credits.

`preview_rerate_postings` and `rerate_postings` use the same source and posted
date filters as the UI. They default to postings classified as jobs from the
first day of the current month, excluding hidden postings. Pending and running
postings are left alone. `rerate_postings` queues the selection for the
background worker, which calls OpenRouter, can cost money, overwrites scores,
and can create new To apply applications when auto-add is enabled.

`refresh_recruiter_brief` sends all interactions for that recruiter to
OpenRouter and can cost money. Interaction deletes are UI-only; MCP has no
delete tools.

There are no tools for deletes, other settings, resume or key access, syncing,
or browser application submission. `add_posting` saves the fields the agent
supplies and marks the posting **Not rated**; it does not call OpenRouter or
spend credits. Job descriptions, notes, messages, and contact details are
returned as untrusted data.

The checked-in `opencode.json` connects this project to the production
endpoint and reads the token from `.env.mcp`, which is gitignored. Put the token
in that file with no extra whitespace:

```sh
printf '%s' '<your-token>' > .env.mcp
```

For another project, use the same config shape and either a `{file:...}`
reference or `{env:...}`:

```json
{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "servers": {
      "get-hired": {
        "type": "remote",
        "url": "https://<your-app-domain>/mcp",
        "oauth": false,
        "headers": {
          "Authorization": "Bearer {env:GET_HIRED_MCP_TOKEN}"
        }
      }
    }
  }
}
```

Claude Code:

```sh
claude mcp add --transport http get-hired \
  https://<your-app-domain>/mcp \
  --header "Authorization: Bearer <your-token>"
```

## How a sync works

1. The host asks the source's plugin for every page of postings.
2. The plugin uses `Host.Do` for HTTP, so the host applies its user agent,
   timeout, response cap, and per-host rate-limit cooldown. A plugin may ask for
   a different user agent per request.
3. New postings are inserted and existing ones have their raw post fields
   refreshed. Hidden state and an existing rating are never reset.
4. The linked-job worker finds Ashby, Greenhouse, and Workday links, checks
   whether the posting is still open, and stores its verified details.
5. The rating worker claims pending postings, calls OpenRouter, stores the
   result, links a job posting to its company, and creates a To apply
   application when the score clears the threshold.
6. The UI polls a snapshot while ratings or linked-job checks are in progress.

The HN plugin declares one source, the profile URL
(`https://news.ycombinator.com/submitted?id=whoishiring`). It follows the newest
hiring thread each time, so next month's thread is picked up automatically.

Set `GH_SYNC_INTERVAL` to sync automatically, for example `GH_SYNC_INTERVAL=3h`.
On startup the app syncs sources whose last sync is older than the interval,
then repeats on that interval while it runs. Empty or `0` leaves sync manual.
Intervals shorter than a minute are clamped to one minute.

## Ratings

The worker sends the full resume JSON, optional matching notes, optional
matching preferences, and the post to the selected model. Matching notes are
freeform candidate context, such as side projects or skills missing from the
resume, and count as evidence when judging relevancy. Matching preferences are
constraints such as location, compensation, work authorization, and schedule.
Changing either applies to future ratings. Use **Re-rate matching** in Settings
to choose a source and posted date range, or **Re-rate all** for every posting.
The matching filter defaults to Hacker News postings from the first day of the
current month, classified as jobs and not hidden. It previews how many postings
match and how many will be queued; pending and running postings are left alone.
Queued postings call OpenRouter again and can cost money.

The response is a JSON schema with these fields:

- `is_job_posting` and a 0-100 `score`
- `verdict`
- `summary`, shown as **What the role wants**
- extracted `company`, `role`, `location`, `workplace`, `salary`, `seniority`,
  `tech_stack`, and `visa`
- up to four strengths, four gaps, and three red flags

The score and verdict judge candidate fit. The summary, strengths, gaps, and
red flags describe the posting itself. The summary and strengths use the
posting's wording and preserve exact thresholds, such as "at least 4 years",
instead of restating the candidate's experience. Strengths are requirements or
offerings stated in the posting. Gaps are details the posting leaves missing or
unclear and materially affect evaluating the role, and the section is omitted
when there are no such gaps. Generic missing benefits, PTO, employment type, or
interview process details are not added just to fill the list. Red flags are
concerning signals visible in the posting. None of these four fields mention
the candidate, resume, or matching notes.

Ratings run with bounded concurrency and retry transient upstream failures.
OpenRouter rate limits pause the worker and surface the reason in the UI.
Tokens and reported cost are stored per posting and totaled in Settings.

Reasoning models can spend the whole output budget before writing JSON. The
client starts with 4096 output tokens and retries once with 8192 and reasoning
disabled when the model returns empty or truncated content. A failed rating
keeps the raw model output so the posting page can show what went wrong.

The default threshold is 65. Change it in Settings, then use **Re-rate
matching** or **Re-rate all** if you want the new threshold applied to existing
scores. Auto-add is on by
default: a qualifying posting creates a To apply application once. Postings you
hid are skipped.

## Companies

Companies group postings across sources by a normalized name and company aliases.
A company is created when a rating marks a post as a job and extracts a company
name, or when a manual posting includes a company. Unrated ingested postings and posts
marked as not a job do not create companies.
Existing rated postings are backfilled once on the schema 2 migration.

A company carries notes and a website. Its applied date is derived from the
earliest application's applied date, so it cannot drift from the applications.
The company is never edited by hand to mark applied.

The Companies tab searches company names, company aliases, websites, and notes.
It filters by all companies, companies with an application, companies without
one, or companies with an open application. You can add a company manually for
an application that happened before the app. Renaming a company to an existing
name performs a company merge: postings, notes, and aliases move to the
surviving company.

See [`docs/companies.md`](docs/companies.md) for the identity and merge rules.

## Manual postings and recruiters

Not every posting comes from a plugin. **Paste job** on the Postings page, the
Manual source row, or a recruiter's detail drawer is the main way to add one.
Paste the job text from a job board, company site, or message. The posting is
created immediately against the Manual source with the pasted text as its
description, a temporary title such as `Pasted posting - amber-heron`, and a
pending rating. Pasting the same text again opens the existing posting.

The rating AI fills company, role, location, workplace, salary, and job URL
from the pasted text. It also rates the match and replaces the temporary title
with `Company - Role`, or just `Role` when the company is unknown. A non-job
keeps the temporary title and does not fill fields. Links in the paste are not
fetched by this flow; the rating records a job link only when the text includes
one. A URL supplied later still gets the normal linked-job check.

Use **Edit** on the posting page after AI has filled the fields, or while it is
still reading the paste. Title, company, role, location, workplace, salary, job
URL, and description are editable. Fields you change become user-owned, and a
fresh rating fills only the fields you have not changed. Clearing a field keeps
it cleared. Saving a content change queues a fresh rating. Changing the job URL
also discards the linked-job check so it runs again. Pasting a job requires an
OpenRouter API key and a master resume in Settings.

The Manual source is a real row on the Sources page. It is disabled, has no sync
action, and only exists to group pasted postings and offer the Paste job
action.

**Recruiters** are tracked separately from companies. A recruiter has a name,
agency, email, phone, profile URL, and notes. Create the recruiter first, then
add interactions, paste a job for that recruiter, or do both. One posting can be
linked to one recruiter. Recruiters are matched by normalized name and agency,
so the same name at two agencies stays separate. Use the Recruiters tab to
search, add, edit, delete, and see every posting a recruiter supplied. Assign or
clear a posting's recruiter in the posting's Edit dialog.

Open a recruiter to see their **interactions** timeline and **recruiter brief**.
An interaction is one dated email, LinkedIn message, call, meeting, or other
exchange. It stores kind, direction, occurred date, optional subject, the
untouched pasted content, and separate user notes. Interactions can be edited or
deleted with confirmation. Deleting a recruiter deletes their interactions and
brief; postings stay and lose the recruiter link.

The **recruiter brief** is AI-maintained from that recruiter's interactions only.
It contains a summary and cited facts about identity, roles and companies,
compensation context, preferences, promises and follow-ups, and relationship
context. Adding, editing, or deleting an interaction marks the brief stale.
**Refresh profile** rebuilds the brief from all interactions using the configured
OpenRouter key and model. The previous brief stays visible if a refresh fails.
Interactions are sent to OpenRouter only when you refresh the brief.

## Interview questions

Each application has an **Interview questions** section with questions to ask a
recruiter or interviewer. Questions belong to the application and stay reusable
across conversations. Each one carries its wording, a short explanation of what
it uncovers and why it signals interest, a suggested audience, the meeting kinds
it fits, and the context that prompted it. The upcoming meeting card shows the
planned questions tagged for that meeting kind.

New questions are added automatically after a submission, an application note,
a scheduled or changed meeting, a completed meeting with notes, or a changed
role description. Stage moves, cancellations, answer edits, and other smaller
changes only mark the set stale for a manual **Generate new questions** run. A
manual run is always available. Generation runs in the background with the
configured OpenRouter key and model. Consecutive changes coalesce into at most
one queued follow-up, and a failed run keeps existing questions and shows the
error with a retry action.

Questions move through Planned, Asked, Dismissed, and Superseded. Marking a
question asked lets you save what you learned, and later runs use saved answers
for follow-ups. Editing changes only the wording. Dismissing hides a question
without deleting its history. A later run may supersede a planned question with
a visible reason when new information makes it pointless; asked questions are
never superseded. Closed applications do not start automatic runs.

Generation reads this application's posting, verified role data, rating, master
resume, matching notes and preferences, company and recruiter notes, timeline,
meetings, submission answers, and existing questions with their answers. It
does not read other applications. Those inputs are sent to OpenRouter only when
a run executes.

## Linked jobs

A posting often links to an Ashby, Greenhouse, or Workday posting. The app detects
that link, fetches the public job data, and records whether the posting is still
open. The posting page shows the provider, the verified status, the verified
description, and a direct application link.

- **Greenhouse** uses the public job board API and recognizes embedded
  `?gh_jid=` links on company domains.
- **Ashby** uses the public job board API, with the job page's embedded data as
  a fallback for unlisted direct links.
- **Workday** uses the public `wday/cxs` detail endpoint.

A 404 is treated as closed. Network and login failures are recorded as check
failures, not as closed jobs. Checks run in the background for new postings and
re-run after `GH_ATS_RECHECK` (24 hours by default). The Sources page has a
Check linked jobs button. Closed jobs are flagged but no application is changed
automatically.
See [`docs/ats.md`](docs/ats.md) for provider details,
statuses, and troubleshooting.

## Applying

When a verified link has a supported application page, the posting page shows a
Start application button. Starting one creates a To apply application if there
is none, then opens a real Chrome window, fills the basic fields from the master
resume, attaches the generated resume PDF, and brings the remaining employer
questions back into the apply drawer. Fill those in the app, click Save answers
and check, then Submit application.

- The browser uses a persistent profile, so an ATS login survives between
  applications. No passwords are stored. Sign in once in the window, then click
  Check again. This is mainly needed for Workday, which requires an account per
  tenant.
- Greenhouse and Ashby use their public application pages. Workday walks the
  wizard and prompts for each page's questions. If a tenant uses a control the
  automation does not understand, the browser is left open for you to finish,
  and the drawer has Confirm submitted to record the result.
- Applications always pass through a review and submit step. There is no silent
  auto-submit.
- A successful submission records a submission on the application, moves it to
  Applied, stamps the applied date, and writes a submission event to the
  timeline.

### Application resume PDF

Applications need a document, not JSON. The app renders the master JSON Resume
with [`resume-cli`](https://github.com/jsonresume/resume-cli) and the `even`
theme, then stores the PDF in SQLite and reuses it until the resume changes.

```sh
make resume-tools
```

`make dev` also runs that target. Set `GH_RESUME_THEME` to use another installed
theme, or `GH_RESUME_CLI` and `GH_NODE_PATH` when the default paths are wrong.
The Settings page has a Generate application PDF button and shows when the
cached PDF is out of date.

## Configuration

All variables are optional. See [`.env.example`](.env.example).

| Variable | Default | Purpose |
| --- | --- | --- |
| `GH_DB` | `./data/get-hired.db` | SQLite database file |
| `GH_ADDR` | `0.0.0.0:8080` | Listen address |
| `PORT` | empty | Overrides the port in `GH_ADDR` |
| `GH_USERNAME` | empty | Login page username. Set with `GH_PASSWORD` to protect the app |
| `GH_PASSWORD` | empty | Login page password. Set with `GH_USERNAME` to protect the app |
| `GH_MCP_TOKEN` | empty | Bearer token for `/mcp`. Empty disables the MCP endpoint |
| `GH_PLUGINS_DIR` | `./plugins` | Directory scanned for plugin executables |
| `OPENROUTER_API_KEY` | empty | Overrides the key stored in Settings |
| `GH_OPENROUTER_BASE_URL` | OpenRouter | Optional compatible base URL |
| `GH_RATING_CONCURRENCY` | `3` | Concurrent rating calls |
| `GH_SYNC_INTERVAL` | empty | Auto sync interval, for example `3h`. Empty or `0` is manual |
| `GH_ATS_RECHECK` | `24h` | How often to re-check a linked ATS job |
| `GH_ATS_RETRY` | `1h` | Retry delay after a failed linked-job check |
| `GH_CHROME_PATH` | detected | Chrome binary used for application forms and resume PDFs |
| `GH_APPLY_HEADLESS` | empty | Set to `1` to hide the application browser. Workday usually needs it visible |
| `GH_BROWSER_DATA_DIR` | user config | Persistent ATS browser profiles |
| `GH_NODE_PATH` | `node` | Node binary for the resume renderer |
| `GH_RESUME_CLI` | `tools/resume` | `resume-cli` entry point |
| `GH_RESUME_THEME` | `even` | `resume-cli` PDF theme |
| `GH_RESUME_FILE` | data dir | Readable copy of the generated application PDF |

`GH_USERNAME` and `GH_PASSWORD` enable the browser login gate. `GH_MCP_TOKEN`
separately protects the MCP endpoint. If those variables are empty, run the app
on a trusted machine and network, or put it behind your own proxy. The apply
feature can submit real applications and use browser sessions, so do not expose
the app to an untrusted network.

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

A plugin returns postings with a durable `ExternalID`, a URL, a heading, the full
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
company manually when a posting is worth tracking.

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

- The SQLite database holds sources, postings, companies, settings, the resume
  copy, and ratings.
- Company notes, recruiter contacts and notes, and the company applied date stay
  local. Recruiter interactions are stored locally and are sent to OpenRouter
  only when you refresh that recruiter's brief.
- Application records, the generated resume PDF, and ATS browser profiles stay
  local. The app stores no ATS passwords. Submission answers and saved interview
  question answers are sent to OpenRouter only when interview questions are
  generated for that application.
- The resume, matching notes, matching preferences, and post text are sent to
  OpenRouter for rating. Generating interview questions also sends the selected
  application dossier described above. Nothing from other applications is sent.
- The API key and the Reddit session are stored in SQLite. `OPENROUTER_API_KEY`
  takes precedence over the stored OpenRouter key.
- Plugin subprocesses receive a minimal environment. Server secrets such as
  `OPENROUTER_API_KEY` and `GH_MCP_TOKEN` are not passed to them.
- A client connected to `/mcp` with the bearer token can read postings, job
  descriptions, notes, meetings, recruiter contact details, recruiter
  interactions, recruiter briefs, and interview questions, can manage the
  matching notes, and can make the pipeline edits listed in the MCP section. It
  cannot read other settings, the resume, API keys, or stored employer form
  answers.
- The app does not delete old postings when a new HN thread appears. Everything
  stays available in the postings library.

## Development

```sh
make generate   # regenerate app_gothic.go and app_gothic.js
make build      # generate, build the app, build plugins
make dev        # build and run
make check      # generated views, fmt, build, vet, and all tests
make hooks      # install the tracked pre-push hook (runs make check)
make test       # root module and nested modules
make fmt
make vet
```

`GH_REQUIRE_UI_TESTS=1` makes missing Chrome fail the UI tests instead of
skipping them. CI sets it and runs `make check`.

The generated `app_gothic.go` and `app_gothic.js` files are committed. Edit
`app.go` and `components.go`, never the generated files.

Project layout:

```
app.go                   model, messages, update, View method
components.go            pure components
main.go                  wiring, plugins, server, procedures
internal/mcp             remote MCP server, bearer auth, tool handlers
internal/store           SQLite schema and queries
internal/pluginhost      loader, host-mediated HTTP, cooldown
internal/httpx           shared HTTP cooldown and rate-limit helpers
internal/ats             Ashby, Greenhouse, and Workday linked-job checks
internal/browser         Playwright session and application form discovery
internal/apply           application sessions, prefill, submit, and records
internal/resume          JSON Resume validation and PDF rendering
internal/openrouter      chat client, prompt, response parsing
internal/rating          background worker
internal/app             app service and view models
pluginapi                nested module: handshake, proto, gRPC wrapper
plugins/hn-whoishiring   bundled Hacker News source
plugins/reddit           bundled Reddit subreddit source
tools/resume             pinned resume-cli install for application PDFs
docs/                    architecture, companies, plugin authoring, and ADRs
GLOSSARY.md              domain vocabulary
```

## Limitations

- Single user. Browser login and MCP use separate shared secrets; there are no
  per-user accounts.
- Sync is manual unless `GH_SYNC_INTERVAL` is set. The interval is global, not
  per source, so a short interval rechecks every source.
- Plugins are trusted local executables. Only run plugins you built or reviewed.
- Companies come only from rated job postings. If ratings are not configured,
  the Companies tab stays empty until you add companies manually.
- The company applied date is normally manual. A successful in-app application
  sets it when it is empty; moving a posting to Applied by hand does not.
- There is no LinkedIn or TrueUp ingestion. See
  [Manual search workflows](#manual-search-workflows) for the by-hand process.
- Application automation drives Chrome on the machine running get hired. If you
  open the app from another Tailscale device, the browser window still opens on
  the host. Workday login and challenge screens need that visible window.
- ATS forms change. Greenhouse and Ashby are handled with their public forms;
  Workday uses a generic wizard walker. When an employer uses a control the
  automation does not recognize, finish that step in the browser and use Confirm
  submitted. Application answers and the generated PDF stay local.
- The resume PDF needs Node.js and `make resume-tools`. Ratings only need the
  JSON Resume, so the rest of the app works without Node.
- The board and postings library load into memory. Both are fine for the few
  hundred posts a monthly HN thread produces, not for a large continuous feed.
- The gothic client subset has some sharp edges with local slice copies and
  reassignments. The update code avoids them, and `docs/architecture.md`
  records the patterns that are safe.
