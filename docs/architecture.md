# Architecture

get hired is a single-user Go app. The HTTP layer is a gothic app, storage is
SQLite, source plugins run out of process, and ratings run in a background
worker.

```
browser                         MCP client
  |  gothic RPC and views          |  bearer auth, /mcp
  v                                v
internal/app  <------------------- internal/mcp
  |                                  |
  v                                  |
internal/store (SQLite) <------------+
  ^
  |
internal/pluginhost ---> pluginapi ---+--- plugins (HN and future sources)
  |
  v
internal/rating ---> internal/openrouter ---> OpenRouter
```

The MCP server is a stateless Streamable HTTP endpoint in the same process.
It reads through store queries and uses the same app methods for writes, so
application events and stage rules match the UI. It never exposes settings,
secrets, or browser actions.

## Layers

| Package | Responsibility |
| --- | --- |
| `main` | Config, server, procedure adapters, plugin lifecycle |
| `app.gth`, `components.gth` | Model, messages, update, views |
| `internal/app` | Sync, settings, snapshots, view models |
| `internal/mcp` | Remote MCP endpoint, bearer auth, read and pipeline tools |
| `internal/store` | Schema, queries, migrations, rating, company, recruiter, ATS, and application state |
| `internal/pluginhost` | Plugin scan, go-plugin client, HTTP broker, cooldown |
| `internal/httpx` | Shared HTTP cooldown and rate-limit detection |
| `internal/ats` | Ashby, Greenhouse, and Workday link detection and checks |
| `internal/browser` | Playwright session, form discovery, and field filling |
| `internal/apply` | Application sessions, prefill, submit, and records |
| `pluginapi` | Handshake, gRPC wrapper, shared wire types |
| `plugins/hn-whoishiring` | Hacker News profile and thread parser |
| `plugins/reddit` | Reddit subreddit listing parser |
| `internal/rating` | Background claim, rate, save loop |
| `internal/brief` | Background recruiter brief refresh worker |
| `internal/openrouter` | Chat request, schema, response parsing |
| `internal/resume` | JSON Resume validation, summary, and PDF rendering |

## Schema

`sources` holds one plugin-declared URL, plus the built-in disabled Manual
source:

- `plugin`, `url`, `label`, `enabled`
- `last_synced_at`, `last_title`, `last_error`

The Manual source uses `plugin='manual'`, `url='manual://postings'`, and
`enabled=0`. It is created on startup, appears on the Sources page, and is
skipped by sync because it is disabled.

`postings` holds one post:

- Source identity: `source_id`, `external_id`, unique together
- Raw post: `url`, `title`, `body`, `author`, `posted_at`, `links`
- Display extraction: `company`, `role`, `location`, `workplace`, `salary`,
  `tech_stack`
- Ownership: `title_placeholder`, `manual_fields`
- Visibility: `hidden`
- Attribution: `recruiter_id`
- Rating: `rating_status`, `rating_attempts`, `rating_error`, `score`,
  `rating_summary`, `is_job_posting`, `rating_json`, `rating_raw`,
  `rating_model`, `rated_at`, `prompt_tokens`, `completion_tokens`, `cost_usd`
- Linked job: `ats_provider`, `ats_job_id`, `ats_url`, `ats_apply_url`,
  `ats_status`, `ats_title`, `ats_company`, `ats_location`, `ats_workplace`,
  `ats_salary`, `ats_description`, `ats_error`, `ats_checked_at`,
  `ats_details_json`

`companies` holds one tracked company:

- Identity: `name`, `normalized_name`, unique together
- Profile: `website`, `notes`
- Timestamps

The company applied date is derived from the earliest application, not stored.

`company_aliases` maps alternative names to a company. `normalized_alias` is
unique. `postings.company_id` links a rated job posting to a company. A manual posting
with a company creates or links that company immediately.

`recruiters` holds one person or agency in the hiring relationship:

- Identity: `name`, `normalized_name`, `normalized_agency`, `agency`, unique
  together on the two normalized values
- Contact: `email`, `phone`, `url`, `notes`
- Timestamps

`postings.recruiter_id` is nullable and uses `ON DELETE SET NULL`. One posting has at
most one recruiter. Deleting a recruiter never deletes a posting, but it
cascades to the recruiter's interactions and brief.

`recruiter_interactions` holds one dated email, message, call, meeting, or other
exchange with a recruiter: kind, direction, occurred time, optional subject,
untouched content, separate notes, and timestamps. Editing or deleting an
interaction marks the recruiter brief stale.

`recruiter_briefs` holds one AI-maintained brief per recruiter: structured cited
facts, status, stale flag, error, model, and timestamps. A refresh rebuilds the
brief from all of that recruiter's interactions only. Failed refreshes keep the
previous facts.

`settings` holds key/value pairs: OpenRouter key and model, match threshold,
auto-add, resume JSON, matching notes, matching preferences, the last worker
error, and per-plugin values under `plugin:<plugin>:<key>`. The Reddit session uses
`plugin:reddit:session` and reaches the plugin through `Host.Setting`.

Applications live in four tables:

- `applications`: one pursuit of a posting, with `stage`, `outcome`,
  `applied_at`, and timestamps. A partial unique index allows one open
  application per posting (`stage <> 'closed'`).
- `application_events`: the timeline spine. Kinds are `created`,
  `stage_changed`, `note`, `submission`, and `outcome`. Notes are events with a
  body and an `edited_at`.
- `application_meetings`: scheduled conversations with kind, start, duration,
  attendees, location, link, notes, and status.
- `submissions`: one browser submission attempt per application, with
  provider, status, answers, confirmation, and timestamps.
- `interview_question_runs`: queued, running, done, and error generation runs
  with trigger, model, captured context version, token cost, error, and
  timestamps.
- `interview_questions`: one application's questions with wording, rationale,
  audience, meeting kinds, origin, status, saved answer, supersede reason, and
  timestamps. Questions are created by runs and are never deleted by them.

`applications.question_context_version` increments when application context
changes. A run captures the version when claimed. The question set is stale
when a successful run's version is behind the application's current version.
Automatic triggers also ensure one queued run exists, so rapid changes coalesce
into a single follow-up.

Reusable application state lives in two more tables:

- `application_files`: cached artifacts such as the generated resume PDF,
  keyed by kind.
- `application_answers`: reusable answers keyed by normalized question text.

Migrations run from `PRAGMA user_version`. Version 1 is the initial schema.
Version 2 adds companies and company aliases. Version 3 adds linked-job
columns. Version 4 adds application files, answers, and browser attempt records.
Version 5 adds recruiters and `postings.recruiter_id`. Version 6 renames
`leads` to `postings`. Version 7 adds applications, events, meetings, and
submissions, backfills pursued postings into applications, and removes the
posting stage, priority, and manual company applied date. Version 8 adds
posting edit ownership fields. Version 9 adds recruiter interactions and
recruiter briefs. Version 10 adds interview question runs, interview questions,
and the question context version. When the schema
changes, add a new numbered migration. Never edit an earlier version after a
database exists.

## Ingest

`app.SyncSource` loads the source, finds its plugin, and asks the plugin for
postings through `pluginhost.Client.Fetch`. The host loops plugin pages up to
`maxPages` and deduplicates by `ExternalID`.

`store.UpsertPostings` runs in one transaction:

- Existing rows update `url`, `title`, `body`, `author`, `posted_at`, `links`,
  and `updated_at`.
- New rows insert with `hidden=0` and `rating_status=pending`.
- Hidden state and an existing rating are never reset by a sync.

Each new posting is heuristic-split into company and role from the heading shape
`Company | Role | ...`. That split is display text only. It never creates a
company. The rating call may replace the company and role with better extracted
values.

`app.SyncAll` syncs every enabled source. `app.SyncDue(interval)` syncs only
sources whose `last_synced_at` is older than the interval. `main` starts a
goroutine when `GH_SYNC_INTERVAL` is set: it runs one due pass on startup, then
repeats on a ticker. Both paths take `syncMu`, so a manual sync and an automatic
sync never overlap.

## Companies

A company is a normalized employer that groups postings from every source. It is
created from a rating, not from a source heading.

When `store.CompleteRating` receives a job posting with an extracted company, it
normalizes the name and looks it up by `companies.normalized_name` or
`company_aliases.normalized_alias` inside the same transaction. A match links
the posting to that company. No match creates a company. A rating that marks the
post as not a job unlinks the posting and leaves the company record alone.

Normalization lowercases the name, turns `&` into `and`, removes punctuation,
collapses whitespace, and strips trailing legal suffixes such as `Inc`, `LLC`,
`Ltd`, `Corp`, and `GmbH`. `Acme, Inc.` and `Acme` are one company. `Acme Labs`
remains separate.

Existing rated job postings are backfilled once after the version 2 migration.
Unrated postings are linked when their rating finishes.

The company applied date is derived from the earliest application. A company
remains after its last posting is deleted or unlinked, so notes survive.

A company merge occurs when a rename resolves to an existing company name or
alias. Postings move to the surviving company, notes append, the surviving website is
kept when present, the old name and aliases become aliases, and the source
company is removed.

## Linked jobs

`internal/ats` scans a posting's links before its own URL. A direct Ashby,
Greenhouse, or Workday URL is used as-is. A Greenhouse `gh_jid` link on a
company domain is resolved to its board token by reading the page. Custom
career domains are resolved by looking for the provider's embed signatures.

`ats.Checker` fetches public job data:

- Greenhouse: `boards-api.greenhouse.io/v1/boards/{token}/jobs/{id}`.
- Ashby: `api.ashbyhq.com/posting-api/job-board/{board}`, cached per board for
  ten minutes, with the job page's `__appData` as the unlisted-job fallback.
- Workday: `{host}/wday/cxs/{tenant}/{site}{externalPath}`.

A 404 becomes `closed`. Network, rate-limit, and parse failures become `error`
with the resolved provider and job identity preserved. The `ats.Worker` claims
one posting at a time, checks it, and stores the normalized posting in the
`postings.ats_*` columns. Rechecks happen after `GH_ATS_RECHECK`, failed checks
after `GH_ATS_RETRY`, and postings with no supported link are parked under
`none`. A sync that changes a posting's links resets its ATS columns so the new
link is checked.

The view layer prefers verified ATS values over rating-extracted values for
company, role, location, workplace, and salary. The rating prompt also includes
the verified description. Closed jobs are flagged, never moved automatically.

## Applications

`internal/apply.Manager` owns interactive sessions. It is intentionally
serialized because a person answers one application at a time.

1. `Start` resolves the provider, renders the application PDF, launches Chrome
   with a persistent profile, opens the application page, and discovers form
   fields with `internal/browser`.
2. Known fields are filled from `resume.ProfileFromJSON` and remembered answers.
   The resume PDF is attached to the file input whose label names a resume.
3. The remaining fields are returned to the gothic drawer. `Answer` writes the
   user's answers back into the page, saves them for future applications, and
   discovers the next page when a wizard advances.
4. `Submit` clicks the primary submit or continue button. Continue buttons walk
   the wizard. Submit buttons wait for a confirmation phrase. If the page needs
   manual attention, the session enters review and the user can confirm.
5. A confirmed submission writes a `submissions` row, moves the application to
   Applied, stamps `applied_at`, and writes a submission event.

Greenhouse uses its embed application URL so the form is not hidden behind a
job-page Apply button. Ashby uses its application URL. Workday uses `/apply`,
clicks Apply Manually when needed, and parks on login pages so the user can sign
in. No passwords are stored: the persistent browser profile keeps session
cookies, and the login screen is shown again when the session expires.

## Manual postings and recruiters

`app.PastePosting` is the primary manual creation flow. It checks that an
OpenRouter key and master resume are set, hashes the trimmed paste for an
external ID, and inserts a manual posting with the pasted text as its body, no
extracted fields, a random temporary title, and `title_placeholder=1`. It wakes
the rating worker. The same text pasted again returns the existing posting.

The rating call extracts company, role, location, workplace, salary, and URL.
`store.CompleteRating` fills only fields not listed in `manual_fields`. For a
job posting with a placeholder title, it sets the title to `Company - Role`, or
`Role` when the company is empty, then clears `title_placeholder`. A non-job
keeps the placeholder and does not fill fields. The rating prompt omits a
placeholder title so the model does not copy it as the role.

`store.UpdatePosting` edits a posting in place and records every changed field
in `manual_fields`. Changing the title also clears `title_placeholder`. A blank
company clears the company link. A changed URL discards the `ats_*` columns so
the linked-job checker runs again. Any content change resets `rating_status` to
pending, so the rating worker refreshes the score without overwriting user-owned
fields. `app.UpdatePosting` wakes the workers.

`store.CreateManualPosting` is the manual posting insert. A manual
posting with a company creates or links that company in the same transaction. If
the posting has a URL, the ATS worker checks it like any other linked job.

`recruiters` is a separate entity from companies. Each posting can point at one
recruiter. `CreateRecruiter` matches on normalized name and agency and returns
the existing record when the pair is already present. Renaming into an existing
pair is rejected; there is no merge or alias system. `DeleteRecruiter` relies on
`ON DELETE SET NULL`, so the postings survive with no recruiter.

The Recruiters tab lists recruiters with posting and open counts, searches contact
details and notes, and opens a drawer with editable contact fields and the
recruiter's posting history. Posting cards show a recruiter chip, and the posting
page can assign or clear a recruiter.

## Applications and stages

The board shows applications. Application stages, in kanban order:

1. `to_apply`
2. `applied`
3. `interviewing`
4. `offer`
5. `closed`

A closed application may carry an outcome: `rejected`, `withdrew`, `ghosted`,
or `accepted`. Moving out of Closed clears the outcome.

Auto-add runs inside `store.CompleteRating`. When the rating is a job posting at
or above the threshold, the posting is not hidden, and the posting has no open
application, it inserts a To apply application and a `created` event in the same
transaction. Below the threshold, or when an application exists, nothing
changes. Auto-add never deletes an application.

Stage changes are user drags or recorded events. Submitting the browser form
moves To apply to Applied. Scheduling a meeting on an Applied application moves
it to Interviewing. Every move writes a `stage_changed` event with the old and
new stage. There is no priority or priority lock anymore.

The application page reads `application_events` and `application_meetings`,
merges them by time, and renders the timeline newest first. Notes are events and
can be edited or deleted. Meetings are structured rows and can be rescheduled,
marked done, or cancelled; rescheduling does not create an event.

## Interview questions

`internal/questions.Worker` drains queued question runs. Each application owns
one reusable question set. Questions have statuses `planned`, `asked`,
`dismissed`, and `superseded`; generating also never deletes history.

Store mutations bump the application's question context version. Submission,
new note, meeting add or content change, a completed meeting with notes, a
material posting edit, or a changed verified ATS description also ensure a
queued automatic run unless the application is closed. Stage moves,
cancellations, note edits, answer edits, and similar changes only bump the
version so the UI shows the set as stale. Manual generation queues the same
kind of run with trigger `manual`.

Claiming captures the current context version. The worker loads the dossier:
posting and verified role data, rating, timeline, meetings, submission answers,
company and recruiter context, plus the application's existing questions and
answers. Settings supply the resume, matching notes, preferences, and OpenRouter
configuration. The model returns up to five new questions and optional
supersedes. Response parsing validates audiences and meeting kinds; the store
rejects duplicate wording, protects every non-planned question from superseding,
and commits new questions, supersedes, usage, and run completion in one
transaction. A failed run records its error and leaves questions untouched.

The application page renders the full set with edit, ask with answer, dismiss,
and restore actions. Planned questions carry meeting-kind tags, and the upcoming
meeting card filters those tags by the meeting kind. A question is not owned by
one meeting. MCP exposes the same read and write actions.

## Rating worker

`rating.Worker` starts `GH_RATING_CONCURRENCY` goroutines. Each loop:

1. Loads the current settings and checks for a key and resume.
2. Claims one pending posting with an atomic update to `rating_status=running`.
3. Calls `openrouter.Client.Rate` with the resume, preferences, and posting.
4. Stores the result with `store.CompleteRating`, which links the company and
   creates a To apply application when the score clears the threshold.
5. Repeats until no pending posting remains.

Rate limits reset the posting to pending, set a shared pause window, and surface
the reason in Settings. Other 4xx errors stop the worker until settings change
or a new sync wakes it. Per-posting failures mark only that posting as failed.

The first model call allows 4096 output tokens. If the response has no content
or the JSON is truncated, the client retries once with 8192 tokens and reasoning
disabled. Reasoning models can otherwise spend the entire budget before writing
any JSON. The raw response of a failure is stored on the posting and shown on the
posting page, so a provider or prompt problem is visible without reading logs.

`Wake` clears a fatal or paused state. The store resets rows left `running` by a
crash on startup.

## Snapshots and the UI

`app.Snapshot` returns everything one page needs: board columns, posting cards,
companies, stats, sources, plugins, and a settings view that never contains the
raw key.
The gothic `App` view is server rendered from `NewModel` and updated over RPC.

The UI intentionally avoids these gothic client-subset traps:

- **Local struct copies are references.** `c := col` does not clone the struct
  in generated JavaScript. Filtering builds a new `app.Column` literal instead
  of mutating a copied column, otherwise it would clear the source list.
- **Locals are declared as `const`.** A variable assigned with `:=` must not be
  reassigned later, and `append` targets a model field rather than a local
  slice. Filtering writes filtered columns back into `Model.Board`.
- **Client code only sees the transpiled subset.** Go helpers, formatting
  functions, `time.Now`, `strconv`, and package helpers called from views or
  `Update` are emitted as raw JavaScript identifiers. Compute display strings
  and parsed values in app view models or RPC procedures instead. For example,
  precompute `NowInput`, labels, and links in `app.Snapshot` or a view model.
- **Unique error names in multi-call closures.** Each `if err := ...` can emit
  a block-scoped `let err`. A closure making multiple RPC calls must use
  distinct names such as `saveErr`, `updateErr`, and `getErr`.

Board columns render explicitly (`model.Board[0]` through `model.Board[4]`)
instead of through a loop. The postings list uses content-keyed rows. A pure component inside a keyed loop captures its
props in the render closure, so reused nodes can keep stale text. Content-keyed
cards, company rows, and source rows (`PostingCard.Key`, `CompanyRow.Key`,
`SourceRow.Key`) force a fresh node when a record changes.

`scripts/check-generated-views.sh` verifies that generated artifacts are up to
date, checks JavaScript syntax, and rejects leaked Go package expressions in
`app_gothic.js`. `make check` runs it with the build, vet, and tests.

## Plugin host

`pluginhost.Registry` scans `GH_PLUGINS_DIR` for executables. Each executable
is started with go-plugin, dispensed as a `Leads` service, and checked against
`pluginapi.APIVersion`. The wire type keeps the `Lead` name; the domain entity
is a Posting. A broken plugin is logged and listed in the Sources
page; it never prevents startup.

Every plugin gets one `Host` service over the gRPC broker. The host owns the
HTTP client, user agent, timeout, 16 MiB response cap, rate-limit detection,
and per-host cooldown. Plugins cannot override the user agent.

See [plugins.md](plugins.md) for the full protocol.
