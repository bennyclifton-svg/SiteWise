# Tender management: implementation plan

Date: 26 November 2026. Status: plan for the owner's review. Nothing is
built. It develops `2026-11-26-SiteWise Tender Management Product Brief.md`
(the brief) against the tree on `main` at `d9e371b`, and replaces the
brief's "What is new" table and its slices. Where the two disagree, this
plan holds, and where this plan disagrees with the tree, the tree wins.

**Owner answers, 26 November 2026.** Recorded in section 9; they change
sections 3 to 7 as now worded.

- Late tenders: a switch per package, **on by default** ("Accept late
  tenders"). On, a late tender is taken, flagged Late and compared like any
  other, with no admit step. Off, the link refuses after closing.
- Closing: nominated at Release, date and time. The date may be left
  blank and Release still goes; the package then has no closing and
  nothing is late. The time defaults to 5:00 pm. Sydney time.
- Tenders may be lodged at any time before closing. Remove friction.
- Probity: once a tender is lodged, its figures are held until closing.
  Nobody sees them, and nobody (PM, chat, Undo) changes them, until the
  package closes.
- Delivery: release by link, not by attachment. The firm downloads the
  whole package from its page and uploads its tender by drag and drop on
  that page, because tenders and tender packages are often too big for
  email.
- Everything else: the plan's recommendations.

Read first: `AGENTS.md`; the brief; `docs/plans/2026-11-17-guest-access.md`,
"In one page" (the link model and its owner decisions 2, 4, 6 and 8, which
this plan changes); `docs/plans/2026-11-17-correspondence-transmittals.md`,
"In one page" (the send path).

Lanes: A for closing, receipt, late, addenda and acknowledgement (records a
PM trusts). C for Release, addendum sends and every change to the guest
link and its page. B for the Tender sheet's layout and words.

## 1. Outcome

A PM issues the Roofing RFT and opens its Tender sheet from the Procurement
row. The closing time is already there, read from the issued RFT. Every
invited firm shows with its contact email; one has none and is marked.
The PM adds the email on the firm, presses Release and confirms. Each firm
gets its own email with the RFT, the transmittal and its own link. Over the
next two weeks the sheet shows who opened the link, the queries asked, the
two addenda issued and who has seen each. Until 5 pm on closing day no
tender's figures can be seen or changed. At 5 pm the package shows Closed.
Three tenders came in on time; a fourth came at 5:07 pm and is compared
with the others, flagged Late. The PM opens the prices,
compares, awards, and sends the award letter and three unsuccessful
notices, each opened filled in. One PDF records the whole tender.

Why it earns its place: **time to decision** (the tender period stops
living in the PM's inbox, and Attention says what is due); **answer
trust** (closing, receipt and late are the server's, every addendum reaches
every firm, nothing issued changes). **Filing speed** is untouched: a
tender is filed as a dropped quote is today.

## 2. How a firm submits a tender today (the owner's question)

Checked in the tree, not assumed.

- **There is no tenderer login, by design.** The guest plan chose a link
  with no account (owner decision 1, 17 November): a firm in `users` or
  `memberships` would pass `memberSession` and open every project in the
  host's organisation. The correspondence plan (sections 6 and 18) brings
  outside accounts in its slice 3, which is not built.
- **A firm submits through its own link.** On an invited firm's cell
  (`InvitedFirm`, `web/src/Procurement.tsx:598`) the PM presses the link
  button, which appears once the RFT is issued, and creates a link
  (`ShareDialog`, 21 days by default, `GuestDefaultPackageDays` in
  `internal/store/guest.go:31`). The PM copies it into their own email or
  presses "Email it…", which opens Send filled in. The firm opens `/g`, sees
  only the issued RFT and its transmittal documents, downloads them, and
  drops its tender (PDF, Word or Excel, up to 50 MB) in "Your quote". It
  lands on that firm's cell, is filed and read exactly as a PM drop is, and
  the page lists "Received file, date". The PM's cell moves to "link
  opened" and then to the firm's total.
- **Emailing back still works, by hand.** A firm that replies by email
  reaches the PM's own mailbox (Reply-To is the PM). The PM drags the
  attachment onto the firm's cell. Project email intake is **off on the
  live server** (`docs/deployment.md`: `SITEWISE_MAIL_IN_DOMAIN` and the
  signing key are not set), so an emailed tender is never filed by itself.
- **What is missing.** Nothing sends the link to every firm at once. A
  quote is refused only after award (`ErrGuestAwarded`); nothing tests it
  against a closing time, and the page has no closing time to show. The
  link expires 21 days after it was made, whatever the closing date. The
  cell shows the received date, not the time.

So the answer for version one: firms drop their tender on their link page,
with no account. Email stays a fallback the PM files by hand until intake
is switched on.

## 3. Review of the brief

The brief is sound and mostly right about the tree. The corrections below
change the build; the rest of the brief stands.

### 3.1 Claims checked against the tree

| Brief says | Tree says | Effect |
|---|---|---|
| Invitations need a contact email | `firms` already holds `contact`, `email` and `phone` (`Firm`, `internal/store/submissions.go:59`) | No invitation column. Release reads the firm's email; the sheet edits the firm |
| New table `package_addenda` | A payment schedule is already a `reports` row of its own kind, one per claim, with a frozen issue and PDF (migration 073). The guest page already lists a report's issues and serves their PDFs (`GuestIssueFile`) | An addendum is a report of kind `addendum` on the package. No new table for the document |
| Package fields: closing time, released at, closed at | Closed is derivable: now is past the closing time | Two columns, not three: `tender_closes_at`, `tender_released_at` |
| Receipt has no time stamp | `submissions.created_at` is the server's time already; the card shows the date only (`FirmCard.ReceivedOn`) | No new receipt column; show the minute, and snapshot the closing time at receipt (3.3) |
| Firm statuses include Withdrawn | `submissions.status` already allows `withdrawn`, `superseded` and `unsuccessful`; Award sets `unsuccessful` (`internal/store/awards.go:642`) | Reuse. Only Declined is new |
| More than three firms is an open question | The row already shows three cells and "+n more" in the third (`Procurement.tsx:551`) | Settled by the tree. The sheet lists every firm |
| Release needs only sending, which is on | True. But `QueueOutbound` (`internal/store/mail_send.go:98`) queues one message in its own transaction, and `Outbound` has `PackageID` but no `FirmID` (the column exists on `mail_messages`, migration 076) | Release needs one transaction over N messages and N links (5.2), and `Outbound` gains `FirmID` |
| Each firm's link is made at Release | Links exist and are made by hand, one at a time, with a 21-day life | Release makes the missing links; their life follows the tender (decision D5) |
| `ConfirmDialog` for the dialogs | Exists (`web/src/ConfirmDialog.tsx`); Send and Share are built on it | As the brief says |
| Intake status open | Off on live (`docs/deployment.md`) | Slice 4 must not depend on it (3.4) |

### 3.2 What the brief gets right

The five jobs, the eight rules, "statuses are worked out, never typed",
"only the PM's press sends", one sheet with no new nav entry, no new Jev
call on any screen, and building slices 1 to 3 without inbound mail.

### 3.3 Where the brief is thin

1. **The closing time has two homes.** The RFT's `closes` field is a date
   (`knowledge/rfp/skeleton-works.yaml:15`, `skeleton.yaml:190`) and is
   printed in the issued document; the brief adds a package column set at
   Release. The two can disagree. Owner answer: the closing is nominated
   at Release, so the package column governs. Release pre-fills the date
   from the issued RFT's `closes` when it has one and the time with 5:00
   pm; the PM may change either or clear the date. The Release email and
   the link page state the closing, and the RFT's closing term reads "as
   stated in your invitation", so a date nominated at Release never
   contradicts the printed document. `closes` becomes optional. Only an
   addendum changes the closing afterwards.
2. **Time zone.** Every date in the tree is Sydney's
   (`Australia/Sydney` in `internal/invoices/read.go:892` and elsewhere).
   A Perth or Brisbane project closing at "2 pm" would close at the wrong
   hour. Version one prints the zone with the time and uses Sydney; a
   project zone from the Profile's state is decision D9.
3. **Late is judged against the closing time when the tender arrived.**
   An extension after a late tender must not make it on time, and the
   reverse. The submission keeps the closing time in force at receipt.
4. **A revised tender before closing.** A firm may lodge again before
   closing; the newer one stands and the older is `superseded` (a status
   that exists). After closing a second lodgement is Late like any other.
5. **Prices seen early.** A guest tender is read the moment it lands, so
   the PM would see its total on the board days before closing, then may
   still issue an addendum. That is the probity risk sealed opening exists
   for. Owner answer: held. The reading still runs on arrival (nothing
   waits at close), but until closing the board, the price table, chat's
   reads and the report show "Received 3:46 pm, held until closing", and
   every write to that tender's figures (line moves, splits, corrections,
   adds and subs, acceptance of its proposals, Undo of any of them) is
   refused. A package with no closing date holds nothing: there is no
   moment to release the figures at.
5a. **Large packages.** Send refuses more than 10 MB in total
   (`MailSendMaxBytes`, `internal/store/mail_send.go:20`), and a tender
   package of drawings is often far more. Release therefore attaches no
   documents: each email carries the transmittal sheet (the list of what
   is issued, as today) and the firm's link. The link page gains "Download
   all" (one zip streamed by Go's standard `archive/zip`, no dependency)
   beside each document's own download. A firm's upload today is 50 MB a
   file (`guestMaxQuote`, `internal/httpapi/guest.go:47`); on a package
   link out to tender it rises to 200 MB a file, several files allowed,
   counted against the host's storage as today.
6. **Questions need their own cut-off.** Good practice sets a last day for
   questions, so the last addendum can go out before the 5-working-day
   window. The RFT gains a "questions close" term, defaulting to 7 working
   days before closing (SiteWise's default, shown as such).
7. **The successful firm is left out of close-out.** The brief sends
   unsuccessful notices but not the letter of acceptance. Award already
   exists and appointment letters exist for consultants; close-out opens
   the award letter filled in as well, and only then the unsuccessful
   notices (the successful firm hears first).
8. **Validity can run out before award.** Closing plus `validity_days` is
   the last day an offer stands. Attention warns two working days ahead.
9. **Declined firms and addenda.** "Every firm on the package" should mean
   every firm not Declined. A firm that declined gets nothing further.
10. **A tender receipt record at close.** Even without sealed opening,
    practice records, at closing, which tenders were received and when.
    The Tender sheet shows it the moment the package closes, and the
    tender record PDF carries it. No second signatory in version one.
11. **The RFT omits three terms the brief relies on.** How to lodge (the
    link), what happens to late tenders, and who the one point of contact
    is. The RFT skeletons gain them (5.1), draft until the owner reviews.
12. **Thin competition.** Fewer than two conforming tenders at closing is
    worth a line in Attention, not a block.

### 3.4 Queries without email intake

The brief's slice 4 waits on intake, and intake is off. A query box on the
firm's link page carries queries now, through a path that already exists
for that firm and is already contained: the firm types a question, it lands
on the register as TQ-n with the firm, the package and the server's time,
and the PM answers it in the next addendum. This reverses one line of the
guest plan ("A guest answering an RFI or commenting … out of scope"), so it
is decision D3. Without it, the PM types phone and email queries in, as the
brief says, and matching emailed queries waits for intake.

### 3.5 Best-practice check of the workflow

Measured against the brief's own sources (NSW buy.nsw, Buying for
Victoria, NZ Government Procurement, AS 4120 as listed) and SiteWise's
tendering guide (`data/reference/clerk/data/seed/procurement-tendering-guide.md`):

| Practice | Brief | This plan |
|---|---|---|
| Same documents to all at once | Release | Release, one transaction |
| Closing date and time, lodgement method, late rule stated in the RFT | Partly (date only) | Time, lodgement and late terms added (3.3 items 1 and 11) |
| One point of contact | Rule 3 implies it | Contact term in the RFT; queries land in one place |
| Questions answered in writing to all, asker not named | Yes | Yes, plus a questions cut-off (3.3 item 6) |
| Numbered addenda, acknowledged | Yes | Yes |
| No late addendum without extension | Warn and offer 5 working days | Same |
| Receipt time-stamped; late rule stated in advance | Late decided by the PM | Server time; late taken or refused by the package's switch, stated in the RFT (D1) |
| Prices not seen or changed before close | Deferred | Held and frozen until closing (D7) |
| Conformance check before comparison | Addenda only | Addenda, late, and the existing returnables checks |
| Clarify in writing with one firm about its own tender | Yes | Yes, on that firm's thread |
| Accept inside validity | Not enforced | Attention warns (3.3 item 8) |
| Successful firm told first, then the rest | Unsuccessful only | Award letter first (3.3 item 7) |
| Record kept | Tender record PDF | Same, with the receipt record |

Left out, and right to leave out of version one: EOI and prequalification,
public tendering, weighted scoring, BAFO rounds, site visit bookings,
automatic reminders. A conflict-of-interest declaration by the evaluators
is good practice for public bodies; for a private select tender it is a
line in the tender record at most, and is not planned.

## 4. The model in one page

| Word | What it is | Where it lives |
|---|---|---|
| **Tender** | The period from Release to award on one package | `packages` (two new columns); everything else derived |
| **Tenderer** | An invited firm | `package_invitations` (new `declined_at`, `declined_reason`); its contact is the firm's |
| **Link** | The firm's page and drop box | `guest_grants`, as today, life set by the tender |
| **Release** | One transmittal per firm, sent together | `mail_messages` with `package_id` and `firm_id`, one TR number each |
| **Addendum** | A numbered, frozen notice to all tenderers | `reports`, kind `addendum`, on the package |
| **Query** | A tenderer's question | `project_delivery_items`, kind `tender_query`, with `package_id` |
| **Tender** (the document) | A firm's lodged tender | `submissions`, as today, plus the closing time at receipt and the late decision |
| **Acknowledgement** | A firm's tender acknowledges addendum N | `tender_acknowledgements` (new, small) |

Statuses are computed in Go at read, from these records only:

- **Package:** Draft (RFT not issued), Issued (issued, not released), Out
  to tender (released, before closing), Closed (past closing, not awarded),
  Awarded (an award exists, as `awardedSQL` says today).
- **Firm:** Invited, Sent (its Release message is queued or sent), Opened
  (its link was opened), Tendered, Late (tendered after its closing at
  receipt), Declined, Withdrawn, then Successful or
  Unsuccessful after award. Opened per addendum is "opened since Addendum
  2 was issued": the link's `last_opened_at` against the addendum's issue
  time. No new column.

## 5. Build

### 5.1 Knowledge (draft, owner reviews)

`knowledge/rfp/skeleton-works.yaml` and `knowledge/rfp/skeleton.yaml`:

- Field `closes` becomes optional. No closing time field: the time is
  nominated at Release.
- Field `questions_close` (kind `date`, optional), defaulting in Go to 7
  working days before `closes` through `program.BusinessDayAfter`, shown as
  "default".
- Field `contact` (text, required, group `issue`): the one point of
  contact. Pre-filled with the issuing user's name.
- Closing terms: closing ("Tenders close at the date and time stated in
  your invitation, Sydney time."), lodgement ("Download the documents and
  lodge your tender through the link in your invitation email. You may
  lodge at any time before closing; a later lodgement replaces an earlier
  one. The time SiteWise records is the time of lodgement."), late
  tenders (printed from the package's switch: "Late tenders may be
  considered." or "Late tenders will not be accepted."), the questions
  cut-off and the contact. Each with `provenance` to the
  tendering guide or the owner's decision, `status: draft`.

`python tools/check_knowledge.py` must pass. No rule number is involved.

### 5.2 Schema (migrations 080 to 083)

One migration per slice, so each slice ships alone.

- **080 (slice 1).** `packages.tender_closes_at timestamptz` (null: no
  closing), `packages.tender_released_at timestamptz`,
  `packages.tender_accept_late boolean NOT NULL DEFAULT true`. `package_invitations.declined_at
  timestamptz`, `declined_reason text` (length-checked). Both tables already
  feed `project_changes` through `capture_change`, so Undo covers them.
- **081 (slice 2).** `submissions.closes_at_receipt timestamptz` (null when
  the package had no closing time). Late is `created_at >
  closes_at_receipt`, computed. Held is computed too: the package has a
  closing in the future. A trigger refuses writes to a held tender's
  figure rows (the tender lines, cells and their proposals), as 073's
  trigger freezes an issued schedule's lines, so no screen, chat or Undo
  path can slip past.
- **082 (slice 3).** `reports_kind_check` adds `addendum` (every earlier
  kind kept, as 073 did); `reports.addendum_no int` with a unique index on
  `(org_id, package_id, addendum_no) WHERE kind='addendum'`;
  `reports.closes_at_after timestamptz` (the extension it carries, or null).
  Table `tender_acknowledgements (org_id, project_id, submission_id,
  report_id, source CHECK IN ('rule','pm','jev'), at, by)`, unique on
  submission and report. An issued addendum is frozen by the existing
  report issue rules.
- **083 (slice 4).** The register's kind check adds `tender_query`;
  `details` holds `firm_id`, `private` and `private_reason`, and
  `answered_in` (the addendum's report id). `package_id` is the existing
  column. Numbered `TQ-n` in its own run (`delivery.Prefix`,
  `internal/delivery/claims.go:24`).

Every row carries `org_id`; every foreign key includes it, as today.

### 5.3 Routes and operations

Every new write route is classed in `internal/httpapi/ops_routes.go`
(area `procurement`, except queries, which are `delivery`).

| Route | Does | Calls Jev or the model |
|---|---|---|
| `GET /projects/{id}/packages/{pkg}/tender` | The Tender sheet: particulars, firms and statuses, addenda, queries, receipt record, history | Neither |
| `POST …/tender/release` | Validates, then in one transaction: sets `tender_released_at` and `tender_closes_at` from the issued RFT version, makes any missing link, queues one transmittal per firm | Neither |
| `PATCH …/invitations/{firm}` | Declined, with a reason; undo | Neither |
| `POST …/tender/addenda` and `PATCH …/addenda/{rep}` | Draft an addendum (queries answered, documents, new closing) | Neither |
| `POST …/addenda/{rep}/issue` | Freeze, number, move the closing time if it carries one, queue one message per live firm, all in one transaction | Neither |
| `PATCH …/tender` | The late switch, and the closing (before Release; after Release only through an addendum) | Neither |
| `GET /guest/documents.zip` | Download all: the link's issued documents in one streamed zip | Neither |
| `PUT /projects/{id}/submissions/{sub}/acknowledgements` | The PM ticks the addenda a tender acknowledges | Neither |
| `POST /guest/question` (slice 4, if D3) | A firm's query from its link page | Neither |

Release and addendum issue call one new store function,
`QueueOutboundSet(ctx, org, []Outbound, now)`: the body of today's
`QueueOutbound` run for each message inside one transaction and one
project lock, so either every firm is sent or none is. `QueueOutbound`
becomes a call of it with one message. The daily caps are checked against
the whole set (five firms is five messages and five recipients, plus the
PM copied in, against `MailSendPerDay = 100`). Each message is To that one
firm's address, Cc the PM only. No firm's address appears in another's
message.

The guest quote path (`OpenGuestQuote`, `internal/store/guest.go:696`)
gains, in its existing transaction: read `tender_closes_at`, write
`closes_at_receipt`, and supersede the firm's earlier tender when this one
is on time. It still refuses after award. A late tender is taken and
flagged when the package accepts late tenders, and refused with "Tenders
closed at 5:00 pm on 12 December" when it does not.

Release and addendum messages carry no documents: `DocumentIDs` lists them
on the transmittal sheet (so the who-holds-which-revision record,
`internal/store/mail_holders.go`, still counts them as sent to that firm),
but the bytes are fetched from the link page. `Outbound` gains a
"listed, not attached" flag for this; the 10 MB check applies to what is
attached.

### 5.4 Jev and the model

- **No screen read or write calls Jev or the model.** Release, issue,
  closing, late, statuses and the sheet are Go.
- **Addenda acknowledged.** Go's cited-number rule first, as the register
  job does today: "Addendum 2", "Addenda 1 and 2", "Add. No. 3" in the
  filed tender's text, matched against this package's issued addenda,
  written as `source='rule'`. What the rule leaves open is one more noul in
  the **existing** proposal fan-out after filing (one fan-out per state,
  [patterns](https://docs.typesafe.ai/patterns)): "Which addenda does this
  tender acknowledge?" with the package's issued numbers as options and
  "none stated". Its pick is a proposal, amber "to check", hidden until the
  owner approves a cut-off on an answer key
  ([confidence](https://docs.typesafe.ai/confidence)); it is `jev` only
  once the PM accepts it. The key (`data/eval/addenda/`) is empty until the
  owner supplies tenders; until then the rule and the PM's tick are the
  only sources. Mind the jev-1.13 limit on long option lists
  ([jev-1.13](https://docs.typesafe.ai/model-jaggedness/jev-1.13)): the
  options are at most the package's addenda, rarely more than six.
- **Emailed queries** (later, needs intake): the existing `notice` pick on
  an email body from an invited firm's address on a package out to tender
  shows "Possible tender query" past the owner's cut-off. No new call.
- **Chat's model** drafts words only when asked: an addendum's answer
  text, a clarification, the award letter, an unsuccessful notice. It
  never supplies a closing time, a date or a figure the user did not give.

### 5.5 Chat

Following "agency, not features" (18 November): every step is reachable
from chat and none is pressed by it.

- `view` opens the Tender sheet (`show tender for Roofing`).
- Reads: the sheet's read as a tool ("who hasn't opened the Roofing RFT?",
  "when does Roofing close?").
- Operations, each with Undo: mark a firm declined; add a typed query to
  the register; draft an addendum; set the late switch or the closing
  before Release, from the user's own words; tick acknowledgements. Chat
  reads no held figure and cannot change one.
- Prepared, never pressed: Release, Issue addendum, Send (clarification,
  award letter, unsuccessful notice) open their dialogs filled in. A
  closing time in a chat operation must be in the user's message, as every
  date is.

### 5.6 Attention

`internal/reports/attention.go` gains rules beside `packageItems`:

1. Closes within 2 working days, with tenders received n of m.
2. A firm sent the RFT 3 working days ago that has not opened its link.
3. A query past its due date (due: the RFI period, or the questions-close
   date if earlier, so the answer can still go in an addendum).
4. A late tender received (a line, not a block: it is already compared).
5. A tender with an addendum not acknowledged.
6. Validity ends within 2 working days with no award.
7. Closed with fewer than two tenders.

Existing `RulePackageInvitedNoQuote` stays, and is silent while the
package is out to tender and before closing (it would fire every day of a
normal tender period).

### 5.7 Speed budgets

| Path | p50 / p90 ms | Bench row |
|---|---|---|
| Tender sheet read, 8 firms, 6 addenda, 40 queries | 100 / 250 | new `tender_sheet` |
| Decline, late decision, acknowledgement, addendum draft edit | 100 / 250 | new `tender_edit_record` |
| Release, 8 firms; addendum issue, 8 firms | inside `transmittal_send` per message; the set held to 2 × that row | new `tender_release` |
| Procurement board with tender state | 150 / 300 | `procurement_board`, unchanged |
| Guest page with closing and addenda | 100 / 250 | `guest_open`, unchanged |
| Guest tender upload | unchanged | `whole_intake`, `proposal_read` |

Mail leaves in the background worker, as today; nothing waits on SMTP.

## 6. The interface

It is built from parts already on screen; nothing below needs a new
component kind. Rules from `web/DESIGN.md`: one heading per view, one
primary ground-line action, everything else in the three dots, plain
`.btn` in tables, states only in `states.css`, wording with every status.

### 6.1 Where it opens

On the Procurement row, the RFP/RFT cell's `table-action` today reads View
or Create. Once the RFT is issued it reads, by status: "Release",
"Out to tender · 9 days", "Closed · 3 tenders", "Awarded". It opens the
Tender sheet as a new drilled-in view (`{at:"tender"}`, beside `report`
and `prices` in `Procurement.tsx:30`). The firm cells keep their look; the
invited chip's status words gain Sent, Opened, Declined and Late
(`STATUS_WORDS`, `web/src/submissionApi.ts:93`). With prices held (D7) the
chip shows "Tendered 3:46 pm" with no figure.

### 6.2 The Tender sheet

Laid out as the register sheet is (`RegisterSheet.tsx`): `PanelHead` with
a breadcrumb, status chips, one primary action and `MoreMenu`, then
`Band` sections with blue `section-band` heads, `pf-grid` particulars,
`pl-table` tables with the standard blue heads, and the register's
`Timeline` for history.

```
Procurement › Roofing RFT › Tender
Roofing RFT · RFT-07          [Out to tender] [Closes Fri 12 Dec, 5:00 pm AEDT · 9 days]   (Add addendum)  ⋯
─────────────────────────────────────────────────────────────────────────────────────────────
PARTICULARS
  Issued        RFT-07 rev 1, 24 Nov 2026           Contact        Jo Smith
  Released      25 Nov 2026, 10:12 am               Questions close Mon 1 Dec (default)
  Validity      90 days, to 12 Mar 2027             Prices         Sealed until closing
─────────────────────────────────────────────────────────────────────────────────────────────
TENDERERS
  Firm              Contact               Status     Opened        Addenda    Tender
  Acme Roofing      a.lee@acme.com.au     Opened     27 Nov        A1 ✓       —
  Bayside Roof Co   tenders@bayside.au    Tendered   26 Nov        A1 to check  3:46 pm 1 Dec
  Coastal Sheetmet  —  add email          Invited    —             —          —
  Delta Roofing     office@delta.au       Declined   "Fully booked"
─────────────────────────────────────────────────────────────────────────────────────────────
QUERIES                                                                   (+ Add query)
  TQ-3  Box gutter outlet size on A-401?    Bayside   due 28 Nov   Answered in Addendum 1
  TQ-4  Is scaffold by others?              Acme      due 2 Dec    Open
─────────────────────────────────────────────────────────────────────────────────────────────
ADDENDA
  No.  Issued          Contents                         Closing      Opened by
  1    28 Nov 2026     1 answer · 2 drawings (A-401 C)   unchanged    2 of 3
─────────────────────────────────────────────────────────────────────────────────────────────
HISTORY
  25 Nov  ●  Released to 3 firms (TR-014, TR-015, TR-016)
  28 Nov  ●  Addendum 1 issued to 3 firms
   1 Dec  ●  Tender received from Bayside Roof Co, 3:46 pm
```

- **Primary action by status** (one at a time): Release (Issued); Add
  addendum (Out to tender); none once Closed (the price table's Award is
  the decision, where it is today); Close-out letters (Awarded).
- **Three dots:** Extend closing (an addendum carrying only a new time),
  Open prices (Closed), Tender record PDF, Send a clarification (Closed,
  choose a firm), Copy a firm's link, Withdraw links.
- **States.** Late and overdue chips use `register-chip[data-band="late"]`;
  "to check" uses the amber edge from `states.css`; a missing email is the
  rust user-set colour with the words "add email"; Declined is muted. No
  new colours.
- **Editing in cells.** A firm's contact email edits in its cell (the cell
  is the field, `DESIGN.md:267`), writing the firm record.

### 6.3 Dialogs

All on `ConfirmDialog`, as Send and Share are.

- **Release.** Closing date (pre-filled from the RFT when it has one,
  clearable, "No closing date" shown when blank) and time (5:00 pm),
  "Accept late tenders" (on), then each firm with the address it will go
  to, and the issued version with its documents listed ("Firms download
  these from their link; nothing is attached"). A firm with no email
  blocks Release with "Add an email for Coastal Sheetmetal, or remove it".
  One button: "Release to 3 firms".
- **Add addendum.** Three optional parts: answers (pick open queries; each
  answer typed once; the asker is never printed), documents (pick filed
  documents; superseded revisions shown as such), new closing time. Inside
  5 working days of closing it shows "Closes in 3 working days. Extend to
  Fri 19 Dec, 5:00 pm?" with the extension already ticked. Issue sends to
  every firm not Declined.
No late-tender dialog: with late tenders accepted, a late one is simply
compared, flagged Late on its cell and in the tender record.

### 6.4 The firm's link page

`GuestPage.tsx`, same Trace sheet and `guest-section` blocks, in this
order: the closing time with a countdown in words ("Closes in 9 days,
Friday 12 December at 5:00 pm AEDT"); Request (the RFT); Addenda (each
issued addendum with its PDF, newest first, "New" until opened); Documents
(with "Download all" as one zip); Questions (slice 4, if D3: a text box and "Sent 3:12 pm. The answer will
reach every tenderer in an addendum."); Your tender (the drop box: drag
files or choose them, several at once, up to 200 MB each, with progress
per file; then a receipt "Received 3:46 pm, Monday 1 December 2026.
Bayside_tender.pdf"). Lodging again before closing replaces the earlier
tender, and the page says so. After closing, with late tenders accepted:
"Tenders closed at 5:00 pm on 12 December. You can still lodge; it will be
marked late." With them refused: "Tenders closed at 5:00 pm on 12
December." and no drop box. After award, as today.

## 7. Slices

Each slice is shippable alone and leaves the existing flow working.

1. **Release and the sheet.** RFT terms (5.1), migration 080, the Tender
   sheet read, Release with `QueueOutboundSet` (link and sheet, no
   attachments), the closing and late switch, declined, link life, Download
   all, the 200 MB package upload, package and firm statuses on the board,
   Attention rules 1, 2, 6. Lane C review of Release (one transaction,
   addresses never shared, caps) and of the zip and the larger upload.
2. **Receive and close.** Migration 081, closing at receipt, supersede on
   time, Late (taken or refused by the switch), the receipt with the
   minute on page and cell, the receipt record at closing, figures held
   and frozen until closing, Attention rules 4 and 7. Lane A: an on-time
   and a late test driven by the server's clock, either side of an
   extension, with the switch on and off; a held tender refuses every
   figure write.
3. **Addenda.** Migration 082, the addendum report kind, draft and issue,
   send to all, the extension and the 5-working-day warning, the link
   page's Addenda, opened-since, acknowledgements by Go's rule and the PM's
   tick, Attention rule 5. The Jev noul is added only once an answer key
   exists.
4. **Queries.** Migration 083, the `tender_query` kind on the register and
   in Correspondence, typed by the PM, answered in an addendum, private
   with a reason; the link page's question box if D3. Attention rule 3.
   Emailed queries wait for intake.
5. **Close out.** Clarification to one firm on its thread; award letter
   then unsuccessful notices opened filled in, one per firm; links
   withdrawn at award (after the notices are queued); the tender record
   PDF through the existing report PDF route.

## 8. Tests that must still pass, and new ones

Must still pass: the guest sweep and both guest reviews
(`internal/httpapi/guest_*_test.go`), `TestOnlyChatReachesTheModel`, the
ops route classing test, the award and undo tests, the transmittal send
tests, the Procurement and guest browser tests, every bench row listed in
5.7.

New, at least:

- Release is all or nothing: a cap hit on the fourth message sends none
  and makes no link.
- No message to a firm names another firm's address, in To, Cc or body.
- A tender lodged one second after closing is Late; one second before is
  on time; an extension issued later changes neither.
- An addendum is refused to a subset of firms (there is no route for it),
  and reaches a firm invited after Release on its next send.
- An issued addendum cannot be edited or deleted, by a screen, by chat or
  by Undo.
- A guest link opens nothing of another package or another firm's tender
  (the sweep, extended to addenda and questions).
- Prices held: the board, the price table, chat's reads and the report
  show no figure for a held package before closing.

## 9. Owner decisions

All settled by the owner on 26 November 2026: D1, D2, D7 and D9 as
answered; the rest on the recommended default.

- **D1. Late tenders.** A switch per package, on by default. On: taken,
  flagged Late, compared with no admit step. Off: the link refuses after
  closing. The RFT's late term prints from the switch.
- **D2. Closing.** Nominated at Release: date optional, time defaulting to
  5:00 pm. No date, no closing: Release still goes, nothing is late and
  nothing is held.
- **D3. Queries on the link page.** Yes, in slice 4: a firm types its
  question on its own page. Reverses the guest plan's out-of-scope line for
  this one case.
- **D4. Form of an addendum.** [A one-page notice with attachments; the
  RFT is re-issued only when its scope lines change, and the re-issue
  travels as an addendum's document.]
- **D5. Link life.** [From Release until award plus 30 days, then read
  only; withdrawn by the PM at any time.] Changes guest decision 2 for
  package links only.
- **D6. Reminders.** [None automatic. Attention flags a quiet firm and Send
  opens filled in.]
- **D7. Figures before closing.** Tenders may be lodged any time before
  closing. Once lodged, a tender is read at once but its figures are held:
  not shown and not changeable by anyone until the package closes. No
  early opening.
- **D11. Delivery by link.** Release and addenda send the link and the
  transmittal sheet, never the files. The page offers Download all and
  takes uploads up to 200 MB a file.
- **D8. Guest decision 4 (a new RFT issue reaches every link).** [Kept,
  but a re-issue during a tender also needs an addendum, so firms are told.]
- **D9. Time zone.** Sydney time, printed with the zone. A project zone
  is later.
- **D10. Successful firm first.** [The award letter is queued before the
  unsuccessful notices; both are the PM's press.]
- **D12, to confirm with the owner.** An addendum issued after a firm's
  standing tender came reads "issued after this tender" until closing;
  once the package has closed it is "to check" (the firm did not lodge
  again for it), counts in Attention rule 5, and the PM can tick it.
  (Orchestrator's provisional ruling, slice 3 review.)

## 10. Out of scope

EOI and prequalification, public tendering, tenderer accounts (the
correspondence plan's slice 3 brings outside accounts; a tenderer could
later use one), automatic reminders, a formal sealed opening with two
signatories, weighted scoring, BAFO rounds, site visit bookings, emailed
queries and tenders before intake is on, a project time zone, notification
mail sent without the PM's press (a receipt is on screen, not by email).

## 11. Where this plan may be wrong

Read from the tree, not run. Not checked: how the RFP engine renders a new
field kind, whether `reports` issue logic assumes `rfp`/`rft` for package
reports in ways an `addendum` kind breaks (the payment schedule precedent
suggests not), the exact `transmittal_send` budget numbers, and the live
server's state beyond `docs/deployment.md`.

Slice 3 rule (from the slice 2 review): an addendum that extends the
closing after the package has closed must not hold again the figures and
tenders already opened at the first closing; held is decided against the
closing in force, so the extension needs its own rule before it is built.
That rule, as built in slice 3: an addendum, and so an extension, is
issued only while the package is out to tender (released, before closing,
not awarded); after closing it is refused, so nothing opened is held
again. An extension before closing moves the closing in force, and held
figures stay held until the new closing.

Slice 3 as built (26 November 2026), where it differs from 5.2 and 6:
migration 084, not 082 (080 to 083 went to slices 1 and 2);
`tender_acknowledgements` has `acknowledged` (false is the PM's untick,
which a re-read's rule never overrides) and `decided_by` in place of `by`
(a reserved word); `reports.addendum_parts` holds the draft's answers and
documents and, once issued, the firms it went to; one draft per package
at a time. A firm's link token is kept only as a hash, so the addendum
email cannot carry the link again: it attaches the notice and tells the
firm to open its link from the invitation, where the addendum and its
documents are listed. A firm invited after Release is sent each later
addendum (it is a live firm), and its link page, if the PM makes one,
lists every addendum issued. A declined firm's page lists none.

Slice 3 review (27 November 2026): a package released with no closing
gets no closing by addendum once a tender is in (its figures are open and
are never held again); with none in, it may. An extension raises each live
package link's expiry to at least the new closing plus 30 days. Download
all carries each addendum under Addenda/Addendum N/. Not done: a firm
that tendered without being invited is sent no addendum.

Slice 4 as built (27 November 2026), where it differs from 5.2 to 6.4:
migration 085, not 083. A query's `details` also hold `asked_via` (`link`
or `typed`), the day and the server's time it was asked, the firm's name
as Go wrote it, and how the due date was reached. A query is on its
tender's package (the group's, when combined). Its status is stored
(open, answered, withdrawn) and is written to answered only by an
addendum's issue, in the issue's transaction, or by the PM on a query
marked private with a reason; a typed `answered_in` counts for nothing.
The addendum's answers carry `query_id` in `addendum_parts`; the draft
changes no query. A draft or an issue is refused when a picked query is
private, no longer open or on another package. A
query answered in an issued addendum is not changed, reopened or removed.
A question typed on the link page keeps the firm's own words: the PM
rewords it in the addendum's answer, not on the row. The link page lists
only the questions that firm typed there; a query the PM typed in for that
firm is not shown on its page. A link asks at most 10 questions an hour
and 50 in all. Due is the project's RFI response time from the day asked,
or the package's questions close when that is earlier and not already
past. Attention rule 3 is `register.tender_query_overdue`, beside the
register's other overdue rules, and the register's "overdue" filter
includes it. A private answer leaves through the existing Send dialog,
opened from the query's sheet filled in To that firm; the PM presses Send
and then marks the query answered (Send does not mark it). The typed
query is added on the Tender sheet (+ Add query) and through
`delivery.add`; the register list's grey add row does not offer it, since
a query needs its package. The project report's register section does
not list tender queries. Emailed queries are not built (intake is off).

Slice 4 review (28 November 2026). Register numbers are never reused:
migration 086 keeps each run's highest number per project and kind
(`delivery_numbers`), which Undo does not put back, so an RFI or a query
deleted by Undo leaves its number out of use. A query answered in an
issued addendum is frozen whole: no field changes. A question a firm asked
on its link is not removed from the register (the firm sees it on its
page); it is withdrawn, or answered privately. An extension recomputes,
in the issue's transaction, the due date of each open query whose date
the PM did not type; the default questions close counts the project's
Program working days. A query is typed in only while the package is
issued or out to tender. The name guard is a warning, not a refusal:
Go matches each firm on the package by its name without company endings
(Pty, Ltd, Limited, Group, Co, Trust, Holdings), as whole words, in every
answer; the draft carries the names found, the Issue dialog shows them
with a tick ("I have checked the wording"), an issue without the tick is
refused, and the tick is recorded on the addendum (who, when, the names).
Chat has no operation that issues, so it cannot pass the warning; its
draft must give the question for a link-asked query in its own neutral
words. The link's lifetime cap (50) counts one firm's questions on one
package; its hourly limit (10) is kept in the server process's memory, so
it starts again when the server restarts. A question loses control
characters and bidirectional overrides before it is kept.

Slice 5 as built (28 November 2026), where it differs from 5.3 to 6.4:
migration 087 adds `tender_letters` (one row per clarification and
close-out letter, keyed by its message, with the firm, the package and,
for a close-out letter, the award it went under) and
`guest_grants.first_opened_at`. It has no capture_change trigger, so Undo
of an award leaves every letter sent under it recorded; the sheet and the
record say "under an award since undone; it stays sent". One close-out
letter per firm per package and one award letter per package, ever
(unique indexes): after an Undo and a second award to another firm, no
second award letter goes; the dialog says so and the PM writes through
Send. Links are not withdrawn at award (the plan's slice line): they live
until award plus 30 days (D5) so a firm can still download its receipt,
and the page after award reads only "This tender has been decided." A
clarification is Send with `package_id` and `firm_id`: the store refuses
it while figures are held (or before Release), for a firm with no
standing tender on the package (another org's firm included), and for
any To but that firm's own address or any Cc but the sender; it is
threaded on the firm's Release message. Close-out letters are one press
(`POST …/tender/close-out`) over every letter still to send, each in
Go's wording as the PM edited it; the award letter is queued first (the
lowest TR number), and the sends then run in the background as every
send does, so delivery order is not guaranteed. An unsuccessful notice
naming another firm on the package, or with a dollar sign or an amount
grouped in thousands or with cents, is refused; so is any letter naming
another firm. The subject is the same for every firm ("Your tender for
Roofing"). Silent, declined and withdrawn firms get nothing. The tender
record is `GET …/tender/record`, printed now by the report renderer and
never stored; it is refused with the held words while figures are held
and allowed before Release or with no closing. It names the asker of each
query (an internal record). The contract sum is the live award's cost
lines, as ReadAward totals them; an award with none says "not recorded".
A link opened before migration 087 shows only its last opening. Attention
`procurement.tender_letters_unsent` warns five business days after the
award while any letter is unsent. Chat opens `clarification` (package,
firm) and `closeout` (package) and never sends; its tender read lists the
clarifications and each letter's state.
