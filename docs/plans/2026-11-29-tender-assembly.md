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
