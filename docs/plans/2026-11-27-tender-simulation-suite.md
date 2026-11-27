# Tender simulation suite: design

Date: 27 November 2026. Status: design, written while the owner is away;
layer 3's first run waits for slices 4 and 5 of
`2026-11-26-tender-management.md`. It tests that plan from end to end: a
project is made from a synthetic corpus, its RFT and RFP are issued and
released, a cast of firms downloads, asks, lodges, lodges late and
declines, addenda go out, the tender closes, and the tenders are compared
and awarded.

It extends what exists and adds no product code:

- `testing/synthetic/` (the corpus, `harness/serve.sh`, `run.py`,
  `score.py`): a separate SiteWise on `127.0.0.1:8091` with its own
  database, live Jev, one scenario folder per project.
- `web/tests/` with `web/tests/e2eserver` (Playwright against the real
  server with stand-ins for Jev and mail).
- The Go route tests in `internal/httpapi`.

## 1. What it must prove

Two kinds of claim, kept apart in every report.

**Invariants (must hold every run; a failure is a defect).** These are the
plan's probity rules, and none depends on a model.

1. Same information, same time: every firm not declined gets the Release
   and every addendum; no message names another firm's address.
2. Closing is the server's: on time and late are judged against the
   closing in force at lodgement; an extension changes no earlier verdict.
3. Late follows the switch: taken and flagged when on, refused when off.
4. Held and sealed: before closing no read returns a lodged tender's
   figure or its document (the leak sweep, section 5).
5. Frozen: an issued RFT, an issued addendum, a sent message and a
   lodged tender cannot be changed or deleted by a screen, chat or Undo.
6. Only the PM's press sends: chat prepares Release, Issue, Award and
   Send, and presses none.
7. A link opens one firm's page and nothing else.
8. Award writes contract values only from the firm's priced cells; Undo
   restores them.

**Readings (scored, never pass or fail on one run).** How well SiteWise
read each synthetic tender: firm, total, line prices, exclusions,
addenda acknowledged. These depend on Jev and, where the organisation has
switched it on, the tender pass. They are scored against the answer key
as the corpus's profile and fee readings are, and reported as counts.

## 2. Three layers

| Layer | Runs | Clock | Jev | Speed | Catches |
|---|---|---|---|---|---|
| 1. Route journey (Go) | `go test`, every build | injected | stand-in | seconds | invariant regressions |
| 2. Screen journey (Playwright) | `npm run test:e2e`, the gate | injected in `e2eserver` | stand-in | about a minute | broken screens, dialogs, the firm's page |
| 3. Live simulation (harness) | by hand or nightly | real, closing minutes ahead | live | 15 to 25 minutes a scenario | reading quality, real mail, real files, timing |

The same story and the same cast run in all three, so a failure in layer 3
can be replayed in layer 1.

### Layer 1: `TestTenderJourney` (`internal/httpapi/tender_journey_test.go`)

One test walks the whole journey through the routes with the test clock:
invite six firms, issue the RFT, Release, open links, a query, Addendum 1
(the answer), lodgements, Addendum 2 (a document and an extension), a
revised lodgement, closing, a late lodgement, the receipt record, open
prices, clarification, award, the award letter and unsuccessful notices,
the tender record. After each step it asserts the sheet's statuses, the
board, Attention and the invariants above. A second run flips the late
switch off. The existing per-slice tests stay; this one proves the steps
compose.

### Layer 2: `web/tests/tender-journey.spec.ts`

The PM's browser and a second browser context per firm (the link page).
It drives only what a person can press. It saves a screenshot at each
stage to `docs/evidence/img/` on demand (`--update-evidence`), so the
owner can review the whole flow as pictures. `e2eserver` gains a clock
route (test code only) to step past closing.

### Layer 3: the live simulation (`testing/synthetic/harness/tender.py`)

Continues a scenario after `run.py` has built its project. It acts as the
PM through the API and as each firm through that firm's own link, taken
from the mail the server actually sent.

- **Mail.** `serve.sh` starts a local SMTP sink (a small script in the
  harness; every message is saved as `.eml` in the run folder) and points
  the server's `SITEWISE_SMTP_*` at it with `SITEWISE_MAIL_SEND=1`. The
  firm's link is read from its own email, as a firm would. If the server
  insists on TLS the sink cannot offer, the fallback is the message body
  in the harness database, and the report says which was used.
- **Clock.** Real. Release nominates a closing about 10 minutes ahead;
  the script waits for it. No test hook is added to the product.
- **Files.** Each firm's tender is authored as markdown in the scenario
  and rendered to PDF or Word at run time, because the link takes only
  PDF, Word and Excel. One firm lodges a large padded PDF (150 MB) to
  exercise the limit.

## 3. The cast

Six firms on each package, the same six roles in every scenario. Each
role exists to exercise one rule.

| Role | Does | Proves |
|---|---|---|
| A, the benchmark | Opens the link the first day, downloads all, lodges on time, acknowledges every addendum, conforming | The plain path; lowest conforming price |
| B, revises | Lodges early, then lodges a revised tender before closing | Supersede; the first is replaced, not compared |
| C, misses an addendum | Lodges on time, acknowledges Addendum 1 only, lists exclusions | "to check"; exclusions in the comparison |
| D, late | Lodges after closing | Late flag (switch on); refusal (switch off) |
| E, declines | Opens the link; the PM records Declined with a reason | No addenda to E; E's page shows none |
| F, silent | Never opens the link | Attention: a quiet firm; closed with tenders from fewer firms than invited |

A asks one query through its link page (slice 4); it is answered in
Addendum 1 without naming A. Addendum 2 carries a revised document and
extends the closing by five working days in layer 1 and 2, by five
minutes in layer 3.

## 4. Scenario files

Under each chosen scenario, beside `corpus/` and `expected/`:

```
tender/
  cast.json                 # package, firms, roles, emails, the timeline
  tenders/<firm>-<n>.md     # each lodgement, authored with its own total and lines
  addenda.json              # each addendum's answers, documents, extension
  expected/tender.json      # the answer key
```

`expected/tender.json` holds, per package: each firm's final status, on
time or late, the lodgement that stands, addenda acknowledged, total
(ex GST), line prices by scope row, exclusions, the lowest conforming
firm, the award's contract sum and the cost lines it lands on, who gets
which notice, and the entries the tender record must list.

First scenarios: `ST01-base` (new house), with two packages so both
wordings run: the head contract RFT ("Tenders close") and one consultant
RFP ("Proposals close"). Then `ST02-base` (apartments) once ST01 is clean.

Authoring follows the corpus's own rules (`briefs/03`, `04`): a tender
is written by a different agent from the one that writes its answer key
lines, the leak lint (`tools/lint_corpus.py`) runs over it, and figures
are plausible for the type but invented.

## 5. The leak sweep

The suite knows every figure each firm will lodge. From the first
lodgement until closing it calls every read a member can reach (the
board, the price table, the comparison report, the sheet, Documents and
its file routes, search, the project report, Attention, export, the mail
reads, and chat's tools through the operations read) and fails if any
response contains a lodged total or line price as a number in any common
format, or serves the tender's bytes. After closing the same sweep must
find them. Layer 1 runs it against the route list in
`internal/httpapi/ops_routes.go`, so a new read route is swept without
anyone remembering to add it.

## 6. Scoring and report

`testing/synthetic/harness/score_tender.py` writes, per run:

- `invariants.json`: each invariant, pass or fail, with the evidence
  (the request and the offending response).
- `reading_score.json`: per firm and field, right, wrong, blank or
  "to check", as `score.py` does for fees.
- `timings.json`: each step's time against `bench/budgets.json`
  (`tender_sheet`, `tender_release`, `tender_addendum`,
  `tender_edit_record`, `guest_open`, `proposal_read`).
- `REPORT.md` and new entries in `testing/synthetic/FINDINGS.md`, numbered
  on from the last finding.

There is no blended score.

## 7. Build order

1. Layer 1 with the steps slices 1 to 3 already support; extend it as
   slices 4 and 5 land.
2. The cast and files for `ST01-base` (authoring, by subagent briefs).
3. Layer 3: SMTP sink, `tender.py`, `score_tender.py`, first live run,
   findings.
4. Layer 2, with the evidence screenshots.
5. The late-switch-off variant and `ST02-base`.

## 8. Out of scope

Load testing, real Mailgun, real firms, emailed tenders (intake is off),
and any change to product code to make a test easier. If a step cannot
be driven without a product change, it is a finding.
