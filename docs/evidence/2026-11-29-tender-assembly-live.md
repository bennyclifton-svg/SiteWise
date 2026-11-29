# Tender assembly: layer 3 live run with an own-document tender

29 November 2026. Branch `tender/assembly` at d95cff5, worktree
`D:\AI Projects\sitewise-assembly`. The server was built from this worktree
(migrations 095 and 096 applied) on a fresh `sitewise_synth`, `:8091`, mail
to the SMTP sink. Live Jev, one chat turn. Plan:
`docs/plans/2026-11-29-tender-assembly.md` (slice 3, last bullet). Suite:
`docs/plans/2026-11-27-tender-simulation-suite.md`.

Run: `testing/synthetic/runs/20261129-001728-tender-assembly/`
(`REPORT.md`, `invariants.json`, `timings.json`, `reading_score.json`,
`tender/`, `mail/`: 45 messages).

## What ran

- **ST01-base as on 28 November.** Main works RFT (six firms, late
  accepted) and Structural RFP (six firms, late refused), two addenda, the
  real closing, award with Undo, close-out, the tender record and one chat
  turn. One change in the harness: the transmittal (the nine non-commercial
  documents the 28 November drafts listed), the questions close (today) and
  the closing with the late switch are now set with `PATCH …/tender`.
  Release reads the closing from the tender. The RFP's own `transmittal`
  and `field:closes` settings answer 409 `moved_to_tender` on both packages
  (probed). The RFT/RFP "Finalise revision" (`POST /reports/{id}/issue`)
  still answers 422 `unreviewed_clauses` (F55, open). The harness marks the
  draft issued as `e2eserver /__e2e/issue-rft` does. The printed
  transmittal matches the tender's list, so Release is not blocked.
- **Own-document tender ("Landscaping Works", works).** Made with
  `POST /tenders` and a typed title (201; the same call again on its
  `package_id` answers 200 with the same package). The PM's own RFT is a
  PDF whose text says "tender submission", "response form" and "schedule of
  rates". It was uploaded through `POST /files` and chosen at once as the
  tender document, while it was still filing (as the Tender page does).
  Two drawings were listed (A-101 Rev B and Rev A). Three firms were invited
  by name and email. The package was released with the other packages'
  extended closing. Each firm opened its link from its email and the
  download probes ran. Planting details L-02 was filed after Release. A
  lodged at minute 3.5, B at 6.5, and C after the closing. The receipt and
  the tender record were checked after closing.

## Invariants

| # | Invariant | Result |
|---|---|---|
| 1 | Same information, same time | pass |
| 2 | Closing is the server's | pass |
| 3 | Late follows the switch (on for Main works, off for Structural) | pass |
| 4 | Held and sealed (leak sweep, 11 held sweeps of about 360 reads each) | pass |
| 5 | Frozen (addenda, closing, a lodged tender; own tender's closing and C's tender too) | pass |
| 6 | Only the PM's press sends | pass |
| 7 | A link opens one firm's page | pass |
| 8 | Award from priced cells; Undo restores | pass |
| 9 | Own document: the frozen list only | pass |
| 10 | Own document: the own RFT is not commercial | **fail (F62)** |
| 11 | Own document: Release ready without any RFP | pass |
| 12 | Own document: sealed until closing | pass |

Readings on ST01: 63 of 63 lines, 7 of 7 totals, 7 of 7 firms, 7 of 7 addenda
sets and 3 of 3 exclusions right, as on 28 November.

Evidence for invariant 9: each firm's page lists exactly the three frozen ids,
with the own RFT first and marked `tender_document`. Each file downloads with
200. The own RFT's bytes match the upload. The zip holds the same three files.
Three requests answer 404: a document on the main works list but not on this
one, the main works RFT's issue PDF (`/guest/issues/{v}/file`), and the
document filed after Release. `PATCH` of the list and of the tender document
after Release answer 409 ("Documents go out as an addendum").

Evidence for invariant 12: no own-tender figure is in any held sweep, and 141
are found after closing. The receipt lists Verdance and Ironbark on time and
Tallowwood late, all by link. The tender record PDF prints.

Invariant 10 passed in part. The own RFT was never opened as a submission
and is in no price table (the I2 fix holds), but filing set its kind to
commercial.

## Timings against `bench/budgets.json`

| Path | Samples | p50 ms | p90 ms | Budget p50/p90 | Within |
|---|---|---|---|---|---|
| tender_patch (PATCH …/tender) | 7 | 19.6 | 33.7 | 100/250 (`tender_edit_record`) | yes |
| tender_create (POST /tenders) | 2 | 10.4 | 13.7 | 100/250 (`tender_edit_record`) | yes |
| tender_edit_record | 36 | 4.1 | 24.8 | 100/250 | yes |
| tender_sheet | 99 | 10.4 | 26.1 | 100/250 | yes |
| tender_release | 3 | 113.8 | 130.0 | 200/500 | yes |
| tender_addendum | 4 | 71.5 | 86.9 | 200/500 | yes |
| tender_close_out | 2 | 24.5 | 28.2 | 200/500 | yes |
| tender_record | 3 | 13.7 | 26.5 | 100/250 | yes |
| guest_open | 56 | 20.5 | 36.2 | 100/250 | yes |
| guest_question | 2 | 33.9 | 34.9 | 100/250 | yes |
| guest_lodge | 12 | 24.0 | 34.3 | 3000/6000 (`proposal_read`) | yes |
| price_table_tender | 23 | 17.8 | 56.4 | 150/300 | yes |
| award_write | 8 | 59.5 | 83.4 | 200/500 | yes |
| transmittal_send | 2 | 34.7 | 41.3 | 100/250 | yes |
| mail_delivery (Release to sink) | 15 | 625.0 | 690.6 | 3000/10000 (`mail_send`) | yes |

## Defects

**F62: the PM's own RFT can be filed as commercial, and then it blocks
Release.** Found in both live attempts (the first stopped on a harness bug,
and the second run reproduced it).

- **Repro.**
  1. `POST /projects/{id}/tenders {"title":"Landscaping Works","kind":"works"}`.
  2. Upload an RFT PDF with `POST /projects/{id}/files`. Its text has
     "tender submission", "response form" and "schedule of rates" (here
     `testing/synthetic/scenarios/ST01-base/tender/own/rft-landscaping.md`
     rendered by `pdfmini`).
  3. Straight away, `PATCH …/tender {"request":{"kind":"document","document_id":…}}`.
     It answers 200, because the document is still pending.
  4. Within about 5 s, filing decides `kind = commercial` (Jev, amber,
     confidence 0.87, `intake-77`). `GET …/tender` then shows
     `release.ready: false`, with the blocker "LS-RFT-01 Request for Tender
     - Landscaping Works.pdf is a fee proposal, quote, tender, invoice or
     claim. It is never sent to tenderers: take it off the transmittal or
     the addendum."
- **Why.**
  - `commercialDocSQL` (`internal/store/tender_probity.go:22-26`) counts any
    `kind='commercial'` decision as commercial, whoever made it and in any
    band.
  - `tenderStates` collects it (`internal/store/tender_release.go:478`) and
    `documentBlockers` blocks on it (`internal/store/tender_assembly.go:190`).
  - Review fix I2 stops the proposal reader for a document on a tender
    (`internal/httpapi/submissions.go:94`), but filing's kind question still
    runs on the tender's own document.
  - The PATCH's own check (`checkTenderDocuments` → `refuseCommercial`,
    `tender_assembly.go:265`) passes during filing. The same PATCH after
    filing would be refused.
- **Effect.** The blocker's advice ("take it off the transmittal") does not
  fit the tender document. The Tender page offers no way on. The only
  remedy is to correct the document's kind in Documents. The harness did
  this as a recorded workaround (`PUT /documents/{id}/fields/kind`
  `contract`), and Release was ready at once. The intake vocabulary
  (`data/intake/kinds.json`) has no kind for a tender or request document.
- **Fixed 29 November 2026 on `tender/assembly`** (after this run; not
  re-run live). The one commercial rule (`commercialDocSQL`,
  `commercialDocuments`) now treats a tender's own tender document
  (`package_tenders.request_document_id`) as commercial only on a kind the
  PM set or a submission the PM or a firm's link placed; a kind Jev or a
  rule decided does not count on it. Release, the PATCH check, the link
  page's list and the download read that one rule. A listed document that
  is not the tender document keeps the old rule; when only SiteWise's
  reading of its kind makes it commercial, the words now say how to fix
  it: "SiteWise read X as a quote or tender; if it isn't, correct its kind
  in Documents, or take it off the list." The PATCH checks the documents
  with the row written, so choosing a document already read as commercial
  as the tender document is taken. Test:
  `TestTenderOwnDocumentReadAsCommercial`. The harness no longer corrects
  the kind (`own_unblock` removed), and invariant 10 no longer fails on a
  commercial kind alone, only on a commercial blocker or a price-table
  column.

**Still open:** F55 (Finalise refused while the RFP knowledge is draft;
workaround as on 28 November). F59, F60 and F61 were not re-examined.

## Harness changes

- `tender.py` assembles each tender with `PATCH …/tender` and probes
  `moved_to_tender`. It sets the closing on the tender before Release. It
  plays `tender/own_document.json` (leave it out with `--no-own`) and puts
  the own tender's figures into the leak sweep. The flags
  `--strip-commercial` and `--set-questions-close` are removed (their
  settings moved to the tender).
- `score_tender.py` adds invariants 9 to 12, with three unit tests (25
  harness tests pass).
- Scenario material: `ST01-base/tender/own_document.json` and `own/`. The
  own RFT, the L-02 drawing and three tenders are invented, ex GST.
