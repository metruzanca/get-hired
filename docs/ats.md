# Linked jobs and applications

A lead is one post from a source. The job itself often lives on an applicant
tracking system (ATS). get hired reads that linked job, keeps its verified
details, and can drive the application form.

Supported ATSs:

| ATS | Verification | Form |
| --- | --- | --- |
| Ashby | Public job board API, cached per board; the job page's embedded data is the fallback for unlisted links | Public application page |
| Greenhouse | Public job board API; embedded `gh_jid` links resolve their board token from the page | Public embed application form |
| Workday | Public `wday/cxs` detail endpoint | Generic wizard walker with a persistent login |

## Status

Each lead has one linked-job status:

- `open`: the provider returned a live posting.
- `closed`: the provider returned 404 for the posting.
- `error`: the check could not complete. The resolved provider and job identity
  are kept so a later re-check can finish.
- `none`: no supported ATS link was found.
- `checking`: a check is in flight. A restart turns this back into `error`.

A closed job is shown with a warning chip. It is not moved to the Closed stage
automatically, because the user owns stage and priority changes.

## Re-checks

New leads are checked in the background after sync. Results are reused for
`GH_ATS_RECHECK` (24 hours by default). Failed checks retry after
`GH_ATS_RETRY` (one hour by default). Use the Sources page button or the lead
drawer action to force a check.

Ashby board responses are cached in memory for ten minutes so checking many
leads from the same board does not refetch the full board. All public requests
go through a shared rate-limited client with per-host pacing and cooldown.

## Applying

The Apply action is available when the linked job has an application URL. The
app opens Chrome, fills the fields it can derive from the master resume, and
attaches the generated resume PDF. Employer-specific questions are shown in the
lead drawer. You can also answer them in the browser.

The flow always stops for a review and submit step. It never submits silently.
A confirmed submission records the answers, moves the lead to Applied, and sets
the company applied date if it is empty.

### Greenhouse

The app uses the public embed URL
`https://boards.greenhouse.io/embed/job_app?for={board}&token={job}`. The
public job API supplies the question schema, and the form field IDs match the
API names (`first_name`, `email`, `question_123`). The submission endpoint
requires the employer's API key, so submission goes through the public form.

### Ashby

The app uses the `applyUrl` returned by the public job board API. Ashby's form
uses `_systemfield_*` fields for standard values and UUID field IDs for custom
questions. The form is reactive, so filling uses real input events.

### Workday

Workday requires an account per tenant. The browser profile under
`GH_BROWSER_DATA_DIR` keeps the session. Sign in or create the account in the
visible browser, then click Check again. The app clicks Apply Manually when the
choice is present and walks each wizard page. Workday uses custom comboboxes
and disclosure pages, so a tenant can need a manual step. Finish it in the
browser and click Confirm submitted; the application is still recorded.

## Files and privacy

- The generated resume PDF is stored in `application_files` in SQLite and
  copied to a readable path (`GH_RESUME_FILE`, default
  `~/.local/share/get-hired/resume.pdf`) so a manual upload is possible.
- Reusable answers are stored in `application_answers`, keyed by the normalized
  question text.
- Browser profiles are stored under the user config directory in
  `get-hired/browser` with owner-only permissions.
- No ATS passwords are stored. Session cookies live in the browser profile.
- Application data is never sent to OpenRouter.
- The app has no authentication. The apply feature can submit real
  applications, so bind it to a trusted network or protect it with a proxy.

## Troubleshooting

- `resume-cli` missing: run `make resume-tools`, or set `GH_RESUME_CLI` and
  `GH_NODE_PATH`.
- Chrome not found: set `GH_CHROME_PATH`.
- A form needs a visible window: unset `GH_APPLY_HEADLESS`.
- Workday session expired: sign in in the browser window and click Check again.
- A check keeps failing: open the application link manually, then use Re-check
  link. The error is shown in the drawer.
