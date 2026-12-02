# Architecture

get hired is a single-user Go app. The HTTP layer is a gothic app, storage is
SQLite, source plugins run out of process, and ratings run in a background
worker.

```
browser
  |  gothic RPC and server-rendered views
  v
internal/app  ----------------> internal/store (SQLite)
  |                                  ^
  |                                  |
  v                                  |
internal/pluginhost ---> pluginapi ---+--- plugins (HN and future sources)
  |
  v
internal/rating ---> internal/openrouter ---> OpenRouter
```

## Layers

| Package | Responsibility |
| --- | --- |
| `main` | Config, server, procedure adapters, plugin lifecycle |
| `app.gth`, `components.gth` | Model, messages, update, views |
| `internal/app` | Sync, settings, snapshots, view models |
| `internal/store` | Schema, queries, migrations, rating state |
| `internal/pluginhost` | Plugin scan, go-plugin client, HTTP broker, cooldown |
| `pluginapi` | Handshake, gRPC wrapper, shared wire types |
| `plugins/hn-whoishiring` | Hacker News profile and thread parser |
| `internal/rating` | Background claim, rate, save loop |
| `internal/openrouter` | Chat request, schema, response parsing |
| `internal/resume` | JSON Resume validation and summary |

## Schema

`sources` holds one configured plugin URL:

- `plugin`, `url`, `label`, `enabled`
- `last_synced_at`, `last_title`, `last_error`

`leads` holds one post:

- Source identity: `source_id`, `external_id`, unique together
- Raw post: `url`, `title`, `body`, `author`, `posted_at`, `links`
- Display extraction: `company`, `role`, `location`, `workplace`, `salary`,
  `tech_stack`
- Workflow: `stage`, `priority`, `priority_locked`
- Rating: `rating_status`, `rating_attempts`, `rating_error`, `score`,
  `rating_summary`, `is_job_posting`, `rating_json`, `rating_raw`,
  `rating_model`, `rated_at`, `prompt_tokens`, `completion_tokens`, `cost_usd`

`settings` holds key/value pairs: OpenRouter key and model, match threshold,
auto-promote, resume JSON, matching preferences, and the last worker error.

Migrations run from `PRAGMA user_version`. Version 1 is the initial schema.
When the schema changes, add a new numbered migration. Never edit the version 1
statements after a database exists.

## Ingest

`app.SyncSource` loads the source, finds its plugin, and asks the plugin for
leads through `pluginhost.Client.Fetch`. The host loops plugin pages up to
`maxPages` and deduplicates by `ExternalID`.

`store.UpsertLeads` runs in one transaction:

- Existing rows update `url`, `title`, `body`, `author`, `posted_at`, `links`,
  and `updated_at`.
- New rows insert with `stage=lead`, `priority=backlog`, and
  `rating_status=pending`.
- Stage, priority, lock, and an existing rating are never reset by a sync.

Each new lead is heuristic-split into company and role from the heading shape
`Company | Role | ...`. The rating call may replace those fields with better
extracted values.

## Stages and priorities

Board stages:

1. `lead` (New)
2. `shortlist`
3. `applied`
4. `interviewing`
5. `offer`
6. `closed`

Priority is separate from stage:

- `backlog`: not on the board.
- `active`: on the board, grouped by stage.

New leads start in the backlog. After a successful rating:

- A job posting at or above the threshold becomes active when it is still in
  the New stage (`lead`) and the user has not locked it.
- A non-job or below-threshold lead stays or returns to the backlog under the
  same conditions.

Moving a lead to any stage other than New (`lead`) sets `priority=active` and
`priority_locked=1`. The user is pursuing it, so later ratings cannot demote it.
Promote and demote actions from the UI also lock the priority.

## Rating worker

`rating.Worker` starts `GH_RATING_CONCURRENCY` goroutines. Each loop:

1. Loads the current settings and checks for a key and resume.
2. Claims one pending lead with an atomic update to `rating_status=running`.
3. Calls `openrouter.Client.Rate` with the resume, preferences, and lead.
4. Stores the result with `store.CompleteRating`, which also applies the
   promotion rule.
5. Repeats until no pending lead remains.

Rate limits reset the lead to pending, set a shared pause window, and surface
the reason in Settings. Other 4xx errors stop the worker until settings change
or a new sync wakes it. Per-lead failures mark only that lead as failed.

The first model call allows 4096 output tokens. If the response has no content
or the JSON is truncated, the client retries once with 8192 tokens and reasoning
disabled. Reasoning models can otherwise spend the entire budget before writing
any JSON. The raw response of a failure is stored on the lead and shown in the
drawer, so a provider or prompt problem is visible without reading logs.

`Wake` clears a fatal or paused state. The store resets rows left `running` by a
crash on startup.

## Snapshots and the UI

`app.Snapshot` returns everything one page needs: board columns, backlog cards,
stats, sources, plugins, and a settings view that never contains the raw key.
The gothic `App` view is server rendered from `NewModel` and updated over RPC.

The UI intentionally avoids two gothic client-subset traps:

- **Local struct copies are references.** `c := col` does not clone the struct
  in generated JavaScript. Filtering builds a new `app.Column` literal instead
  of mutating a copied column, otherwise it would clear the source list.
- **Locals are declared as `const`.** A variable assigned with `:=` must not be
  reassigned later, and `append` targets a model field rather than a local
  slice. Filtering writes filtered columns back into `Model.Board`.

Board columns render explicitly (`model.Board[0]` through `model.Board[5]`)
instead of through a loop. A pure component inside a keyed loop captures its
props in the render closure, so reused nodes can keep stale text. Content-keyed
cards and rows (`LeadCard.Key`, `SourceRow.Key`) force a fresh node when a
record changes.

## Plugin host

`pluginhost.Registry` scans `GH_PLUGINS_DIR` for executables. Each executable
is started with go-plugin, dispensed as a `Leads` service, and checked against
`pluginapi.APIVersion`. A broken plugin is logged and listed in the Sources
page; it never prevents startup.

Every plugin gets one `Host` service over the gRPC broker. The host owns the
HTTP client, user agent, timeout, 16 MiB response cap, rate-limit detection,
and per-host cooldown. Plugins cannot override the user agent.

See [plugins.md](plugins.md) for the full protocol.
