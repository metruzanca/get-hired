# get hired

get hired is a single-user job search funnel. Source plugins ingest postings, an
AI rating compares each posting with the master resume, and qualifying postings
become applications the board tracks from planning to outcome.

## Postings and sources

**Posting**:
A job opportunity captured from one source post, with its company, job
description, and AI rating.
_Avoid_: job, card, item, lead

**Source**:
A URL declared by a plugin that postings are ingested from.
_Avoid_: feed, subscription, site

**Plugin**:
An out-of-process executable that turns a source into postings.
_Avoid_: provider, integration, connector

**External ID**:
The plugin's durable identity for a posting within a source.
_Avoid_: GUID, key, slug

**Sync**:
The act of fetching a source's current postings and updating the stored copies.
_Avoid_: fetch, poll, refresh

**Hidden posting**:
A posting the user removed from the postings library. Hidden postings are not
auto-added and stay hidden until unhidden.
_Avoid_: archived, dismissed, deleted

**Manual posting**:
A posting entered by hand rather than ingested from a plugin, usually by
pasting job text for AI to extract.
_Avoid_: Custom posting, manual lead

**Paste job**:
The primary manual creation flow. Pasted job text becomes a posting with a
temporary title and a pending rating, which fills the fields and names the
posting.
_Avoid_: New posting, quick add, import job

**Manual source**:
The disabled source row that groups hand-entered postings and exposes the New
posting action on the Sources page.
_Avoid_: Manual plugin, local source

**Recruiter**:
A person or agency in the hiring relationship. Recruiters are tracked separately
from companies, can be linked to many postings, and own correspondence history.
_Avoid_: Referrer, agency contact

**Recruiter interaction**:
One dated email, LinkedIn message, call, meeting, or other exchange with a
recruiter. It stores kind, direction, occurred time, optional subject, untouched
pasted content, and separate notes.
_Avoid_: Recruiter note, email parser, paste flow

**Recruiter brief**:
The AI-maintained, cited summary of one recruiter's interactions. It is derived
data, separate from user-owned contact fields and recruiter notes, and is
rebuilt manually from all interactions for that recruiter.
_Avoid_: Recruiter profile, AI notes

**Unknown company**:
A posting whose employer is not named, common in recruiter outreach. The company
stays empty and is shown as unknown until a rating or an edit fills it in.
_Avoid_: Confidential company, missing company

## Linked jobs and posting checks

**ATS**:
The applicant tracking system that hosts a job and its application form, here
Ashby, Greenhouse, or Workday.
_Avoid_: Job site, careers page

**Linked job**:
The ATS posting found through a posting's links.
_Avoid_: External job, destination

**Posting check**:
The background fetch that records whether a linked job is open, closed, or
unverifiable, and stores its verified details.
_Avoid_: Link check, scrape

**Verified posting**:
The title, company, location, workplace, salary, and description returned by
the ATS, as opposed to values extracted by a rating.
_Avoid_: Enriched posting, scraped job

## Applications

**Application**:
One pursuit of a posting, tracked from planning to its outcome. It carries the
stage, outcome, timeline, and meetings.
_Avoid_: Pursuit, record, attempt

**Application stage**:
An application's position in the funnel: To apply, Applied, Interviewing, Offer,
or Closed.
_Avoid_: column, status, phase

**To apply**:
The stage for an application that has not been submitted. Auto-add creates
applications here.
_Avoid_: New, Shortlist, Planned

**Applied**:
The stage for an application with a submitted application.
_Avoid_: Sent

**Interviewing**:
The stage for an application in an interview process.
_Avoid_: Interview

**Offer**:
The stage for an application with a pending offer.
_Avoid_: Offered

**Closed**:
The terminal stage for an application the user is no longer pursuing, whatever
the reason.
_Avoid_: Rejected, Archived, Done

**Open application**:
An application in the Applied, Interviewing, or Offer stage. A To apply
application is planned, not open.
_Avoid_: Active application, open lead

**Outcome**:
Why a closed application ended: rejected, withdrew, ghosted, or accepted. It
stays empty until the user sets it.
_Avoid_: Result, reason, disposition

**Application session**:
One interactive attempt to fill and submit an application in the browser.
_Avoid_: Apply flow, wizard

**Submission**:
The stored result of one application session, including the submitted answers
and confirmation.
_Avoid_: Application record, apply log

**Prefill**:
Filling a form field from the master resume or a remembered answer before the
user sees it.
_Avoid_: Autofill, populate

**Additional question**:
An employer-specific field that could not be prefilled and is shown to the user.
_Avoid_: Custom field, extra question

**Application event**:
A recorded moment in an application's history: created, stage change, note,
submission, or outcome change.
_Avoid_: Log entry, activity

**Note**:
A timestamped free-text entry in an application's timeline.
_Avoid_: Comment, journal entry

**Timeline**:
The merged, time-ordered view of an application's events and meetings.
_Avoid_: History, activity feed

**Meeting**:
A scheduled conversation with the employer, with a kind, start, duration,
attendees, location or link, notes, and a status. Scheduling a meeting on an
Applied application moves it to Interviewing.
_Avoid_: Interview slot, event, calendar entry

## Companies

**Interview question**:
A question the user can ask a recruiter or interviewer about one application.
It has suggested audience and conversation kinds, a short rationale and origin,
a status of planned, asked, dismissed, or superseded, and an optional saved
answer.
_Avoid_: Additional question, question list, talking point

**Interview question run**:
One background attempt to add interview questions to an application, and
possibly supersede unasked ones, from the application's current context.
_Avoid_: Question batch, generation job

**Company**:
A normalized employer that groups postings from every source. It carries
aliases, a website, and notes.
_Avoid_: Employer, organization, account

**Company alias**:
An alternate company name that resolves to the same company.
_Avoid_: Synonym, alternate name

**Company merge**:
Combining two companies when a rename resolves to an existing name. The target
company keeps its identity and absorbs the source company's postings and aliases.
_Avoid_: Dedupe, collapse

**Company applied date**:
The date of the company's earliest application. It is derived from the
applications and is not edited by hand.
_Avoid_: Application date, applied stage

## Board and postings library

**Board**:
The kanban view of applications grouped by application stage.
_Avoid_: pipeline, kanban

**Postings library**:
The list of postings, independent of the board. It is the input side of the
funnel and holds postings with and without applications.
_Avoid_: Backlog, pile, inbox, archive

**Auto-add**:
The rule that creates a To apply application when a rating is a job posting at
or above the match threshold and the posting has no open application.
_Avoid_: Automatic promotion, auto-move, auto-accept

**Move**:
To change an application's stage, by drag or by a recorded event.
_Avoid_: Promote, demote, transition

## Ratings

**Rating**:
The stored AI assessment of one posting against the master resume.
_Avoid_: Match, evaluation, score

**Match score**:
The 0-100 number inside a rating.
_Avoid_: Rating, percentage

**Verdict**:
The rating's category: strong match, good match, possible, weak, or not a job.
_Avoid_: Result, label

**Match threshold**:
The minimum match score for auto-add.
_Avoid_: Cutoff, minimum

**Rating status**:
The state of a rating attempt: pending, running, done, or error.
_Avoid_: Queued, in progress, failed

**Re-rate**:
To discard a rating and request a new one.
_Avoid_: Refresh, rescore

**Master resume**:
The canonical JSON Resume document used in every rating.
_Avoid_: CV, profile, resume copy

**Matching preferences**:
Optional user-written constraints included with the master resume in every
rating.
_Avoid_: Filters, criteria

**Rating model**:
The OpenRouter model identifier used to produce ratings.
_Avoid_: AI, LLM
