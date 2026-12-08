# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

Project and design managers, and builders, on Australian construction projects,
working at a desk on a laptop or large monitor. They file consultant packages,
read the building, set a cost plan, appoint consultants and trades, and keep a
specification they can issue. Filing stays a core job: each file's identity
(number, revision, title, kind, discipline, lifecycle area, what it supersedes)
has to be right.

## Product Purpose

SiteWise is the workbench for one building: what it is, what it is expected to
cost, who is appointed, and what is specified, with the document repository
beside that work. It replaces the old sitewise.au app, which nobody used and
which was too slow.

A dropped PDF, DOCX, XLSX or Markdown (.md or .markdown) is filed within about a second (p50 ≤ 1 s, p90 ≤ 2 s
after upload). Saved reads and writes on the cost plan, procurement and
specifications stay within p50 ≤ 100 ms and p90 ≤ 250 ms, except where a named
path is already tighter. Success is a project a manager can read and decide
from, and a filing they can trust at a glance and correct in one move.

PDF filing also queues an image-assisted identity review. The document
workspace's Filing column shows literal suggestions for title, number
and revision beside source
images, with enlargement and explicit Use actions. Drawings use overlapping
bottom/right regions; reports use the first three pages. Existing PDFs can
request this reading from their row. Suggestions never replace saved values
automatically, and edited fields remain protected. This background state uses
one Jev fan-out and does not delay filing. Box is not used.

The repository's Open button shows the document in the centre workbench, without
expanding the table. SiteWise draws a PDF's pages itself (PDF.js), with one
header row (a close cross, the number and title, Comment, Filing and the
three dots: Ask SiteWise…, Download original, Open in new tab, Print, Hide
comments), a page and zoom control at the foot of the page, and arrows (or
Alt+Up and Alt+Down) to the previous and next document in the panel's
order. A one-page document opens with the whole page in view. A PDF it
cannot open, a password-protected one included, shows in the browser's own
viewer instead. Markdown is shown as literal text. Word and Excel currently
offer download access. Filing fields, OCR recovery and image suggestions sit
in a Filing column beside the page, or in the page's place on a narrow pane.
The cross or Escape returns to the previous workbench surface.

Comment turns on a small pen set over the page: Select, Comment (drag from
the spot to where the words sit, and type), Box, Cloud, Line and Pen, in red
or blue, with Undo. Each change saves at once; nothing is saved over the
original file. Comments are numbered and listed in a column beside the page,
with a line for a general comment and a flag that puts a comment in the
project report; a document row shows a pen and the count of comments drawn
on its pages and not yet sent. Send comments… opens the existing Send with
"With my comments", and a choice of the commented sheets only or the entire
pack: the drawings go as copies with the marks drawn on them, under the PM's
own cover note, and the marks drawn lock once sent. A general comment is not
drawn on the copy and is not sent; its words go in the cover note, which
Draft writes. "Track a reply in the Register" also raises a
letter. Ask SiteWise… opens chat on the document with "Summarise this
document." ready to send, and a summary can be kept as a general comment in
one click. None of this calls Jev; only chat reaches the model.

Repository rows share Program's selection and inline editor: click selects,
Ctrl/Cmd toggles, Shift extends a range, and Ctrl/Cmd+Shift adds one. Double-click
or F2 edits a field in place; Kind, Discipline and Lifecycle use dropdowns.
Opening a document is independent of bulk selection. Corrections retain user
provenance and a failed save leaves the draft available to retry.

Every project has its own private email address (random, never the
project's name), shown at the head of Correspondence's Messages tab when
email intake is on.
Mail a team member sends to it files like dropped files: the message as one
document, each attachment as another. Mail from outside the team is held for
the PM to accept or discard, unless it replies to something SiteWise sent or
comes from a firm already on the project. Messages is the correspondence
record, laid out as a mail client: one row per conversation (who, subject
and a preview, the package, the date), All, Received, Sent and Held, a
search, and New message. A row opens the conversation, newest message open,
its files as tiles, with its transmittal number (TR-001), the package, and
Jev's suggestion when a message may be an RFI, a claim or a notice (one
button, only past an approved cut-off). Send… on documents, and Reply or
Forward on a message, mail them out on a numbered transmittal sheet; only
the PM's press sends. A
message filed or sent is never edited or deleted, and a document shows who
was sent it and who was sent an older revision.

The workbench, in navigation order:

- **Project Profile.** The determinants and project facts. An update shows
  its reading as it happens (each document's passes, the passage just read,
  the values it fills), marks what it changed until cleared, and says what it
  changes elsewhere. No Jev call is added for this; every number shown is
  counted by the server. Below the Consultant team, an Accommodation
  schedule lists the spaces the building provides after the works, one
  line per room (space, level, area, comment), for any building type:
  typical spaces for the building type as placeholders, spaces the briefs
  name with their levels, areas, capacities and requirements, and the
  card's counts. It is edited like the document register (select, right-
  click, add, copy, split, delete, drag) and the user's word is final.
- **Cost Plan.** Four sections: fees and charges, consultants, construction,
  contingency. Budget is the planning figure. The user enters the approved
  contract and the amount claimed. Forecast, variance and remaining are
  computed. An unpriced line stays unknown. Lines are prepared from the
  profile, the work items and the procurement packages. No price is invented.
  A Claims / Invoices tab beside the plan takes dropped invoices and
  progress claims into one table: each is read in about a second, mapped to a supplier package and an
  activity line, and checked in code (duplicates, arithmetic, GST, ABN,
  splits). The plan's invoiced to date, budget remaining and % spent come
  from that ledger, with an Unallocated row so the totals always add up.
  Both views export to Excel and CSV and print. Lines are selected as in the
  document register; right-click sets a category or package, excludes,
  copies or deletes the selection in one save. A Variations tab
  shows each live contract's sum, approved variations, sum to date,
  certified to date and retention held, and its variation register
  (approve, reject, Undo). On Claims / Invoices each row on an awarded
  contract carries one chip, PAY SCH: grey when it has no payment schedule,
  blue when one is created and green when it is issued. A builder's claim
  is recognised by its words and the firm's ABN and read with its lines. An
  invoice is very often the claim: its grey chip makes it its own claim,
  with its amount on the line it was mapped to. The chip fills every line
  as claimed and opens the schedule as a sheet in the owner's format: the contract's breakdown (its
  works lines and provisional sums, seeded from the awarded tender and
  editable), variations, the total and retention, the note and the payment
  list. The PM types what is complete as a percent or an amount, gives a
  reason where that is less than claimed, holds or returns retention as a
  percent of the contract's base, and marks a provisional sum final. The
  contract's date, retention terms and the parties are typed once. Issue
  freezes the PDF in the owner's layout; Send opens filled in to the
  contractor and the principal with that PDF, and the day it goes is the
  day served, to confirm. A tax invoice links itself to its claim when its
  figures match; one no rule can place is held out of the totals until the
  PM places it in the row's panel (for a claim, or not for a claim). Approved and forecast variations
  fill two grid columns and the forecast; certified claims fill Claimed to
  Date. Payment schedule and payment dates are worked out in Go from the
  contract's periods and the state's Security of Payment row, marked "to
  check" while that row is unverified; a schedule due or past due is the
  Cost Plan's one banner and a mark on its nav entry.
- **Program.** One program per project: stages and their activities, built
  from the Profile, included work items, Procurement packages and the
  reviewed library, shown collapsed or expanded as a grid beside a Gantt
  chart. Edited like a spreadsheet and a chart (rename, drag, resize, link,
  bulk select, reorder, undo). Every date, float and the critical path is
  computed in Go; unknown durations stay unknown and the completion shows
  as a range. Its stages are the stage plan Procurement and the Cost Plan
  use. Changes made elsewhere arrive as a review to adopt or keep. Program
  files, R7 returnables and hold-point evidence are read in the background
  as proposals. Exports to Excel and CSV and prints A3 landscape.
- **Procurement.** One page with two tables, Consultants and Trades (Name,
  RFP or RFT, Firm 1 to 3, Evaluation). A package's name opens its Tender
  page, and the line under its RFP or RFT says where the tender stands.
  Choosing a discipline saves the package.
  Create writes an RFP for a consultant and an RFT for a trade or a supply,
  both in the one format: page one is the project, section 2 the scope
  (stages for a consultant, the parts of the building for a trade), then
  transmittal, terms and returnables. Main Works holds whatever is not let
  as a separate trade. The table proposes the disciplines the profile and scope
  imply. Removing a package can remove its draft cost lines in the same
  confirmation. Each RFP carries a returnable schedule (stages, options,
  rates, criteria) and a response form workbook. Before quotes arrive, the
  PM types the firms the RFP goes to into a row's empty Firm cells; each
  shows as Invited until its quote, dropped on its cell, takes the cell.
  A click on an invited name corrects it in place. A proposal no row
  claims waits as the table's first row, its firm in Firm 1, until the PM
  chooses its package there. A proposal dropped on a
  row is filed and read in a few seconds: firm, prices against the schedule,
  rates, exclusions and departures. The price table compares firms line by
  line on the RFP's own rows, flags what needs a look, and takes a
  correction in one click. When the org has switched the tender model on
  in Account, the tender is also read in the background, and within about
  a minute the price screen shows two tables instead. "As tendered" sits
  on the RFP or RFT rows, and each firm's column adds to that firm's
  tender sum; what the firm did not break down is shown on a row of its
  own. "Adds and subs" lists what one firm priced and another left out,
  and gives a like-for-like total. The manager moves, splits and corrects
  lines, applies or types adds and subs, marks each column checked, and
  awards; an edit can be undone. No edit calls a model. Without the
  switch, tenders are read the old way. Award writes the chosen firm's lines under the
  package in the cost plan as the contract, and can be undone until an
  invoice is allocated. A one-page comparison report holds price, non-price
  ratings the user sets, a recommendation and sign-off, and prints A4.
  An existing project management plan stays reachable.
  **Tenders.** New tender, in the three dots, starts one on a package, a
  discipline or a title of the PM's own. Its
  Tender page assembles it in one place: the project's name, site and
  client (the Profile's own fields), the tender document (the RFP or RFT,
  finalised, or the PM's own file), the questions close, the closing and
  the late switch, the documents it sends (added from Documents or dropped
  there), and the firms, with what still blocks Release listed beside its
  fix. Each write has Undo. Release sends each firm its own email and
  link; after it the page shows a summary strip and the issued documents,
  and anything new goes out by addendum. The RFP or RFT keeps its words
  and prints the tender's list; Finalise freezes a revision for it.
- **Correspondence.** Two tabs: Register (the default) and Messages, the
  project's mail. The Register is one table of what is owed on the project: RFIs, notices,
  consent conditions and the older delivery kinds (actions, risks, issues, decisions, approvals,
  accepted hold points). It sits in the middle panel (the right-hand panel
  is the documents only), in columns Type, No., Subject, Raised by, With,
  Issued, Due and Status: a click on a heading sorts by it, a drag moves it,
  and the order is kept per viewer; System is a filter. A row drills in to
  one sheet, with a breadcrumb back to the list, laid out in an RFP's
  bands: particulars, the message, responses and history. Any item takes
  replies and, from its responder, a result; a later result supersedes the
  first and both stay. Instructions (INS-1) and variation claims (VC-1) are
  kinds; a variation claim approved above the project's approval limit
  waits for the principal. "Another like NOD-6" copies an item's words and
  never its dates or figures. The list groups by type, who it is with or
  status, and one item exports as a PDF. Where the server has outside
  parties on, an item is lodged with outside addresses: each gets a link
  that opens that one item, signs in from a second link to reply, and then
  has its own list at `/party`. An RFI's sheet holds
  To, Cc, Subject and Raised, its question, its transmittal and its history
  (raised, each status change, what went out and each reply in its thread,
  the answer), and one Send that goes through the same route and checks as
  the Send dialog; To, Cc and Subject are saved on the RFI.
  An RFI typed in the grey row is numbered (RFI-007) and due five working
  days on (the Program's calendar; the PM sets the project's own in the
  three-dot menu's Project terms). The grey row also records an EOT claim,
  a notice of delay or a letter as it arrives, or as the host raises it with
  another party (a builder lodging an EOT claim with the principal: it is
  with them until their result is recorded), each numbered in its own run
  (EOT-4, NOD-2, LTR-1). An EOT claim is due 28 calendar days after it was
  received and a letter five working days, shown as SiteWise's default,
  never as the contract's, until the PM sets the project's own. On an EOT
  claim's sheet the PM records the result: granted, granted in part,
  rejected or more information needed, the days granted and the reasons
  (needed when fewer days than claimed). A late claim is flagged, never
  refused, and silence warns only. The agreed completion date is an
  optional project term, separate from the Profile's target completion;
  the register shows the days granted and, when the date is set, the date
  after them, computed at read. A delay pick on a message records an EOT
  claim or a notice of delay in one click. With is who holds it now: the firm, or You once it is
  answered. A filed reply that cites the RFI shows "Possible answer"; Accept
  makes it Answered, with Undo. A System filter adds what else is open on
  that part of the building. Its reads and writes call neither Jev nor the
  model; chat reads it, changes it with Undo, and leaves accepting an answer
  to the PM's click. A notice of determination filed as a Statutory
  Instrument (or chosen in Read conditions) becomes its numbered conditions,
  grouped by gate (Before CC, Before work starts, Before OC…), each with the
  council's own words and page, who acts, the system and whether evidence is
  needed; what SiteWise read stays amber "to check" until the PM edits it.
  A later document that cites "Condition 13" shows as possible evidence;
  Link makes it Evidence filed, and only the PM marks a condition Satisfied.
  Add to RFP puts one line on the package's RFP draft, and the Program
  offers one gate hold point per gate through its review. Reading a notice
  is a background Jev read; the screen's own reads and writes call neither
  Jev nor the model.
- **Report.** The project report, in the owner's own
  format: a cover, quality information and contents, then 01 site and
  project context, 02 executive summary, 03 statutory approvals, 04
  programme review, 05 cost planning, 06 design management, 07 site
  activity, 08 variation and change control, 09 insurances, and the
  attachments (each contract's latest payment schedule). Where SiteWise
  holds a record the row is filled from it (contract sums and variations
  from the one contract rollup, EOT claims and the adjusted completion
  date from the register, approvals, who is engaged); where it holds none
  the template's row is there, grey, "Nil to report" or "TBD". Comments on
  documents flagged for the report in the period are listed under 06, a
  table that is left out when there are none. Every table
  is edited row by row: type over a cell, add a row, move, hide, give a row
  back, drop in a PNG or JPEG. The PM's words stay through Update; when the
  value under them moves the row says so and issue waits for Keep mine or
  Use SiteWise's. The period is proposed and typed over; the earlier
  sections (cost by section, Program, procurement, registers, attention,
  what moved) stay on screen as review lists and are not issued. Issue
  freezes an A4 PDF with no page limit. It calls neither Jev nor the model;
  chat updates it, types over cells and adds rows with Undo, prepares the
  period for a click, and prepares Issue as a card the PM presses (or opens
  Issue filled in).
- **Specifications** (off the left nav until it is ready; its screen stays
  reachable from links). An editable six-column schedule of materials, products,
  finishes, assemblies and equipment, organised by the Profiler's building
  hierarchy. Scope, work action and provider read through from Profiler; the
  schedule owns detailed requirements and choices. The user edits cells, adds
  rows, records explicit unknowns, marks coverage, and issues a frozen PDF or
  CSV. Update specification reads filed documents in the background; readings
  remain proposals for review. Consultant documents retain authority until an
  explicit maintenance transfer with a reason. The browser table is built;
  designed PDF tables, images and automatic application assignment remain ahead.
  The document repository stays beside every view.

- **Chat.** A strip
  at the foot of the middle panel, for an org whose owner has switched the
  model on. The user types an instruction and SiteWise carries it out at
  once, showing what changed with Undo: cost lines and amounts, profile
  values, scope and accommodation, Program rows, durations and links,
  packages and invited firms, variations and claim assessments, register
  rows, the project report's rows and comments, a tender's assembly, and
  adds and subs on a tender comparison. Or the user asks a question and gets an answer from the
  project's records and filed documents, with each quotation checked
  against the page and linked to it, every figure printed by SiteWise from
  its own row, and a line saying what was searched. A change that follows
  reading a document, or that the user vouches for (freezing the plan,
  releasing a hold point, checking a tender column, a large delete), waits
  for the user's click. Chat sees what is on screen: the view, the open
  document and the selected rows, so "exclude these" acts on the rows the
  user selected. It moves the screen too: it shows a table, selects rows or
  shows only them (the cost lines with no budget, the documents about the
  basement, found by their titles, text and labels), and opens a document.
  A move changes nothing, so it has no Undo. "Undo that" undoes the last
  change without asking the model. An act that leaves the building (a
  response on an RFI or a claim, lodging an item, Send, Release, an
  addendum, close-out letters, a payment schedule, the project report) is a
  card that shows exactly what will go, who receives it and what is
  attached, with one button: Respond, Send, Release, Issue or Lodge. The
  user presses it, or types "send it" while it is the one card waiting;
  "cancel" dismisses it. An instruction of several steps ("answer RFI-003,
  send it to Axis and remind me in five days") is one card: the steps in
  order, one line each, and one button, "Do all 3", that runs them in order,
  ticking each as it is done, and stops at the first one refused. Asked to see or check first, chat opens the dialog
  filled in instead. Chat opens the award dialog on the firm the user names,
  and the user presses Award there. Where the browser can hear, the user
  can talk instead of typing: tap the mic (or hold Space), speak, pause, and
  it sends; a spoken message is answered aloud in a sentence or two, and
  after a card the mic stays open a few seconds for "send it", "cancel" or
  "undo that". Only the words reach SiteWise. On a phone the strip sits at
  the foot of the screen with the mic as its largest control. "Brief me" is
  answered by SiteWise itself, no model: at most seven lines of what is owed,
  most urgent first, each a link that moves the screen. The Projects page has
  the strip too: "brief me" across every project, "open Petersham", or "in
  Petersham, …", which opens it and sends the rest to its chat. A question may first
  go to Jev once, to pick which records Go reads ahead of the model; the
  pick sees only the user's message, the screen and the last question, is
  never shown and changes nothing, and is off until the server names the
  org. Draft, beside a register item's reply box or at Send's cover note,
  asks chat to write the words as if the user typed the request; chat fills
  the box with words only (never days granted, an amount approved or a
  result), and the user edits and presses. Chat reads, adds, flags and
  removes comments on documents, and does not draw. Chat never signs in,
  bills or deletes a project.

- **Work in the background.** Asked to tailor an RFP, prepare a response
  to a message or review the cost plan, SiteWise works for a minute or two
  on a stronger model with the whole project in front of it, and the
  result arrives as its own chat thread. "Tailor to this project" on an
  RFP rewrites its lines, fields and allowances from the filed documents;
  each change is orange with its source and a second reader's doubt where
  there is one, with Keep all and Undo all, and the RFP cannot be issued
  while any is orange. "Prepare a response" on a message or a received
  register item registers each request in the sender's words, works out
  who answers it, drafts the answers, and leaves one card to press.
  Nothing is sent and no figure of the user's moves without a click.
  "Work ahead on this project", in the chat menu, lets SiteWise start
  that work itself when mail is filed or a Profile update finishes. The
  Account page holds the model for this work, the month's estimated spend
  against its limit, and the organisation's standing notes, which SiteWise
  reads before every piece of work.

Implication proposals stay on the project. They are not in the left nav;
accepted approvals and hold points land on the Register. Consultant suggestions still appear on Procurement.

## Positioning

Jev (TypeSafe System One) is the only AI that files documents or reads them
into fields, and it only picks. It is used where
a document must be read: filing, profile evidence, invoices, proposals (one
fan-out after filing), and the background specification import (one fan-out
per candidate). One model, which each org switches on, lists the lines of a
tender in the background, and in chat answers the user's question from the
project's records and turns a typed instruction into the operations a
screen would send. It supplies no amount of its own, except an estimate
of an area, a budget or a duration when the user asks chat for one, which
is recorded as an estimate and shown as to check until the user edits or
confirms it. Every other figure is
checked in Go against the words on the page, and nothing it proposes
outside chat counts until the manager has accepted it, except the drafts
of a background work run, which are orange until checked and undone in
one step. Code parses, harvests
candidates, computes, orders revisions and controls flow. Cost arithmetic,
package suggestions, procurement creates and specification acceptance are code
and user acts. Typing and navigation do not call Jev.

Every field states how it was decided (read by rule, picked by Jev, or set by
the user) and how sure that decision is. Uncertainty is shown, and a user
value is never overwritten.

## Operating Context

A Go single binary serves the API, event stream (SSE) and embedded React SPA
from one host with PostgreSQL 17 and content-addressed files. A signed-out
visitor at `/` sees the landing page (`web/src/landing`): what SiteWise
builds from a project's folder, in five notes beside screens of a sample
project, with one action that opens the create-account panel at `/signup`.
Sign-in is at `/signin`; `/welcome` shows the landing page to anyone. It
reads nothing from the server and calls no model. Anyone can
sign up with email and password; each account is its own org with one owner
and many projects, and every project belongs to one org. A PM can share one thing with
one person outside the org by a link with no account (Share…: documents, an issued
report, or an issued RFP or RFT for an invited firm, who may drop its quote on its own
cell); the guest sees only that thing at `/g`, and the PM sees opens and revokes in one
click (`docs/decisions.md` (`2026-11-17-guest-access`)). Documents are
the working material: consultant drawings with title blocks, reports, specs,
spreadsheets. Scanned PDFs without a text layer are stored but not filed.

## Capabilities and Constraints

- Speed is the first objective. Every user-facing path has a p50/p90 budget and
  a benchmark that fails the build.
- One Jev fan-out per filing, and one background fan-out per specification
  import candidate. Nothing is judged while the user waits if it can be
  precomputed. Grey means Jev did not answer in time; rule values stand and the
  rest stays unjudged.
- Bands per field: green (above that question's threshold), amber (applied,
  flagged), blank (below band, not applied), grey (Jev timed out).
- Green automatic acceptance is withheld. Kind and discipline may show a
  provisional amber review. Other Jev identity fields stay blank until their
  own cut-offs exist. Rule-settled fields show as settled. Profile bands are
  provisional and await owner approval; profile green stays withheld. The UI
  keeps that honest.
- Cost and specification status is written in words. An empty money cell, an
  unstated specification and a missing date stay unknown.
- Supersession is a link to an immutable prior filing. A user value, an
  accepted specification decision, an issued specification and a frozen cost
  baseline stay as they were. A later upload can flag them for review.
- Stack changes need a stated reason (see AGENTS.md).

## Brand Commitments

- The mark is the datum lockup (owner-approved 3 November 2026): the
  surveyor's level datum with "sitewise" standing on its datum line, drawn as
  one graphite pencil stroke. It replaced the blue S mark. The workbench wears
  Trace (owner-approved the same day): a drawing sheet on a drafting table,
  white butter paper over the header, and three hand marks used sparingly.
  Instrument Sans, shared semantic surfaces and compact working controls stay. `web/DESIGN.md` is the shared visual authority; current shell tokens
  govern light and dark appearance. The earlier warm-paper/IBM Plex register
  in `../clerk/DESIGN.md` records the product's origin, not a separate identity
  for new workbench surfaces.
- Evidence vs inference: on filing, ember marks evidenced or user-owned
  values and azure marks model inference. On the profile the origin rule
  holds (owner, 8 and 10 Nov 2026): green from the documents, blue typical,
  rust set by the user, amber to check. Keep those meanings. Cost and
  specification status is written in words as well as colour.
- Voice: ordinary Australian built-environment professional; plain, specific,
  no AI theatre.

## Evidence on Hand

- Logo files: `../clerk/Landing/logo light.png`, `../clerk/Landing/logo dark.png`.
- Identity fixtures for demos and tests: `testdata/identity/`.
- No customer proof, benchmarks or testimonials exist; none may be invented.

## Product Principles

1. Fast is the feature. A filing that arrives in a second earns trust a slow
   perfect one never gets.
2. Show how each value was decided. Provenance before polish.
3. Uncertainty is information. Amber, blank and grey are honest states, not
   errors.
4. The user's word is final. Corrections win over any later judgement.
5. The building is the model; disciplines are a filing view.
6. Unknown is a value. An empty money cell, an unstated specification and a
   missing date stay unknown.
7. An issue freezes the record. Later uploads and edits can flag review; the
   issued package and the frozen baseline stay as they were.
8. A filed document is evidence until someone accepts it. Coverage and adoption
   are user decisions.

## Accessibility & Inclusion

Colour never carries meaning alone: every band has text and an icon. Full
keyboard operation with visible focus, and focus kept stable when live updates
arrive. Formal WCAG level not yet set (assumed 2.2 AA as the working target).
