# SEC EDGAR Form D funding signals

Status: deferred. No plugin, schema change, or host change is in place.

A Form D is the notice a US company files after the first sale in a private
offering, generally within 15 days. It is public, free, and often lands weeks
before the company posts a job. The filing is not limited to rounds above $5M;
$5M is a useful filter, not a filing rule.

## Verified data sources

Checked on 2026-12-02.

Latest filings feed:

```
https://www.sec.gov/cgi-bin/browse-edgar?action=getcurrent&type=D&output=atom
```

- Returns the latest filings, not only Form D. `type=D` also matches
  `DFAN14A` by prefix, so filter on the Atom `category` term for `D` and
  `D/A`.
- The feed holds only the latest batch. It is not a backfill. Sync often
  enough to cover the gap, or use the daily index.

Daily index:

```
https://www.sec.gov/Archives/edgar/daily-index/2026/QTR4/form.20261201.idx
```

- One request lists every filing for a day. The 2026-12-01 index had 291
  `D` filings.
- Columns are form type, company name, CIK, filed date, and the path to the
  full submission `.txt`.
- The index has no amount or industry, so filtering needs the submission.

Full submission:

```
https://www.sec.gov/Archives/<path from the index>
```

- The `.txt` contains the SGML header and the `primary_doc.xml` inside
  `<XML>` tags.
- One request per filing, no index page needed.

Fields used from `primary_doc.xml`:

| Field | Use |
| --- | --- |
| `submissionType` | `D` or `D/A` |
| `primaryIssuer/entityName` | Company display name |
| `primaryIssuer/entityType` | Keep `Corporation`, drop funds and LLCs |
| `primaryIssuer/issuerAddress` | City and state |
| `primaryIssuer/yearOfInc` | Company age |
| `industryGroupType` | Drop `Pooled Investment Fund` and `REITS and Finance` |
| `offeringSalesAmounts/totalOfferingAmount` | Round size |
| `offeringSalesAmounts/totalAmountSold` | Money actually raised |
| `dateOfFirstSale/value` | Funding event date |
| `relatedPersonsList` | Founders and executives to contact |

## User-Agent requirement

SEC returns `403` for an undeclared automated tool. The request must send a
User-Agent with a contact email, for example:

```
get-hired/0.1 (personal job board; you@example.com)
```

The host owns the User-Agent in `internal/pluginhost/host.go` and currently
sends:

```
get-hired/0.1 (personal job board)
```

Any Form D plugin needs a `GH_CONTACT_EMAIL` setting, or another explicit way
to put a real address in the host User-Agent. Do not hardcode an address in
the repository. A plugin cannot override the User-Agent through
`Host.Do`.

## Proposed plugin

`plugins/edgar-formd`, a nested module like `plugins/hn-whoishiring`.

Source: the latest Form D feed. On each fetch:

1. Read the Atom feed.
2. Keep entries whose category term is `D` or `D/A`.
3. Fetch each candidate submission `.txt`.
4. Keep filings where:
   - `entityType` is `Corporation`,
   - `industryGroupType` is not `Pooled Investment Fund` or
     `REITS and Finance`,
   - `totalAmountSold` is at least `5000000`,
   - `dateOfFirstSale` is present.
5. Emit one posting per filing.

A sample of 40 recent `D` filings produced 7 at or above $5M and roughly 4 to
8 operating companies per day after the filters.

Posting shape:

- `ExternalID`: accession number, for example
  `0002092692-26-000001`.
- `URL`: the filing index page.
- `Title`: `Upstage AI, Inc. raised $2.5M (Form D)`.
- `Body`: amount sold and offered, industry, HQ, founded year, first sale
  date, filing date, exemption, related people, and a note that companies
  that just closed a round usually hire two to four weeks before a posting
  exists.
- `Author`: `SEC EDGAR`.
- `PostedAt`: filing date.
- `Links`: the filing index and the XML document.

Cost is one feed request plus one request per candidate filing. Keep a small
concurrency and respect SEC's limit of 10 requests per second.

## Open design decision

A Form D is not a job posting. The rating prompt sets `is_job_posting` to
false, the posting stays in the postings library, and no company is created. That removes
the main value of the signal.

Two options:

1. **Signal posting kind.** Add a `kind` (`job` or `signal`) to the plugin Posting,
   store it in a schema migration, let a signal rating link the company, and
   show signals in a separate view or with a badge. This matches the goal:
   reach out before the posting exists. It is the larger change.
2. **Library-only postings.** Ship the plugin with no core changes. The user
   starts an application manually and creates the company manually. Cheap, but
   the company is not linked automatically.

Do not force a signal through the job rating path or mark it as a job posting
to work around this. That would corrupt the board and break the rule that
companies come from rated job postings.
