# Tenders tab and tender assembly: implementation plan

Owner direction, 29 November 2026 (wireframe agreed in chat). The owner
approved this plan's direction and asked for it to be built without
further questions. Decisions taken here are marked **(decided)**. Builds
on `docs/plans/2026-11-26-tender-management.md` (the tender module,
live as ee4a6b6).

## 1. Outcome

A PM can run a tender in SiteWise without building anything else in it:

1. Open a project that has a name and an address and little else.
2. Procurement › **Tenders** › **+ New tender**: pick or name a package.
3. On the tender page:
   - fill in the project's name, address and client (the Profile's own
     fields);
   - choose the tender document (a SiteWise RFP or RFT, or their own Word
     or PDF file);
   - set the dates and the late switch;
   - add documents from the repository or drop them in;
   - name the firms.
4. Release.
5. The same page then runs the tender: summary strip, tenderers, queries,
   addenda, issued documents, submissions and history.

**Each thing is kept in one place (decided).**

- **The tender page** assembles and sends the tender.
- **The RFP or RFT** is only the document's words.

| Content | Lives on | The RFP / RFT shows |
|---|---|---|
| Project name, address, client | Profile (edited from either page) | Read from the Profile, as today |
| Scope by stage, terms, allowances, returnables, fee schedule, contact, reference | RFP / RFT | Edited there, as today |
| Transmittal (documents the firms download) | **Tender** | Printed list, read-only, "Change on the tender" |
| Closing date and time, questions close, late switch | **Tender** | Not printed (see 4.3); the invitation and the link page state them |
| Firms | **Tender** | Not shown |
| Issue | RFP / RFT becomes **Finalise revision**; **Release** is on the tender | |
| Queries, addenda, lodged tenders, close-out | Tender | Not shown |

**Why this serves the product.**

- **Time to decision.** One page from nothing to released; no detour
  through a fully specified RFP.
- **Answer trust.** No value has two homes, so the RFP and the invitation
  can never disagree.
- **Filing speed.** A dropped file is filed exactly as a drop on the
  Documents panel is.

**Lane.** A, product core, for tender records and what a firm may
download. C for the guest download rule, which changes what a link
admits.

## 2. What is already built and stays

- **Release by link.**
  - `QueueOutboundSet`, one TR number per firm.
  - Sealed lodging and held figures (082, 083).
  - The late switch.
- **Queries, addenda and close-out.**
  - Queries (TQ-n, 085, 086).
  - Addenda with acknowledgements (084).
  - Close-out letters and the tender record PDF (087).
- **The Tender sheet** (`web/src/TenderSheet.tsx`, `GET …/packages/{pkg}/tender`).
- **The transmittal picker:** select documents in the right-hand
  repository, then "Update transmittal" (`TransmittalSelection`,
  `web/src/RfpTransmittal.tsx`, wired from `Project.tsx`). The tender page
  reuses it unchanged.
- **Upload:** `api.upload` (`POST /projects/{id}/files`), which files as
  a drop does.
- **Profile writes:** `profileApi.set` and `profileApi.setSite`. The
  project name is the project's own rename.

## 3. Model

Migration **095_tender_assembly.sql**. `package_tenders` is already
captured by `capture_change`, so Undo covers every new column.

| Column | Meaning |
|---|---|
| `document_ids uuid[] NOT NULL DEFAULT '{}'` | The transmittal being assembled. At most `GuestMaxDocuments`. |
| `request_document_id uuid` | The PM's own tender document (a document on this project), or null. |
| `questions_close date` | The PM's questions close, or null (SiteWise's default applies, as today). |
| `released_document_ids uuid[]` | What Release froze: the transmittal plus the own tender document. Null before Release. |

The tender document is:

- `request_document_id` when it is set (**own**);
- else the package's SiteWise RFP or RFT (**report**), as today.

### Backfill (in 095, one statement each)

1. Insert a `package_tenders` row for every live package that has an
   `rfp`/`rft` report and no row yet.
2. `document_ids`:
   - from the newest draft version's `transmittal` setting
     (`report_settings`), else from the newest issued version's
     `rfp:project:information` block `basis.document_ids`;
   - only where the row's list is empty.
3. `questions_close`: from the newest draft's `field:questions_close`,
   where the PM set it.
4. `closes_at`:
   - only where `closes_at` is null, the tender is not released and
     `closes_set` is false;
   - from the newest draft's (else issued version's) `field:closes` at
     17:00 Sydney, with `closes_set = true`;
   - this is the proposed closing Release would have pre-filled.
5. `released_document_ids`: for released tenders, from the newest issued
   version's transmittal at or before `released_at`.

A Go test runs the migration's statements against seeded rows. It checks
that every released tender keeps exactly the documents its firms could
download before.

## 4. Behaviour

### 4.1 Store and routes (all Go, no Jev, no model)

**`PATCH /projects/{id}/packages/{pkg}/tender`** (exists) gains:

- `document_ids` (the whole list);
- `request` (`{"kind":"document","document_id":…}`, `{"kind":"report"}`
  or null);
- `questions_close`.

It keeps its version check. Each id must be a non-deleted document on
this project and org. It refuses:

- a commercial document (`CommercialDocumentError`, as Release does);
- a sealed tender;
- any change after Release (`ErrTenderReleased`: documents go out as an
  addendum).

The own tender document must be in the project and not commercial. It is
listed first on the link page and need not also be in `document_ids`.

**`POST /projects/{id}/tenders`** (new) takes one of:

- `{package_id}` (an existing live package);
- `{discipline_id}` (makes the row, as `procurement/rows` does);
- `{title, kind}` (a package with the PM's own title; `kind` is `works`
  or `services`, defaulting to works).

It makes the tender row (idempotent per package) and returns the package
and tender. It is classed in `internal/httpapi/ops_routes.go`, as is the
widened PATCH.

**`tenderStates`** (`internal/store/tender_release.go`):

- `issued` (has a tender document) is true when `request_document_id` is
  set, or the report is issued, as today.
- `DocumentIDs` in the particulars come from the tender row. After
  Release they come from `released_document_ids`.
- The particulars gain `request_kind` (`document`/`report`) and
  `request_document` (id and title).
- `questions_close` comes from the tender row, falling back to the
  default.
- The validity and contact still come from the issued RFP's fields. With
  an own document, the contact is the releasing user's name and the
  validity is unknown.

**The release check gains these blockers:**

- "Choose the tender document." when there is no own document and no
  report.
- "Finalise RFT Civil first." when the request is the report and it has
  no issued revision. This replaces "Issue the RFP or RFT first."
- "RFT Civil issue 2 lists other documents. Finalise a new revision, or
  put the list back." when the request is the report and its newest
  revision's printed transmittal differs from the tender's list.
- "Wait for X to finish filing." for any listed document not yet filed.

**Release** freezes `released_document_ids` in its transaction.

**`PackageTender`** (board, Attention, Tenders tab) gains:

- `request_kind`, `request_title` and `request_id`;
- `addenda` (issued count) and `queries` / `queries_open`, read in the
  same snapshot;
- `has_tender` (a row exists), so the Tenders tab lists packages with a
  tender row or a request.

### 4.2 The firm's link (lane C)

**`GuestDocumentFile`** for a package link admits:

- before Release: an issued revision's transmittal, as today. A
  pre-Release share link keeps working, and a draft list never leaks.
- after Release: `released_document_ids` (including the own tender
  document), plus the issued revisions' transmittals (identical by the
  release check, kept for links made before 095), plus issued addenda
  documents.

The commercial and sealed backstops stay last, unchanged.

**`GuestPage`** for a package link:

- **Title:** the report's title, or with an own document, "<package>
  tender" (or "<package> request for proposal" for a services package).
- **Issues:** none with an own document.
- **Documents:** the released list after Release, the own tender document
  first and marked "Tender document"; before Release, as today.
- **Quote box words:** `rft` or `rfp` from the package kind when there is
  no report.
- **Questions close:** shown beside the closing.

`grantReport` and `packageTenderReport` tolerate a package with no
report. A link to a package with neither a report nor a release is
refused as today (`ErrGuestGone`).

**Release making links:** the "missing link" path must not require a
report.

Tests:

- one per rule above;
- a wrong org's document id in `document_ids`, refused;
- a draft list id requested by a released link before and after a PATCH;
- a document added after Release, refused until an addendum lists it.

### 4.3 The RFP / RFT

**Resolver** (`internal/rfp/resolve.go`, `sections.go`):

- The transmittal block prints the tender's `document_ids` (or
  `released_document_ids`), not the `transmittal` setting.
- The issue-dates block no longer prints the closing or the questions
  close. **(decided:** a printed date could go stale before Release; the
  closing term already points to the invitation, and the invitation and
  link page state both).
- `ref`, `issued`, `contact` and `start_by` stay.

**Settings route:**

- Writes of `transmittal`, `field:closes` and `field:questions_close` are
  refused with `moved_to_tender` (HTTP 409) and the words "Set this on the
  tender."
- The knowledge templates drop `closes` and `questions_close` from the
  `issue` group's fields. They stay `status: draft`, and
  `tools/check_knowledge.py` must pass.

**Screen:**

- The transmittal section shows `RfpTransmittal` with no selection
  buttons and a "Change on the tender" action that opens the Tender page.
- `RfpReleaseDates` loses the two dates.
- The section head reads **Finalise**, the button **Finalise revision**,
  and the copy "Finalising freezes this revision's wording and PDF. Send
  it from the tender page."
- **The unreviewed message** reads: "SiteWise's wording for this
  discipline is still a draft until the owner marks it reviewed. To
  tender now, use your own document on the tender page." It comes with an
  "Open the tender" action.

**The RFI sheet** keeps its own transmittal. It is a different record and
is untouched.

### 4.4 Procurement: the Tenders tab

`Procurement.tsx` `TABS` becomes Consultants | Trades | **Tenders**.

**The Tenders tab** lists every live package with a tender row or a
request, in the uniform table (`cost-tables.css`):

- Package; Document (link to the RFP/RFT, or opens the own file);
  Status (the existing status chip words);
- Released; Closes (with "· n days"); Firms;
- Lodged ("n held" while held, "n · m late"); Queries ("n · m open");
  Addenda.

A row opens the Tender page. An empty state says what a tender is and
offers + New tender.

**+ New tender** is the ground-line primary action on the Tenders tab.
It opens a `ConfirmDialog`:

- "Package": the live packages not yet released, the catalogue's
  disciplines, or a typed title, with a works/services choice for a typed
  one.
- The button "Create tender" runs `POST /tenders`, then opens the Tender
  page.

Consultants and Trades are unchanged. Their tender cell still opens the
Tender page, and once a tender row exists the cell shows its status
words, even before the RFT is finalised.

### 4.5 The Tender page (`TenderSheet.tsx`)

**Before Release (Draft or Ready)**, the assembly bands come in this
order, then **Release** as the primary action:

1. **Project:**
   - name (the project's rename);
   - site address (`profileApi.setSite`);
   - client (`profileApi.set("proj.client")`);
   - "Open Profile". Values typed here are the Profile's.
2. **Tender:**
   - tender document (a select: the package's RFP/RFT with its state,
     "Finalised issue 2" or "Draft: finalise it first", or "Your own
     document", which picks one of the listed documents or a drop);
   - release (shows "On Release");
   - questions close (date, default shown);
   - closes (date and time, 5:00 pm, optional);
   - accept late (switch).

   Each field writes `PATCH …/tender` on change, with the existing
   version and Undo.
3. **Documents** (the transmittal):
   - the table (number, title, rev, date, discipline);
   - "Select in Documents" and "Add selected from Documents" (the
     `TransmittalSelection` buttons);
   - a drop zone that uploads through `api.upload` and adds each new
     document to the list, with progress per file, 200 MB cap per file
     as the guest page has;
   - remove per row.
4. **Tenderers:** the existing band, with "+ Add firm" using the existing
   invited-firms route, and email editable in its cell.
5. **Release check:** the blockers as a list, each with its action, as
   the RFP Issue band lists its blockers.

**After Release:**

- A **summary strip** under the head: Status, Released, Closes (n days,
  late accepted or not), Lodged n of m (sealed until closing), Queries
  (n, m to answer), Addenda (n, acknowledged x of y).
- Then the existing bands, plus **Issued documents** (the frozen list,
  read-only, the tender document marked) between Addenda and History.

The Release dialog keeps its checks. It pre-fills from the page and no
longer edits the closing itself; the closing is on the page.

### 4.6 Chat

- `POST /tenders` and the widened PATCH are operations (classed), so
  chat can start a tender and set its documents, dates and document
  choice, each with Undo. A date must be in the user's message, as every
  date is.
- Release stays a dialog chat opens filled in and never presses.
- The `view` tool's `tender` dialog already opens the page. It gains
  `tenders` to show the tab.

### 4.7 Speed

| Path | Budget p50 / p90 ms | Bench row |
|---|---|---|
| `PATCH …/tender` with 40 documents | 100 / 250 | `tender_edit_record` (exists) |
| `POST /tenders` | 100 / 250 | `tender_edit_record` |
| Tender sheet read | 100 / 250 | `tender_sheet` (exists) |
| Procurement board with counts | 150 / 300 | `procurement_board` (exists) |
| Guest page / download | unchanged | `guest_open` |

## 5. Slices

1. **Model and rules.**
   - Migration 095 and its backfill test.
   - Store and routes (4.1), guest rules (4.2), resolver and settings
     (4.3, Go side), the knowledge field moves.
   - Go tests, and `TestTenderJourney` gains an own-document run.
2. **Screens.**
   - The Tenders tab, New tender, the assembly bands, the summary strip
     and Issued documents.
   - The RFP's read-only transmittal, Finalise, and the message.
   - vitest where logic lives.
   - A Playwright spec `web/tests/tender-assembly.spec.ts`: a thin project
     → Tenders → New tender → project fields → own document by drop → add
     from Documents → firm → Release → strip.
   - Update the specs that drive the RFP transmittal and dates.
3. **Chat, docs, review.**
   - Operations and the view's `tenders`.
   - Bench rows.
   - `AGENTS.md` and `PRODUCT.md` lines.
   - A whole-branch review (correctness plus security on 4.2), fixes, and
     the layer 3 live harness re-run with one own-document package.

## 6. Out of scope

- Tenderer accounts.
- Emailing documents.
- Editing an own tender document's words.
- Marking RFP knowledge reviewed (owner only, F55).
- Changing project creation.
- Moving the RFP's terms.

## 7. Edge cases

- **A document deleted** after it was listed: it drops off the draft
  list's display with "Removed from Documents". Release blocks until the
  list is fixed. After Release, the guest download is already
  `ErrNotFound`.
- **The own tender document** is also in `document_ids`: listed once.
- **A package combined into a group** after a tender row exists: the
  tender stays on the member until Release. The group's own tender is
  separate, and the existing combine rules apply.
- **An RFP finalised, then the list changed:** this is the Release
  blocker in 4.1.
- **A released tender:** every assembly write is refused (409
  `tender_released`); documents go out by addendum.
- **A wrong org or project in any id:** 404, as every route does.

## Progress

- **Slice 1 (model and rules), built 29 November 2026 on branch
  `tender/assembly`, not merged.**
  - Migration 095 (`internal/db/migrations/095_tender_assembly.sql`) and
    its backfill test (`internal/db/migrate_tender_assembly_test.go`, which
    runs 001 to 094 in its own schema, seeds the pre-095 shapes, runs 095
    twice).
  - Store: `internal/store/tender_assembly.go` (assembly, document
    blockers, `CreateTender`, the RFP's tender transmittal);
    `tenderStates`, `SetTender`, `ReleaseTender` and `PackageTender` in
    `tender_release.go`; the guest rules in `guest.go`; the RFP draft is
    rebuilt when the tender's list changes (`rebuildTenderRFPs`,
    `report_rfp.go`); `createPackageTx` and `createDisciplinePackageTx`
    split out of `packages.go` so `POST /tenders` is one transaction.
  - Routes: `POST /projects/{id}/tenders` (pending operation,
    procurement) and the widened `PATCH …/tender`; RFP settings
    `transmittal`, `field:closes`, `field:questions_close` refused with
    409 `moved_to_tender`.
  - RFP: the issue-dates block prints the release date only; the
    skeletons drop `closes` and `questions_close` (still `status: draft`),
    and the questions term points to the invitation.
  - Tests: `internal/httpapi/tender_assembly_test.go` (own document, wrong
    org, draft list before and after Release, a document added after
    Release refused until an addendum lists it, the report-list mismatch
    blocker), `report_transmittal_test.go` rewritten for the tender's
    list, and `TestTenderJourney` stage 21 (an own-document tender
    released and lodged).
  - Web: only the TypeScript types (`tenderPeriodApi.ts`,
    `GuestPage.tsx`); the screens are slice 2.
  - Results (29 November 2026, shared `sitewise_test`, `-p 1`):
    `internal/rfp`, `internal/db`, `internal/latency` pass;
    `internal/store` passes but for `TestTaxInvoiceLinkRuleCases`, which
    also fails intermittently on a clean checkout of main;
    `internal/httpapi` passes but for the known `TestTransmittalPools` and
    `TestTransmittalFromAndGlobalCap` (the day's mail pool) and, once,
    `TestMailBudgets` (`mail_inbound_accept` p50, passed on re-run).
    `go vet ./...`, `go build ./...`, `npx tsc --noEmit` and
    `tools/check_knowledge.py` pass. Budgets: tender_sheet p50 3.3 ms /
    p90 6.9 ms, tender_edit_record 3.9 / 8.0 ms, tender_release 76 / 179 ms.
  - Left for slice 2 and 3: the screens (Tenders tab, New tender, the
    assembly bands, the strip, Issued documents, the RFP's read-only
    transmittal and Finalise); chat operations for `POST /tenders` and the
    widened PATCH fields (the route is classed pending); the bench row for
    PATCH with 40 documents.

- **Slice 2 (screens), built 29 November 2026 on branch
  `tender/assembly`, not merged.**
  - Procurement: Consultants | Trades | **Tenders** (`Procurement.tsx`,
    `TendersTab.tsx`). The tab lists every live package (a combined
    member's tender is its group's) with a tender row or a tender
    document, from the board's tender figures; a row opens the Tender
    page; the Document cell opens the RFP or RFT, or the own file. The
    empty state says what a tender is. **+ New tender** is the tab's
    ground-line action; its `ConfirmDialog` offers live packages not yet
    released, catalogue disciplines with no row, or a typed title with
    works or services, and calls `POST /tenders`.
  - The Consultants and Trades tender cell reads "Draft" once a tender row
    exists (`cellWords`).
  - The Tender page (`TenderSheet.tsx`, bands in `TenderBands.tsx`, pure
    logic in `tenderAssembly.ts`): before Release, Project (project
    rename, `profileApi.setSite`, `profileApi.set("proj.client")`, Open
    Profile), Tender (tender document select, Your document with
    Upload…, On Release, questions close with its default, closing date
    and time, the late switch), Documents (Select in Documents, Add
    selected from Documents, a drop zone filing through `api.upload` with
    progress per file and the 200 MB cap, Remove per row), Tenderers with
    + Add firm (the invited-firms route), and the Release check (Go's
    blockers, each with its action). After Release: the summary strip
    and Issued documents. The Release dialog shows the page's closing and
    late switch read-only and sends them as before.
  - RFP / RFT: the transmittal is read-only with **Change on the tender**
    (`RfpTransmittal` `onChangeOnTender`; the RFI sheet keeps its
    buttons); the dates group shows what the knowledge left (release
    date); the band reads **Finalise**, the button **Finalise revision**,
    with the plan's copy; `unreviewed_clauses` and `moved_to_tender` show
    the plan's words with **Open the tender**; the draft-rules note also
    offers it.
  - Chat: the browser registers a `tenders` dialog that shows the tab.
  - Tests: `web/src/tenderAssembly.test.ts` (18 cases);
    `web/tests/tender-assembly.spec.ts` (the thin-project journey and the
    RFP's read-only transmittal); specs updated for the page's closing,
    "Ready", Finalise and the tender's transmittal (`tender-sheet`,
    `tender-journey`, `rfp-editor`, `rfp-group`, `rfp-issue-blockers`,
    `rfp-allowances`, `hydraulic-rfp`). Evidence:
    `docs/evidence/2026-11-29-tender-assembly.md`.
  - Left for slice 3: chat operations for `POST /tenders` and the widened
    PATCH (with change-log Undo), `tenders` in Go's view tool, the bench
    row for PATCH with 40 documents, `AGENTS.md` and `PRODUCT.md`, the
    whole-branch review and the live harness re-run.

- **Slice 3 (layout, chat, bench, docs), built 29 November 2026 on branch
  `tender/assembly`, not merged.**
  - Layout (from the slice 2 screenshots): the Tenders tab wraps its cells
    with short dates ("29 Nov", "11 Dec, 5 pm"); the Tender page wears
    `PanelHead` (breadcrumb, title and chips, the one ground-line action
    and the three dots on the title's row); the firms' table keeps Decline
    whole; at 390 px field notes wrap and the page's tables scroll in their
    band; date and time fields show focus. Screenshots re-taken, plus
    `05-narrow-dark.png`; `tender-assembly` gains a 390 px, dark and
    keyboard-only test and layout assertions.
  - Chat: `procurement.start_tender` (POST /tenders) and the widened
    `procurement.set_tender` (questions close as a date figure, tender
    document, the whole list or adds and removes) are operations with the
    change log's Undo; `POST /tenders` left `pendingOperation`. The
    screen's PATCH records its own change and answers with `change_id`;
    the Tender page's Undo is the change log's. An undo of a tender row
    reprints its RFP or RFT draft (`refreshTenderAfterUndo`). The view
    tool shows `tenders`; `Chat.tsx` opens the tab.
  - Bench: `TestTenderAssemblyBudgets` holds PATCH with 40 documents, the
    own document chosen, POST /tenders and the sheet with 40 listed to
    `tender_edit_record` and `tender_sheet` (p50 5.1 ms / p90 6.5 ms and
    2.6 / 2.9 ms against 100 / 250 ms).
  - `AGENTS.md` (Tenders paragraph and the surface list) and `PRODUCT.md`
    (Procurement's Tenders tab and the Tender page).
  - Tests: `internal/httpapi/tender_assembly_chat_test.go`,
    `tender_assembly_budget_test.go`; `tenderTime.test.ts`,
    `tenderAssembly.test.ts`; Playwright `tender-assembly` (3 tests, Undo
    pressed), heading levels in `tender-sheet`, `tender-journey`.
    Evidence: `docs/evidence/2026-11-29-tender-assembly.md`, "Slice 3".
  - Results (29 November 2026, shared `sitewise_test`, `go test -count=1
    -p 1 ./...`): 44 packages pass; `internal/httpapi` fails only the known
    `TestTransmittalPools` and `TestTransmittalFromAndGlobalCap`;
    `internal/store` only `TestTaxInvoiceLinkRuleCases`, which passed on
    re-run; `internal/knowledge`'s `TestSkeletonFieldGroups` still expected
    `closes` in the RFP's issue group (slice 1 moved it to the tender and
    did not run that package): it now asserts the closing and the questions
    close are not RFP fields, and passes. Web: `tsc`, `npm run build`,
    vitest 305 passed and the 3 known `program/engine.test.ts` fails;
    Playwright `tender-assembly tender-sheet rfp-editor rfp-issue-blockers
    tender-journey` 13 passed.
  - Left: the whole-branch review (correctness, and security on 4.2) and
    the layer 3 live harness re-run with an own-document package.

- **Review fixes, 29 November 2026** (an independent review of
  6f1d769..HEAD; each with a test):
  - C1: 095 step 2 read `e->>'id'`, but the saved transmittal is
    `json.Marshal([]reports.BriefValue)` (`"ID"`): every draft list was
    lost, and an empty array never fell back. It reads both, and falls back
    to the issue's list when the draft's names none. The backfill test
    seeds the setting through `reports.BriefValue`. 095 edited in place
    (not deployed).
  - M1 to M3: 095 chooses the RFP or RFT as `tenderStates` does (an issue
    first), gives combined members no row, and leaves
    `released_document_ids` NULL with no issue before Release.
  - I4: after Release a firm's link admits only `released_document_ids`
    and issued addenda's documents; 095 step 5 freezes the union of the
    transmittals issued at or before Release, so a pre-095 link keeps what
    it had.
  - I1: Release waits only for a listed document still filing; a drawing
    set split into sheets blocks with "X was split into sheets; list its
    sheets instead." and the Documents band offers "Use its sheets"; a
    file stored but not filed goes (a listed send admits it, never a
    firm's held upload, which blocks). The band reads every stored
    document with its state, never "Removed" for one not filed.
  - I2: a document on a tender is not a proposal: the filing hook skips it,
    and SetTender marks not_proposal a submission the reader opened that
    nobody placed, captured in the tender's change (096) so Undo puts it
    back. A placed quote stays commercial.
  - I3: dates write on blur or Enter and stay open while saving; Go refuses
    a questions close before today or after the closing.
  - M4: the own tender document stays on the list through later writes,
    screen and chat. M5: the page's writes queue, and a version conflict
    re-reads and retries once. M6: chat's "none"/"default" questions close
    names no figure. M7: only a package's RFP or RFT refuses the moved
    settings.
  - Results: `go test -count=1 -p 1 ./internal/db ./internal/store
    ./internal/httpapi ./internal/rfp ./internal/latency`: db, rfp,
    latency pass; httpapi fails only the known `TestTransmittalPools` and
    `TestTransmittalFromAndGlobalCap`; store only `TestTaxInvoiceLinkRuleCases`
    (1 pass in 3 isolated re-runs, flaky as on main). `go vet`,
    `check_knowledge.py` pass. Web: `tsc`, build, vitest 309 passed with the
    3 known engine fails; Playwright `tender-assembly tender-sheet
    rfp-editor rfp-issue-blockers tender-journey` 13 passed.

- **F62 fixed, 29 November 2026** (from the layer 3 live run,
  `docs/evidence/2026-11-29-tender-assembly-live.md`): filing read the
  PM's own RFT as `kind=commercial` (Jev, amber 0.87) and Release blocked
  it as a fee proposal. A tender's own tender document is now commercial
  only on a kind the PM set or a placed submission, inside the one rule
  (`commercialDocSQL`), so Release, the PATCH, the link page and the
  download agree. A listed document read as commercial by SiteWise still
  blocks, with words that say to correct its kind or take it off. The
  PATCH checks with the row written. Test
  `TestTenderOwnDocumentReadAsCommercial`; the harness workaround is gone.

## Deviations

- **`tender_released`** is sent as the `X-Error-Code` header on a plain
  text 409, not a JSON body: every tender route answers in plain words
  the screen shows as they are (`api.ts` shows the body text).
- **The proposed closing** is backfilled only when its date is still to
  come; a past one would be refused by Release anyway. The
  `closes_state` value `proposed` no longer arises (the type keeps it).
- **The questions close** is also backfilled from the newest issue's
  settings when there is no draft (an issued RFT has none until it is
  refreshed); the plan named the draft only.
- **A draft list set before 095** that was the RFP's default (every
  drawing and report, no setting) is not carried: only a saved
  transmittal setting, else the newest issue's printed list.
- **Duplicate ids** in `document_ids` are folded into one, not refused.
- **A refreshed RFP draft** prints its documents as they read now (the
  old setting froze each row's identity until it was set again); an
  issued revision is frozen as before.
- **The own document's contact** is the releasing user's email: users
  have no name field.
- **The questions term** of both skeletons is reworded to point to the
  invitation (its `{field:questions_close}` slot is gone), and it now
  always prints. It stays `status: draft` for the owner's review.
- **Undo on the Tender page is a reverse write** (slice 2): `PATCH
  …/tender` returns no change id, so each field's Undo writes the values
  it replaced at the tender's new version. The change log's Undo comes
  with slice 3's operations.
- **"Ready", not "Issued"** (slice 2): the status chip and the Tenders tab
  read Draft, Ready, Out to tender, Closed, Awarded; "issued" now means a
  tender document is chosen, not that an RFP was issued.
- **Before Release the Particulars and Addenda bands are hidden** (slice
  2): the assembly bands carry the same facts; Queries and History stay.
- **The RFP's state in the Tender document select** shows only while the
  RFP is the tender document: with an own document chosen the sheet's
  particulars carry no issue number.
- **The own tender document** is chosen from the documents already on the
  list, or by Upload… beside it; a drop goes on the Documents band.
- **Opening an RFP no longer selects its documents in the repository**:
  the list is the tender's and is changed there.
- **"acknowledged x of y"** counts each tender that came after an addendum
  against that addendum (Go's `to_check` or `acknowledged`).
- **The Tenders tab** uses the Procurement table's grammar
  (`procurement-table tenders-table`, 1000 px minimum, scrolling inside
  its panel) rather than the cost grid's classes.
- **The Project band reads the whole profile** (`GET /profile`) for the
  client field; it is read once per page open.
- **The `tenders` chat dialog** is registered in the browser only; Go's
  view tool learns the name in slice 3.
- **Firms and Lodged are one column** on the Tenders tab (slice 3): "1
  invited" before Release, "0 of 1 held", "3 of 3 lodged · 1 late" after.
  Nine one-word heads at the one head size could not fit the panel.
- **The Tenders tab's least width is about 650 px** (slice 3): it reads
  whole in the panel beside the documents on a 1600 px screen (about
  750 px); on a 1440 px screen (a 590 px panel) it scrolls inside its own
  panel. The heads keep the shared head size; their tracking is the cost
  grid's (.03em).
- **The Tender page's heading is level 1** (`PanelHead`), as the Register
  sheet's is; the specs that looked for level 2 look for level 1.
- **A tender that makes a new package waits for the click in chat**
  (slice 3): packages carry no capture trigger, so Undo would take the
  tender row and leave the package. On a live package it applies at once.
- **No new bench row** (slice 3): plan 4.7 names `tender_edit_record` and
  `tender_sheet` for the 40-document PATCH, POST /tenders and the sheet;
  `TestTenderAssemblyBudgets` holds them there, so `gate_test.go` is
  unchanged.
- **The screen's PATCH answers `change_id` only when a row moved**: a
  write that changed nothing records no change and offers no Undo.
- **The upload marker is the tender's list** (review I2): no flag on the
  upload route. The page lists a file it uploads in the same moment, before
  its filing ends, and the filing hook skips any document a tender lists or
  names as its tender document; when the reader got there first, listing
  it marks the reader's opening not_proposal. A document Jev filed as
  kind "commercial" stays commercial: the PM corrects its kind in
  Documents.
- **096, not 095, captures the not_proposal move** (review I2): the shared
  test database already holds 095, so the trigger is a migration of its
  own; 095's backfill test applies nothing after 095.
- **An addendum still sends filed documents only** (review I1): a file
  stored but not filed goes with Release's list, and the addendum picker
  lists filed documents.
- **Procurement is one page; the Tenders tab is gone** (owner, 29 Nov
  2026, after reviewing the built page). Procurement shows a Consultants
  table and a Trades table on one page, each Name | RFP or RFT | Firm 1 to
  3 | Evaluation | bin. The name opens the package's Tender page (any
  package: the sheet reads with no tender row, and the first write makes
  it). The RFP or RFT cell opens the document and carries one muted line,
  only where the tender stands (Draft, Not released, Released, Closed;
  `docLine`), with no dates or counts. Prices / Compare / Review is
  renamed Evaluation, shown once a quote is in, and stays after award;
  the awarded firm keeps its green tick. New tender moved to the three
  dots (it still starts a tender on the PM's own title). Chat's "tenders"
  dialog shows the table. The Tenders tab's cell helpers (`firmsWords`,
  `queriesWords`, `listsTender`, `cellWords`) went with it.
- **The Tender page reads Tender, Tenderers, then Documents, with no
  Questions close row** (owner, 29 Nov 2026). The tender keeps SiteWise's
  default (7 working days before closing) and chat can still set it. Its
  fields edit as the Profile card's do: ruled rows, no box of their own,
  the whole value cell outlined square while edited. After "Add selected
  from Documents" the list scrolls into view; it had been adding the
  documents below the screen's edge, so it looked as if nothing happened.
