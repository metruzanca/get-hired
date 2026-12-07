# Companies

A company groups postings from every source under one normalized employer. It
carries company aliases, a website, notes, and a company applied date. The
Companies tab is the place to see whether you dealt with a company before and
to keep your notes in one place.

## When a company is created

Companies are created from ratings or from manual postings, not from raw source
headings.

When a rating finishes and the posting is a job, the rating's extracted company
name is normalized. If it matches an existing company name or company alias, the
posting is linked to that company. Otherwise a new company is created. A rating
that says the post is not a job unlinks the posting and leaves the company record
alone.

This keeps heuristic heading noise out of the Companies tab. An ingested posting
that has not been rated does not create a company. A manual posting with a company
creates or links that company as soon as the posting is added.

Existing rated job postings are backfilled once when the database migrates to
schema version 2.

## Identity

A company name is normalized by:

- lowercasing it,
- turning `&` into `and`,
- replacing punctuation with spaces,
- collapsing whitespace,
- removing trailing legal suffixes such as `Inc`, `LLC`, `Ltd`, `Corp`, and
  `GmbH`.

`Acme, Inc.` and `Acme` therefore resolve to one company. `Acme Labs` stays
separate because `Labs` is meaningful.

A company alias is an alternate name that resolves to the same company. A
company merge adds the absorbed company's name as an alias, so a future posting
with the old name links to the surviving company.

## Company applied date

The company applied date is normally manual. Setting it does not move a posting,
and moving a posting to the Applied stage does not set it. A successful in-app
application fills it when it is empty, because the app knows the submission
happened.

The company detail suggests an applied date when a posting is in the Applied,
Interviewing, or Offer stage and the company has no applied date, but the user
decides whether to record it.

## Notes and website

Company notes are free text. They are included in company search, so a note
about a person, a referral, or an interview stays findable. The website is
optional and must be a full `http://` or `https://` URL.

Sync, re-rating, unlinking, and deleting a posting never reset company notes, the
company applied date, or aliases.

## Company merge

The company detail has a name field. If the new name matches another company by
normalized name or company alias, the two companies merge:

- all postings move to the surviving company,
- notes append to the surviving company's notes,
- the earliest company applied date wins,
- the surviving website is kept when it has one,
- the absorbed company's name and aliases become company aliases,
- the absorbed company is removed.

If the new name matches nothing, the company is renamed and the old name becomes
a company alias.

## Companies tab

- Search by company name, company alias, website, and notes.
- Filter by all companies, companies with a company applied date, companies
  without one, or companies with an open posting.
- Add a company manually for an application that happened before the app. If
  the company already exists, the existing record opens instead.
- Open a company to edit its notes, website, and company applied date, to rename
  or merge it, and to see its posting history across sources.

An **open posting** is a posting in the Applied, Interviewing, or Offer stage. The
Open postings filter is based on posting stages, not on the manual company applied
date.
