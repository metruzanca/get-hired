# AGENTS.md

## Rules

- Use conventional commits (`feat:`, `fix:`, `chore:`, ...) and commit in small, frequent increments.
- never leave uncommitted changes
- Always push committed work straight to `main`. Do not leave commits only local, and do not open PR branches for this repo. Check the current branch before committing; if it is not `main`, stop and ask before merging or pushing.
- Run `make check` before pushing. Install the tracked pre-push hook once with `make hooks`.
- This is personal software, not a product. Breaking changes are fine: always
  write the complete migration and delete the old shape. No compatibility
  shims, no deprecated columns, no legacy code paths, no tech debt carried
  forward for the sake of avoiding breakage.

## UI

- UI source is `app.go` and `components.go`. Run `make generate` after editing either; never edit `app_gothic.go` or `app_gothic.js` by hand.
- The main view in `app.go` is one very long line. Inspect it with `scripts/view-window.sh TEXT [BEFORE] [AFTER]` or bounded extraction, not whole-line grep.
- Read "Snapshots and the UI" in `docs/architecture.md` before changing Update or view code. It lists the gothic client-subset traps.

## Deployment

- Production runs on Railway from the `metruzanca/get-hired` GitHub repo. Push every change straight to `main` and Railway auto-deploys.
- Production SQLite data lives on the Railway volume mounted at `/data` (`/data/get-hired.db`). Do not delete or reset that volume.
- The local `data/get-hired.db` is the production database that was copied to the Railway volume. Keep it as the seed and do not delete or reset it.
- Never run destructive migrations or reset commands against production data.
- Health endpoint is `/healthz`. Check deploys with `railway logs` or the Railway dashboard.
- Production is protected by a login page at `/` using the Railway `GH_USERNAME` and `GH_PASSWORD` variables. Keep both set.
