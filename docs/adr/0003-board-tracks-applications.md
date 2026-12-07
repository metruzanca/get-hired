# The board tracks applications, not postings

The kanban used to show postings, with stage and priority stored on the posting
itself. A posting is an external artifact: it exists whether or not we pursue
it, and the same posting can be pursued more than once over time. Stage,
outcome, meetings, and notes describe our pursuit, not the posting. The board
now shows applications, and an application always links one posting. Auto-add
creates a `To apply` application instead of promoting a posting.

## Considered options

- **Keep postings on the board with stage on the posting.** Rejected: a second
  application to the same posting would overwrite the first one's history, and
  "not a job" rows shared a schema with pursued roles.
- **Create applications only when a submission is confirmed.** Rejected: the
  funnel needs a pre-submission stage, otherwise auto-add has nothing to add and
  planned applications have nowhere to sit.
- **A three-state poster triage (inbox, shortlisted, hidden).** Rejected:
  "shortlisted" duplicates "To apply application". Postings only need to be
  hidden.

## Consequences

- `priority`, `priority_locked`, and the posting stage are deleted, not
  deprecated. There is no fallback path that still reads them.
- An application is unique per posting only while it is open. Closed
  applications accumulate, so re-applying keeps its history.
- Companies no longer carry a manual applied date; it is derived from the
  earliest application, which removes the duplicate source of truth.
