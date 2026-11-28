# Tender assembly, slice 2 (screens): evidence

29 November 2026, branch `tender/assembly`, worktree
`D:\AI Projects\sitewise-assembly`. Plan:
`docs/plans/2026-11-29-tender-assembly.md` (sections 4.3 screen part, 4.4,
4.5; Progress and Deviations record what was built).

## What was checked

| Check | How | Result |
|---|---|---|
| Types | `cd web && npx tsc --noEmit` | pass |
| Build | `cd web && npm run build` | pass (the usual chunk-size warning) |
| Pure logic | `npx vitest run src/tenderAssembly.test.ts` | 18 passed |
| All unit tests | `npx vitest run` | 304 passed, 3 failed: the known `program/engine.test.ts` random-03/14/44 |
| New journey | `npx playwright test tender-assembly` | 2 passed |
| Updated specs | `npx playwright test tender-assembly tender-journey tender-sheet.spec.ts:33 rfp-editor rfp-allowances rfp-group rfp-issue-blockers` | 10 passed, 1 failed (`tender-journey`, see below) |

`tender-assembly.spec.ts`, test 1, walks the owner's wireframe on a project
with a name and one filed drawing:

1. Procurement › Tenders: the empty state says what a tender is.
2. + New tender, a typed title ("Landscaping", works): `POST /tenders`
   answers 201 and the Tender page opens, Draft, with "Choose the tender
   document." in the Release check.
3. Project band: the project name (project rename, the cockpit title
   follows), the site address (`PATCH /sites/{id}`) and the client
   (`PUT /profile/proj.client`).
4. A real drop of a Markdown file on the Documents band: filed through
   `POST /files`, then listed with `PATCH …/tender`. It becomes the tender
   document ("Your own document"), and the status reads Ready.
5. Site plan rev C is selected in the repository and added with "Add
   selected from Documents".
6. The closing is set on the page (11 Dec 2099, 5:00 pm by default).
7. + Add firm (the invited-firms route), then its email in its row: "Ready
   to release to 1 firm."
8. Release: the dialog lists the firm and its address and reads the page's
   closing; it has no closing field. After Release: the status is Out to
   tender, the summary strip shows the closing, "late accepted" and "0 of 1
   · sealed until closing", and Issued documents lists both documents with
   the tender document marked. The assembly fields are gone.
9. The Tenders tab lists the tender: Out to tender, closes 11 Dec 2099,
   "0 held".

Test 2 opens an Architect RFP: its transmittal has "Change on the tender"
and no selection buttons, the band is Finalise with "Finalise revision" and
the plan's copy, no "Proposals close" field shows, `PUT …/settings/transmittal`
answers 409 `moved_to_tender`, and "Change on the tender" opens the Tender
page with the RFP as the tender document and "Finalise RFP — Architect
first." in the Release check.

The rewritten `rfp-editor` transmittal test sets the tender's list through
`PATCH …/tender` and reads it printed on the RFP. Its timings (25 writes,
e2e server, shared `sitewise_test`): `tender_edit_record` p50 22.8 ms / p90
25.9 ms, `report_read` p50 26.0 ms / p90 30.1 ms, against 100 / 250 ms.

## Failures that are not this slice's

Run against the slice-1 commit (9ce018b) in a scratch worktree, the same
tests fail the same way, so slice 2 adds no failure:

- `tender-journey` (and `tender-sheet` "Close out"): the "Send a
  clarification…" menu item opens over the left navigation, which takes
  the click.
- `tender-sheet` "A firm's question … answered in an addendum": the TQ-1
  register sheet does not open.
- `hydraulic-rfp` (stage checkbox), `procurement-award` (both),
  `rfp-terms` (term count), `rfp-alignment` (all 18 disciplines).

## Screenshots

`docs/evidence/2026-11-29-tender-assembly/`, taken by
`UPDATE_EVIDENCE=1 npx playwright test tender-assembly` (re-taken in slice 3
after the layout fixes below):

- `01-tenders-tab.png`: the Tenders tab with the released tender.
- `02-assembling.png`: the Tender page before Release (Project, Tender,
  Documents, Tenderers, Release check).
- `03-released.png`: after Release, the summary strip, Particulars and
  Issued documents.
- `04-rfp-transmittal.png`: the RFP with its read-only transmittal and
  "Change on the tender".
- `05-narrow-dark.png` (slice 3): the Tender page at 390 px in dark theme.

## Slice 3: layout, chat, bench (29 November 2026)

### Layout faults fixed

| Fault (slice 2 screenshots) | Fix | Held by |
|---|---|---|
| Tenders tab cut its cells short ("Out to tend…", "29 Nov 2…", Lodged cut off) | Cells wrap, no ellipsis; dates read "29 Nov" and "11 Dec, 5 pm" (the year only when it is not this one), the days to closing under the closing; Firms and Lodged are one column ("1 invited", "0 of 1 held", "3 of 3 lodged · 1 late"); the 1000 px minimum is gone | `tender-assembly` test 1: the tab's panel does not scroll and no cell overflows at the screenshot's width; `tenderTime.test.ts`, `tenderAssembly.test.ts` |
| The ⋮ and the primary button sat on a row under the status chips, ⋮ first | The Tender page wears `PanelHead` as the Register sheet does: breadcrumb, title and chips, then Release / Add addendum / Close-out letters as the one ground-line action and the three dots at the right of the title's row | test 1 asserts both on the title's row, right of the title, before and after Release |
| Decline clipped after Release | The firms' table keeps its seven columns in the band: tighter cells, the firm wraps, the email field gives way first (9rem least), the action is compact | test 1: the table does not scroll and Decline is wholly in view |
| 390 px | A field's note wraps under its input instead of squeezing into a sliver; the Tender page's tables keep their columns and scroll inside their band (the Projects list's narrow rule hid every cell but the name, which hid a firm's email and Decline) | test 3: no sideways page scroll, the head's actions on screen, no band past 390 px |
| Keyboard | A date or time field showed no focus ring on its later parts (Chromium does not match `:focus-visible` on the field then); `.input` date and time fields now show focus on `:focus` / `:focus-within` | test 3: Tab from the breadcrumb reaches every control on the page, each with a visible outline |
| Dark theme | Checked in `05-narrow-dark.png`: chips, bands, the release-check row and the fields read on the dark sheet; nothing needed changing | screenshot |

The table's least width is about 650 px (its eight one-word heads, at the
one head size the tables share); the panel beside the documents is about
750 px on a 1600 px screen, where it reads whole. On a 1440 px screen the
panel is about 590 px and the table scrolls inside its own panel.

### Chat and Undo

- `procurement.start_tender` (POST /tenders) and the widened
  `procurement.set_tender` (closing, late switch, questions close, tender
  document, the whole list or what to add and remove) are operations with
  the change log's Undo. A tender that would make a new package waits for
  the click: packages carry no capture trigger.
- The screen's `PATCH …/tender` marks its own change and answers with
  `change_id` when a row moved; the Tender page's Undo calls the change
  log's undo. An undo that puts a tender row back reprints its RFP or RFT
  draft.
- The view tool shows the Tenders tab (`dialog: tenders`).
- Tests: `internal/httpapi/tender_assembly_chat_test.go` (screen Undo with
  the RFP reprinted, a no-op write with no Undo, a change written over
  since refused, another member refused; chat start with Undo, the held
  new package, refusals; assembly with Undo; a wrong org's or made-up
  document refused; nothing after Release; a questions close nobody gave
  refused by the figure check; the view's `tenders`). `tender-assembly`
  test 1 presses Undo on the page.

### Bench (local `sitewise_test`, `TestTenderAssemblyBudgets`, 20 samples each)

| Measure | p50 | p90 | Budget |
|---|---|---|---|
| PATCH tender, 40 documents | 5.8 ms | 7.0 ms | `tender_edit_record` 100 / 250 ms |
| PATCH tender, own document chosen | 5.1 ms | 6.3 ms | `tender_edit_record` |
| POST /tenders (a new titled package) | 3.4 ms | 5.0 ms | `tender_edit_record` |
| `tender_edit_record` (all three) | 5.1 ms | 6.5 ms | 100 / 250 ms |
| `tender_sheet` with 40 documents, 8 firms | 2.6 ms | 2.9 ms | 100 / 250 ms |

### Browser runs (slice 3)

`npx playwright test tender-assembly tender-sheet rfp-editor
rfp-issue-blockers tender-journey`: 13 passed. The two failures slice 2
found on its base (`tender-journey` and `tender-sheet` "Close out": the
"Send a clarification…" item opening over the left navigation) pass now
that the menu sits at the right of the title's row; `tender-sheet` "A
firm's question …" passes once it looks for the Register sheet's heading at
level 1 (the `PanelHead` heading).
