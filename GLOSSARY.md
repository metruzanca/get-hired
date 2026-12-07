# get hired

get hired is a single-user job search board. Source plugins ingest leads, an AI
rating compares each lead with the master resume, and the board keeps the leads
worth pursuing in view.

## Leads and sources

**Lead**:
A job opportunity captured from one source post, with its company, workflow
stage, priority, and rating.
_Avoid_: job, card, item, opportunity

**Source**:
A URL declared by a plugin that leads are ingested from.
_Avoid_: feed, subscription, site

**Plugin**:
An out-of-process executable that turns a source into leads.
_Avoid_: provider, integration, connector

**External ID**:
The plugin's durable identity for a lead within a source.
_Avoid_: GUID, key, slug

**Sync**:
The act of fetching a source's current leads and updating the stored copies.
_Avoid_: fetch, poll, refresh

**Manual lead**:
A lead entered by hand rather than ingested from a plugin. Its stage and board
choice are locked against rating changes.
_Avoid_: Custom lead, manual entry

**Manual source**:
The disabled source row that groups hand-entered leads and exposes the New lead
action on the Sources page.
_Avoid_: Manual plugin, local source

**Recruiter**:
A person or agency that supplied a lead. Recruiters are tracked separately from
companies and can be linked to many leads.
_Avoid_: Referrer, agency contact

## Linked jobs and applications

**ATS**:
The applicant tracking system that hosts a job and its application form, here
Ashby, Greenhouse, or Workday.
_Avoid_: Job site, careers page

**Linked job**:
The ATS posting found through a lead's links.
_Avoid_: External job, destination

**Posting check**:
The background fetch that records whether a linked job is open, closed, or
unverifiable, and stores its verified details.
_Avoid_: Link check, scrape

**Verified posting**:
The title, company, location, workplace, salary, and description returned by
the ATS, as opposed to values extracted by a rating.
_Avoid_: Enriched lead, scraped job

**Application session**:
One interactive attempt to fill and submit an application in the browser.
_Avoid_: Apply flow, wizard

**Prefill**:
Filling a form field from the master resume or a remembered answer before the
user sees it.
_Avoid_: Autofill, populate

**Additional question**:
An employer-specific field that could not be prefilled and is shown to the user.
_Avoid_: Custom field, extra question

**Application record**:
The stored result of one application attempt, including the submitted answers
and confirmation.
_Avoid_: Submission, apply log

## Companies

**Company**:
A normalized employer that groups leads from every source. It carries
aliases, a website, notes, and a company applied date.
_Avoid_: Employer, organization, account

**Company alias**:
An alternate company name that resolves to the same company.
_Avoid_: Synonym, alternate name

**Company merge**:
Combining two companies when a rename resolves to an existing name. The target
company keeps its identity and absorbs the source company's leads and aliases.
_Avoid_: Dedupe, collapse

**Company applied date**:
The date the user records that they applied to a company. A successful in-app
application fills it when empty. It is company-level metadata and does not
change any lead's stage.
_Avoid_: Application date, applied stage

## Board and workflow

**Board**:
The kanban view of active leads grouped by stage.
_Avoid_: pipeline, kanban

**Backlog**:
The leads that are not on the board: unrated, below the match threshold, not a
job, or manually demoted.
_Avoid_: pile, inbox, archive

**Stage**:
A lead's position in the pursuit workflow.
_Avoid_: column, status, phase

**Priority**:
Whether a lead is on the board (active) or in the backlog (backlog). Stage and
priority are independent.
_Avoid_: status, visibility

**Active**:
A lead whose priority is active. It appears on the board.
_Avoid_: visible, promoted

**New**:
The first stage, for active leads that have not been shortlisted.
_Avoid_: Leads, Inbox

**Shortlist**:
The stage for leads the user intends to apply to.
_Avoid_: Saved, Maybe

**Applied**:
The stage for a lead with a submitted application. It is per role; the company
applied date is separate.
_Avoid_: Sent

**Interviewing**:
The stage for leads in an interview process.
_Avoid_: Interview

**Offer**:
The stage for leads with a pending offer.
_Avoid_: Offered

**Closed**:
The terminal stage for leads the user is no longer pursuing, whatever the
reason.
_Avoid_: Rejected, Archived, Done

**Open lead**:
A lead in the Applied, Interviewing, or Offer stage. It is an application in
progress, not merely a lead on the board.
_Avoid_: Active lead, open application

**Promote**:
To move a lead from the backlog to the board.
_Avoid_: Accept, Shortlist

**Demote**:
To move a lead from the board to the backlog.
_Avoid_: Archive, Hide

**Priority lock**:
The state where the user's manual stage or priority decision prevents later
ratings from moving the lead.
_Avoid_: Pin, Override

## Ratings

**Rating**:
The stored AI assessment of one lead against the master resume.
_Avoid_: Match, evaluation, score

**Match score**:
The 0-100 number inside a rating.
_Avoid_: Rating, percentage

**Verdict**:
The rating's category: strong match, good match, possible, weak, or not a job.
_Avoid_: Result, label

**Match threshold**:
The minimum match score for automatic promotion.
_Avoid_: Cutoff, minimum

**Automatic promotion**:
The rule that moves a lead from the backlog to the board when its rating is a
job posting at or above the match threshold.
_Avoid_: Auto-move, auto-accept

**Rating status**:
The state of a rating attempt: queued, in progress, rated, or failed.
_Avoid_: Pending, running, done, error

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
