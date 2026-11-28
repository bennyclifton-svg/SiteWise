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
`UPDATE_EVIDENCE=1 npx playwright test tender-assembly`:

- `01-tenders-tab.png`: the Tenders tab with the released tender.
- `02-assembling.png`: the Tender page before Release (Project, Tender,
  Documents, Tenderers, Release check).
- `03-released.png`: after Release, the summary strip, Particulars and
  Issued documents.
- `04-rfp-transmittal.png`: the RFP with its read-only transmittal and
  "Change on the tender".

## Not checked

- The 390 px layout of the new bands (the RFP's transmittal still fits
  390 px, asserted in `rfp-editor`).
- Dark theme, keyboard-only walk of the assembly bands.
- Chat: the browser registers a `tenders` dialog, but Go's view tool does
  not offer it until slice 3.
