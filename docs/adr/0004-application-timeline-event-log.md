# The application timeline is an event log plus meetings

An application page shows a full timeline. The timeline reads from two places:
`application_events` holds created, stage changes, notes, submissions, and
outcome changes, each with `occurred_at`; `application_meetings` holds
interviews as structured rows. The two are merged in time order when rendered.

## Considered options

- **Derive the timeline from timestamps.** Rejected: it has no history for
  edits, no ordering between events that share a timestamp, and no way to
  record a note at all without a table.
- **Store meetings as rows in the event log.** Rejected: meetings have their own
  lifecycle (scheduled, done, cancelled), are rescheduled, and hold fields the
  log would flatten. A structured table keeps upcoming meetings queryable.
- **A single editable notes blob.** Rejected: notes are written at moments in
  time and belong in order with the rest of the timeline.

## Consequences

- Every stage transition writes an event, whether it came from a drag,
  submission, or a scheduled meeting. There is no path that changes a stage
  without leaving a trace.
- Rescheduling a meeting does not create a new event. The meeting row shows its
  current time. History of edits is deliberately not kept.
- Deleting an application cascades to its events, meetings, and submissions.
