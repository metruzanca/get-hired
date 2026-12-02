# Agent guide

get hired is a pluggable personal job board: gothic views, SQLite storage,
out-of-process source plugins, and OpenRouter ratings. Read
[`GLOSSARY.md`](GLOSSARY.md) before using a domain word in code, comments, docs,
or a commit message. Read [`README.md`](README.md) for the user guide,
[`docs/architecture.md`](docs/architecture.md) for the data flow, and
[`docs/plugins.md`](docs/plugins.md) before touching the plugin API.

## Commands

```sh
make generate   # regenerate app_gothic.go and app_gothic.js
make build      # generate, build the app, build the bundled plugin
make dev        # build and run
make test       # root module and both nested modules
make fmt
make vet
```

The app needs the latest gothic checkout at `../gothic` because `go.mod` has a
local replace. Do not switch it to a released tag without updating the generated
artifacts and testing the newer client subset.

## Rules

- Use Conventional Commits.
- Never use em dashes in prose. Use a comma, a colon, or rewrite the sentence.
- Use `templ` as the Markdown language identifier for `.gth` code.
- Edit `app.gth` and `components.gth`, never `app_gothic.go` or
  `app_gothic.js`. Commit the generated files with the source change.
- Run `make generate` after any `.gth` change, then `make build`.
- No authentication. The app is for a trusted machine and network.
- Do not log or render the OpenRouter key. The Settings view only reports
  whether a key is set.
- Keep plugin-specific parsing in the plugin. The core knows sources and leads,
  not Hacker News.
- Use the glossary terms. Add a new domain word to `GLOSSARY.md` in the same
  change that introduces it, not later.
- Companies are created from rated job postings only. Never create a company
  from the heuristic heading text.
- Match companies by normalized name or company alias. Never match on the
  display name alone.
- Sync and rating never reset company notes, a company applied date, or a
  company alias.
- A company survives when its last lead is deleted, unlinked, or moves to
  another company.
- A company merge moves leads, appends notes, keeps the earliest applied date,
  adds the old name as an alias, and removes the source company.
- Bump `pluginapi.APIVersion` and rebuild the bundled plugin when the wire
  contract changes.
- Schema changes need a new numbered migration in `internal/store/store.go`.
  Never edit the version 1 schema after a database exists.
- Sync never resets stage, priority, lock, or an existing rating.
- A lead that leaves the New stage (`lead`) is user-owned: active and locked.
- Tests use made-up people, companies, and keys. Do not commit a real resume.

## Gothic client subset traps

The generated client compiles a subset of Go. Two traps are recorded in
`docs/architecture.md` and the update code works around them:

- `c := col` emits a JavaScript reference, not a struct copy. Build a new
  composite literal before changing fields.
- Variables declared with `:=` become `const`. Do not reassign them, and do not
  append to a local slice. Write filtered data back into a model field.

Board columns render explicitly by index because pure components inside a keyed
loop can keep stale props. Cards and source rows use content-based keys so a
changed record gets a fresh node.

## Verification

Before handing off a change:

```sh
gofmt -w .
(cd pluginapi && gofmt -w . && go test ./...)
(cd plugins/hn-whoishiring && gofmt -w . && go test ./...)
go test ./...
go vet ./...
make build
```

Then run the app with a temporary database and exercise a sync:

```sh
GH_DB=/tmp/get-hired-check.db GH_ADDR=127.0.0.1:8091 ./get-hired
curl -sS -X POST http://127.0.0.1:8091/_gothic/rpc/SyncAll \
  -H 'Content-Type: application/json' -d '{"args":[]}'
```

Do not point tests at a production database.
