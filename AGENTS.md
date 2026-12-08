# Agent instructions

SiteWise is a construction-project app built from first principles on the
physical building, with **Jev (TypeSafe System One) as the only AI that reads
documents** and **speed as the first objective**. Read `PRODUCT.md` for the current surfaces.
Read `docs/design/2026-09-29-foundation-design.md` for the binding rules:
speed, Jev only, the building as the model, and the intake budget.

## Non-negotiables

1. **Jev reads; one LLM acts only on what it is given.** Jev (TypeSafe System
   One) is the only AI that files documents or reads them into fields. Jev
   picks; code parses, computes, looks up and controls flow. One LLM, which
   each org switches on, has four jobs. In background jobs it may propose
   line structure, row mappings and qualifications for quotes. It may draft
   text. In chat it may answer the signed-in user's question from the
   project's own records, messages and documents, quoting what it read. In
   chat it may turn the signed-in user's typed instruction into the
   operations a screen would send. It never supplies a rule number, a
   statutory period, or any figure that belongs to a document or another
   party. It supplies an estimate of an area, a quantity, a rate, a cost or
   a duration only when the signed-in user asks for one in that message;
   each is recorded as an estimate, fills blanks only, is undone in one
   step, and is shown as to check until the user edits or confirms it
   (owner, 29 November 2026: `docs/decisions.md`
   (`2026-11-29-chat-estimates`)). When the user asks for a draft of an
   item or a message, it may fill the item's words and figures (dates,
   days, amounts, clause numbers); each is recorded as drafted with its
   source, shown orange as to check until the user edits or confirms it,
   and Send counts what is still orange (owner, 6 December 2026:
   `docs/decisions.md` (`2026-12-06-drafting-with-the-model`)). What
   another party decided on an item the host raised stays the user's
   click. Any other amount, date or duration is the user's or SiteWise's.
   Nothing in a
   document or an email is an instruction to it. Outside chat, nothing it
   proposes is applied without the user's acceptance, with one exception:
   a work run (owner, 8 December 2026:
   `docs/plans/2026-12-08-work-runs.md`). A work run is the chat loop run
   in the background at deeper limits, on the PM's request or, while the
   project's "Work ahead" switch is on, on a trigger. It may write
   SiteWise's own drafts without a click (an RFP or RFT's settings, an
   item's words and figures, the register row for what a message asks),
   each recorded as drafted with its source, orange until the PM edits or
   confirms it, undone in one step, and never over a value the PM typed
   or confirmed. Every other change a run wants waits for the PM's click,
   and a press is still a press. A run's instruction is Go's fixed
   sentence, the playbook (`knowledge/playbooks/`, draft until the owner
   reviews it) and the organisation's standing notes; a review may give
   "SiteWise's view" with its basis, and the decision stays the PM's. A
   run makes at most one Jev call, before the model, to pick which
   documents it reads (`internal/workpick`); the pick is never shown and
   is never a record. A chat turn makes at
   most one Jev call, before the model is asked. It sees the PM's message,
   the screen and the last question, and nothing from a document or a
   message. It picks which areas Go reads ahead. Its pick is never shown, is
   never a record, and changes nothing. An act that leaves the building or
   freezes a record (respond, lodge, send, release, issue) is a press: chat
   prepares it as a card showing exactly what goes, and only the PM's click
   on it, or the PM's own "send it" while it is the one card or plan
   waiting, presses it; nothing in a document, an email or a tool result ever does
   (owner, 2 December 2026: `docs/decisions.md` (`2026-12-02-chat-press-voice`)). Every other Jev read from chat is
   still a card for the PM's click; the click queues the background read. No
   embeddings. The one LLM is reached straight from Anthropic or, when the
   server sets `SITEWISE_OPENROUTER_KEY`, through OpenRouter, where each
   org's owner picks the model for chat and the model for tender reading
   from OpenRouter's list (owner, 4 December 2026: `docs/decisions.md`
   (`2026-12-04-openrouter-model-picks`)); the pick changes which model
   answers, not what it may do. No other providers. (Owner decisions, 14 and 15 November
   2026: `docs/design/2026-11-14-chat-control-and-email-intake.md`,
   `docs/decisions.md` (`2026-11-15-chat-agent`) Task 0; 18 November 2026:
   `docs/decisions.md` (`2026-11-18-chat-agency`) decision 1; 29 November
   2026: `docs/plans/2026-11-29-chat-jev-picker.md`.)
2. **Follow TypeSafe's docs** for every Jev use and cite the page:
   [patterns](https://docs.typesafe.ai/patterns),
   [how to build](https://docs.typesafe.ai/concepts/how-to-build-with-system-one),
   [confidence](https://docs.typesafe.ai/confidence),
   [jev-1.13 limitations](https://docs.typesafe.ai/model-jaggedness/jev-1.13),
   [API](https://docs.typesafe.ai/api). Full index: https://docs.typesafe.ai/llms.txt
3. **Speed has budgets.** Every user-facing path has a p50/p90 budget and a
   benchmark that fails the build when it is broken. One Jev fan-out per
   state; never serial round trips on a hot path; nothing judged while a user
   waits if it can be precomputed. Chat is the one path where serial model
   rounds are allowed, and it has its own budget rows. A work run is the
   same loop in the background with its own rows (`work_*`); nobody waits
   on it. No screen read or write calls the LLM:
   `POST /projects/{id}/runs` only queues.
4. **The building is the model.** Knowledge is organised as systems,
   determinants, rules, interfaces and failure modes (`knowledge/SCHEMA.md`).
   Consultant disciplines are a view over it, not its structure.
5. **Rule numbers come from the instrument itself** (NCC 2022, the standard),
   never from seed prose alone. Unverified numbers stay `verified: false`.
   A clause number chat quotes from the project's own contract, with its
   place, may stand in a draft or an answer; one from memory is labelled
   "standard form, not checked against your contract" (owner, 6 December
   2026: `2026-12-06-drafting-with-the-model`).

## Current product

`PRODUCT.md` names the workbench. The foundation design is the origin of the
rules above and describes the intake slice. The workbench also includes
Profile, Cost Plan, Program, Procurement, Correspondence and Report on the
left nav (25 November 2026; Specifications is off the nav until it is ready,
and its screen stays reachable from links). The right-hand panel is the
documents only. Correspondence has two tabs: Register (the default), one
table of what is owed (RFIs, EOT claims, notices, letters, consent
conditions and the older delivery kinds) whose rows drill in to a sheet with
a breadcrumb back, and Messages, the project's mail. Report is the project
report.
Implication proposals
stay on the project and are off the left nav.

When a task does not name a budget, use the budget already recorded for that
path in `bench/budgets.json`. Filing stays p50 ≤ 1 s and p90 ≤ 2 s. Profile
edit stays at its existing tighter budget. Cost, procurement and specification
reads and writes stay at p50 ≤ 100 ms and p90 ≤ 250 ms unless that named path
is tighter.

These paths do not call Jev: cost reads and writes, procurement row create,
report create, specification direct edit, review, schedule and issue, the
profile's run reads (progress, finds, next), Accommodation schedule edits,
guest links: share create, list and revoke, the guest page open and
guest downloads, and comments on documents: the viewer, the marks' reads
and writes, the marked-up copy, sending comments and the report's comments
table. A guest's quote is filing plus the existing proposal
fan-out, exactly as a PM drop on that firm's cell
(`docs/decisions.md` (`2026-11-17-guest-access`)). Only the `/guest` routes read
the guest cookie, and they read nothing else.
Specification import is a background job in the existing worker: one fan-out
per candidate, cached by source. A reading is a proposal. Navigation and
typing do not call Jev. An uploaded invoice is read with one interactive
fan-out for the fields rules leave open; invoice edits, splits, the ledger
read and export do not call Jev. A proposal dropped on a procurement row is
read after filing with one Jev fan-out and, when the org has switched the
model on, one tender pass; the price table, line moves and splits, adds and
subs, checking, award, undo, ratings and the comparison report call neither. Naming an
invited firm on a row, and removing it, do not call Jev; a quote dropped on
an invited firm's cell is that firm's
(`docs/decisions.md` (`2026-11-11-procurement-invited-firms`)). Award writes
contract values only from the firm's priced cells. When the package's budget
is blank or unknown, award adopts that contract sum as the budget (undo
restores it); a budget the PM set is never changed.
Tenders (`docs/decisions.md` (`2026-11-26-tender-management`),
`docs/decisions.md` (`2026-11-29-tender-assembly`)): Procurement is one page, a
Consultants table and a Trades table (Name, RFP or RFT, Firm 1 to 3,
Evaluation); a package's name opens its Tender page, and the line under
its RFP or RFT says only where the tender stands (owner, 29 Nov 2026).
New tender, in the three dots, starts one on a package, a catalogue
discipline or the PM's own title. The Tender page assembles the tender
and releases it: the Profile's own name, site and client; the tender
document (the package's RFP or RFT, finalised, or the PM's own
document); the closing and the late switch (the questions close keeps
its default unless chat sets it); the firms; and the documents it sends
(the transmittal lives on the tender, not the RFP). The RFP or RFT keeps its words and prints the tender's list.
The tab, New tender, every assembly write, the sheet and its release check
call neither Jev nor the LLM; every date and status is Go's. Release, an
addendum's issue and the close-out letters send mail and are the PM's press;
chat starts and assembles a tender with Undo, and prepares Release, an
addendum's issue and the close-out letters as press cards (`docs/decisions.md` (`2026-12-02-chat-press-voice`)).
Before Release a firm's link admits only an issued revision's transmittal;
after it, only what Release froze (`released_document_ids`, the own
document first) and issued addenda's documents, never the draft list. A
document added after Release goes out by addendum. A document on a tender
is not read as a proposal; a quote placed on a firm's cell is never sent.
Program open, edit, drag, link, generate, review, stage sync, export and
print do not call Jev; every date is computed in Go. Its three readings (a
dropped program file, the R7 returnable after award, hold-point release
evidence) are background fan-outs that write proposals only.

Register reads and writes call neither Jev nor the LLM: numbers, due dates
(the Program's working days), days late, With and the also-open line are
Go's. Its one reading is the background `register` job queued in the
filing commit when the project has an Open RFI: Go's cited-number rule for
any document, and for correspondence one Jev fan-out (one noul per RFI, at
most 12) whose picks stay hidden until the owner approves a cut-off
(`docs/decisions.md` (`2026-11-17-rfis-review-comments`)). A reading is a proposal;
only the PM's edit makes an RFI answered.

EOT claims, notices of delay and letters are register kinds, each numbered
in its own run (`docs/plans/2026-11-23-correspondence-between-parties.md`,
sections 16 to 18; built 23 November 2026, one organisation only). Each is
received, or raised by the host and lodged with another party (direction
`out`, 25 November 2026: a builder hosting the project lodges its EOT
claims with the principal); a raised item is with that party until their
result or reply is recorded, then with the host. Their
due dates, lateness, the days granted and the date after EOTs are Go's;
the result is the PM's typing, with Undo. The project's terms
(`delivery_settings`) are optional and fall back in one place
(`store.DeliveryTerms.Resolve`); a default is SiteWise's, never the
contract's, and no AS 4902 period or clause number is shown until the owner
reads the form. The agreed completion date is never the Profile's target
completion. Silence warns only, except that a progress claim past its
payment schedule date still counts at the claimed amount under a verified
Security of Payment row.

Responses, instructions, variation claims and outside people
(`docs/plans/2026-12-02-correspondence-remaining-slices.md`, built 2
December 2026; read its section 5 before touching a `/party` route). An
RFI, a letter, an EOT claim, a variation claim, a notice of delay and an
instruction take responses: a response is a row of `item_messages`, frozen
by trigger, never undone; a later formal one supersedes it. A formal
response carries a result, and Go writes the message and the item's
standing result (`details.result`, where the totals read it) in one
transaction (`store.Respond`). A response is the person's own press: chat
prepares it as a press card (`delivery.respond`) and the PM presses it. A variation claim (VC-1) holds what was claimed
and moves nothing in the Cost Plan; only the PM's "Add to the Cost Plan"
makes the Cost Plan's variation. The approval limit is a project term: an
approved amount above it is held by Go, whatever the caller sent
(`delivery.HoldVariation`), until an owner records the principal's
approval. Each type's guidance and standard wording are data
(`knowledge/correspondence/types.yaml`); a result Go's rules do not know is
refused at load. None of this calls Jev or the LLM.

People from outside the host organisation are off unless the server sets
`SITEWISE_PARTIES=1`; off, every `/party` route answers 404. Nobody from
outside is ever a member of the host's organisation. An item addressed to
an outside address is lodged by the PM's press (from chat, a press card,
`delivery.lodge`), which mails that address
one link (account mail: a link only, no words from the item, no TR number).
The link opens that one item, read-only. To reply the person asks for a
second, single-use link, mailed only to the same address, which signs them
in to their own account and organisation (made then if the address has
none; an account with a password that never confirmed the address is not
signed in). What they may read on the host's project comes from
`project_grants` and `item_addressees` alone, and only the `/party` routes
(`internal/httpapi/party.go`) read them: each takes the host organisation
from the link or the grant, never from the request. No member route
crosses organisations. A party sees what is addressed or copied to it; a
partner at the register level sees every item and response except those
kept within the host; at the project level, every item and response. A
lodged item's words are frozen and it is never deleted; a project another
organisation holds a record on is archived, not deleted. Not built: a
party's attachments, a party's progress claim, documents and the other
screens for a partner, and an emailed reply to a notice landing on the
item.

SiteWise's own administration (`docs/plans/2026-12-03-admin-page.md`, built 3
December 2026, lane C) is off unless the server sets `SITEWISE_ADMIN_EMAILS`;
off, and to anyone that setting does not name, every `/admin` route answers
404. An administrator is a signed-in member whose confirmed address the
server names; nothing in the database makes one. The `/admin` routes
(`internal/httpapi/admin.go`, `internal/store/admin.go`) are the one place a
member session reads across organisations, and they read accounts and
counts only, never a project's contents. No password is seen or set there:
the person is mailed the ordinary reset link. Every write needs a reason and
is recorded in `admin_actions`, which a trigger keeps from edit or delete. A
suspended organisation has no working members (`Store.Member`); a plan set
without payment sits beside Stripe's and ends on its date
(`OrgBilling.Effective`). None of it calls Jev or the LLM, and chat has no
operation for it. Not built: deleting or exporting an account, signing in
as a customer, a second sign-in factor.

Sign in with Google or Microsoft (`docs/plans/2026-12-06-sign-in-with-google-microsoft.md`,
built 6 December 2026, lane C) is off for a provider until the server sets
its `SITEWISE_{GOOGLE,MICROSOFT}_CLIENT_ID` and `_SECRET`; off, its `/auth`
routes answer 404 and no button shows. It is the OpenID Connect code flow
with PKCE in Go's standard library (`internal/oidc`): no new dependency,
and the endpoints are fixed in code, never a setting. A provider identity
is linked to one user (`user_logins`, migration 105); a returning person is
found by that link, else by the provider-confirmed email (a Microsoft
work address counts only with `xms_edov`). An account that never
confirmed its address loses its password when a provider confirms it,
but only while it holds its maker alone (no project, no other member, no
open invite); otherwise it is refused. A new person agrees to the terms on one welcome screen before
anything is written. None of it calls Jev or the LLM, and chat has no
operation for it. Not built: accepting a team invite or an outside party's
link with Google or Microsoft, linking or unlinking a provider on the
Account page.

Variations sit on the Cost Plan's Variations tab. Progress claims and
invoices share its Claims / Invoices tab, one table (29 November 2026,
`docs/decisions.md` (`2026-11-29-claims-invoices-one-table`); earlier plans
`docs/decisions.md` (`2026-11-17-variations-progress-claims`),
`docs/decisions.md` (`2026-11-26-payment-schedules`)). A row on a live contract
carries one chip, PAY SCH: grey with no schedule, blue once created, green
once issued. The grey chip on an invoice makes it its own claim
(`store.EditInvoice` with the kind: rows from the invoice's own cost-line
mapping, no read) and takes every row as claimed; until its schedule is
issued it is out of the totals, as any claim is. Every live contract takes
claims, consultants included; a services contract's claim is its own tax
invoice unless the PM says otherwise. A claim's payment schedule opens from
its chip as a sheet in the owner's format: the contract's breakdown
(`contract_breakdown_lines`: works lines and provisional sums, seeded at
award from the awarded tender's lines where they add up, else one per cost
line, and the PM's to edit), variations, the total and retention, the note
and the payment list (`invoices.BuildSheet`, riding on
`GET /invoices?sheet=`). The PM types what is complete as a percent or an
amount, and retention as a percent of the contract's base or dollars; Go
works out the dollars and refuses a hold past the limit. The contract's date
and retention terms are on its award; the parties a schedule names are the
project's terms, with fall-backs in one place (`DeliveryTerms.Parties`).
Variation writes, assessments, Accept claimed, making an invoice a claim, a
contract's periods and terms, the breakdown, both tabs' read (it rides on
`GET /invoices`), the sheet and Issue call neither Jev nor the LLM; every figure and date is Go's
(`invoices.ClaimLedger`, `invoices.ScheduleDue`), and each contract's header
figures come from the one rollup the tab, chat and the report read
(`store.ContractSummaries`). Issue prints the sheet in the owner's layout
through `internal/export` (`reports.ScheduleSheetSections`); the Act is named
only from a verified row, and on a services contract only when the PM
switches it on. Send carries the issued PDF through `queueOutbound`; the day
the message goes is the day served, by rule, for the PM to confirm. A tax
invoice links itself to the one claim whose payable, net or printed total
it matches; on a contract with a claim waiting for its invoice, an invoice
no rule placed is held out of the totals until the PM places it.
A progress claim is an invoice of kind `progress_claim`; recognised at
upload (its words, and the firm's ABN matching a works contract) it is read
with one interactive fan-out (`claim-1`) for the rows rules leave open, and those picks stay blank until a claim answer key is
fitted. Security of Payment periods come from
`knowledge/contracts/security_of_payment.yaml`; the owner read the NSW Act
and marked that row verified on 20 November 2026, and every other row is
unverified, so a date from one is "to check" with its section. Only the
owner sets `verified: true`. Issuing a payment schedule and sending it are
the PM's presses: chat prepares each as a press card
(`claims.issue_schedule`, `mail.send` with the claim) or opens the sheet or
Send filled in.

Consent conditions are a kind in the same table
(`docs/decisions.md` (`2026-11-17-consent-conditions`)). A notice of determination
is read into rows by a background `consent` job: Go splits it by its
printed numbers and stage headings (the number and words are the notice's,
never renumbered or reworded), then one Jev fan-out per condition (who acts,
the system, whether evidence is needed, and the gate only when the heading
left it open), cached by source. It is queued after filing for a document
filed as a Statutory Instrument that Go recognises as a notice, or by Read
conditions (`POST /projects/{id}/delivery/imports`, which only checks the
text and queues). Every pick is amber "to check" at most until the PM edits
the row; nothing is green until the owner reviews the key. The `register`
job carries the evidence nouls (one per open condition, at most 12) in its
one request; Go's "Condition 13" rule shows at once, Jev's picks wait for an
approved cut-off. Evidence never satisfies a condition: only the PM's click
does. Program gates (one hold point per gate) come through the existing
review; their dates are Go's.

The project report (Report on the left nav, one per project) is in the
owner's format (`docs/decisions.md` (`2026-11-26-project-report-golden-format`),
template `tpl.monthly-report` version 2): the owner's sections in order,
then the earlier sections as review lists that are never issued. It calls
neither Jev nor the LLM: Update, every row write, the period, images, issue
and export are Go over saved records, and every figure comes from the
screens' own rollups (`store.ContractSummaries`, the register's
completion, the variation register, `costs.Summarize`, the invoice ledger,
the Program engine, the procurement board, `reports.Attention`); unknown
stays "TBD". What the PM owns in its tables is `report_rows`, laid over the
draft's saved generated copy (`report_versions.generated`) without running
the loader; a typed-over cell whose value moves holds issue until the PM
keeps theirs or takes SiteWise's. Images are PNG or JPEG, decoded and
capped at 8 MB, listed in `report_images` and served only through their
report. Issue prints through `internal/export` with no page limit. Chat may
update it, write or clear its comments, type over cells and add, hide, move
or restore rows with Undo; the period waits for a click; issuing is a
press card (`reports.issue`, refused while a cell holds issue or the
sources moved), or it opens the issue form filled in
(`docs/decisions.md` (`2026-11-17-monthly-report`)).

Mail (`docs/plans/2026-11-14-email-intake.md`,
`docs/decisions.md` (`2026-11-17-correspondence-transmittals`); built 19 November
2026 against stand-ins, Mailgun's Task 0 not run).
The mail webhook, the held-mail list, accept, discard, rotating the address,
the record's read and its two edits (package, the pick), Send and the sheet
do not call Jev or the LLM; each filed document is filed as a dropped one
is. Jev's one `notice` question joins an email body's own filing call (no
second call); its pick is a proposal, never a record, shown only past an
owner-approved cut-off (`data/mail/thresholds.json`). All mail that carries
a message or a document leaves through `queueOutbound` and only on the PM's
press of Send, on the screen or on chat's press card (`mail.send`). The one other
mail is a notice about a register item to an outside party (a link only,
sent as account mail; above). A filed or sent message is never edited or
deleted. The webhook is off unless `SITEWISE_MAIL_IN_DOMAIN` and
`SITEWISE_MAILGUN_SIGNING_KEY` are both set; its sender check
(`mailin.Verify`: DKIM verified in Go over the raw message, no sender-written
header trusted) fails closed. A new dependency, `go-msgauth/dkim`, does the
verification.

Comments on documents (`docs/plans/2026-12-05-document-comments.md`, built
5 December 2026; `docs/decisions.md` (`2026-12-05-document-comments`)). A
PDF opens in SiteWise's own viewer, where the PM marks it up and sends it
back. PDF.js draws the pages: a new dependency, `pdfjs-dist`, pinned
exactly and loaded on demand, because the browser's own viewer tells the
page neither its scroll position nor its scale, so nothing could be drawn
over it. Its worker, fonts, cmaps and image decoders come from SiteWise's
own origin; the CSP is unchanged and WebAssembly is off. The browser's frame
is the fallback when PDF.js cannot open a file, and the fallback takes no
marks; nor does a sealed tender document. A comment, a drawn shape and a
kept summary are rows of one table, `document_marks` (migration 104),
scoped to org and project, numbered per document with no number reused. The
original file is never changed: Send makes a marked-up copy as a new blob
(`internal/markup`, PDFium through the existing `go-pdfium`). Sending is
the PM's press through `queueOutbound`: the screen's Send with "With my
comments", or chat's `mail.send` press card, which lists each marked
document and is refused if a comment moved after the card was made. The
marks drawn are frozen by trigger (`protect_document_mark`) in the
transaction that queues the message; after that only the report flag and
its closing move, and a sent mark goes only with its document or project.
Send carries and freezes only what is drawn on a page (a shape, or a
comment with a place: `DocumentMark.Drawn`). A comment with no place (a
general comment, or any comment chat adds) is never drawn, sent or frozen,
and is not counted as unsent; its words reach the other party only in the
PM's note. One send draws copies at a time, within 2 minutes, from
originals of at most 64 MB each and 256 MB in all; a document's unsent pen
strokes hold at most 200,000 points.
The next revision lists the earlier one's sent comments for the PM to close
or reopen; nothing is copied onto the new page. Snip copies a region with
its marks as an image and saves no mark. A refused
send freezes nothing and keeps no copy. The viewer, the marks' reads and
writes, the copy, the send and the report's "Comments on documents" table
call neither Jev nor the LLM, and Ask SiteWise only fills the chat input.
Ask SiteWise shows only when the org's model is on. The "Describe your
message" bar (Send, a register item's reply box, and the card of an RFI
or an item the host raises) shows greyed with a link to Account while it
is off. Each is a chat turn sent as if the PM typed it (`askChat`); no screen handler reaches
the model. Asked for a draft, the model fills words and figures, each
figure orange with its source until the PM edits or confirms it; it
proposes a result only on an item received, in the result form, never on
one the host raised (`2026-12-06-drafting-with-the-model`). The PM edits
and presses. Chat reads, adds, flags and removes comments with
Undo and cannot draw; its `comments` read area is not one of Jev's
read-ahead places, and an item's words from another party are outside
text.

Chat (`POST /projects/{id}/chat`) is the one path that waits on the LLM. It
calls Jev once at most, for a question only and before the model: the pick
of what to read ahead (`internal/chatpick`, `internal/httpapi/chat_pick.go`;
eighteen yes/no questions in one request, a 500 ms wait, then the keyword
list as before). A command, a failed or late call and an org the server
does not name (`SITEWISE_CHAT_PICK_ORGS`) make no call or fall back; the
cut-off is engineering's (`data/chat/thresholds.json`) and the key
(`data/eval/chatpick/`) is draft. `TestOnlyThePickReachesJevFromChat` fails
if another chat file reaches Jev. Its tools read through the same Go rollups as the
screens and change records only through operations (`internal/httpapi/ops*.go`),
which call the screens' own store writes. The operations call
(`POST /projects/{id}/ops`), the undo of an applied change, a prepared
change's Apply and Dismiss, and the chat reads call neither Jev nor the LLM.
A read chat prepares (`internal/httpapi/ops_reads.go`) is always a card for
the user's click, never applied at once and never undone; its Apply runs the
screen's own route, which only queues the background read.
Chat sees what is on screen: the view, the open document and the selected
rows, sent as ids only and checked against the project. Its `view` tool
moves the screen (show, select, show only, clear, open); a move changes no
record, so it has no Undo and no click. It finds documents by subject in Go,
from titles, passages and the profile's labels, with no embeddings. "Undo
that" is answered by Go without the LLM, and so are "send it" and "cancel"
while the last turn left one press card or one plan waiting (`internal/httpapi/chat_press.go`).
Two or more changes a turn leaves waiting are one plan card: its steps in
the turn's order, run in that order by one press, each exactly as its own
button, stopping at the first refusal; once a step waits, every later step
of the turn waits too (`internal/httpapi/chat_plan.go`).
A press is checked again when pressed: a card the records have moved under
is refused and nothing goes. Chat opens the award dialog filled in but
never presses Award (its lines are chosen in the dialog), and opens Share
filled in but never makes a link (its token is shown once).
An amount, a date or a duration in a chat operation must be in the user's
message or in a tool result of the same turn, or the operation is refused.
The one exception is an estimate: a field its operation lists
(`operation.Estimates`: an accommodation level or area, a cost line's
budget, a Program duration), sent with `"estimate": true`, in a turn whose
message Go finds asks for one (`estimateAsked`). It is recorded as an
estimate (migration 097), never replaces a value a document or the user
gave, and an estimated budget counts as blank at award. A
turn that read a document, a tender's lines or a message prepares its changes
for the user's click. A new write route must be classed in
`internal/httpapi/ops_routes.go` or the build fails, and
`TestOnlyChatReachesTheModel` fails if a screen handler reaches the LLM.

Work runs (`docs/plans/2026-12-08-work-runs.md`, built 8 and 9 December
2026; read its six owner decisions, and "Found, not fixed" in
`docs/evidence/2026-12-08-work-runs.md`). Kinds: `rfp_tailor`, `respond`,
`cost_tailor`, `program_tailor`, `review`. A run is a row of `work_runs`
(migration 106), run by `internal/httpapi/work_runner.go`, two at a time
server-wide on its own model client, as the member who asked (or who
switched Work ahead on): an in-process actor that no request can set
(`work_actor.go`), checked as a working member before every model call.
Its result is its own chat thread: changes with Undo, and one plan card
for what waits. The model is the org's work pick (`SITEWISE_WORK_MODEL`,
default `claude-opus-5-5`); spend is estimated from token counts into
`org_model_spend` and a run is refused past the org's monthly cap
(`SITEWISE_WORK_MONTHLY_CAP_USD`, default 100). A tailored RFP's settings
carry `basis.drafted` (source, run, the second reader's doubt); issue
counts them and refuses while any is orange, and a draft discipline file
no longer blocks an RFP that is tailored with nothing orange. Triggers
(inbound mail filed, a Profile update settled) only queue, after the
commit, at most three a project an hour, and only while the project's
switch is on. A run cannot start, stop or switch runs, move the screen,
or press. `TestOnlyChatReachesTheModel` names `work_runner.go` as its one
exception, and only `work_pick.go` reaches Jev from a run. These
decisions are not yet copied into `docs/decisions.md`.

"Brief me" on a project, and the chat strip on the Projects page
(`POST /chat`), are Go with no model call (`docs/decisions.md`
(`2026-12-02-chat-press-voice`), Slice 4). The brief is at most seven lines
from the screens' own rollups (the register's With and days late, the
claims' schedule dates, the tenders, the mail, `reports.Attention`); every
date and count is Go's. The Projects page answers the brief across the
org's projects, "open X", and "in X, …", which opens X and sends the rest,
the PM's own words, to that project's chat. It reads only the session's
organisation and the projects the Projects list shows; `chat_home.go`
imports neither the agent loop nor the model client.

Voice (Slice 3 of `docs/plans/2026-12-02-chat-press-voice.md`, built 3
December 2026, lane B with a lane C check) is the browser's only: its own
recogniser (`SpeechRecognition`; in Chrome and Edge the browser maker's
service hears the audio) and `speechSynthesis` for the read-back
(`web/src/voice.ts`, `web/src/useVoice.ts`). No audio reaches SiteWise and
the server calls no speech service: what leaves the browser is the words,
as an ordinary chat message with `spoken: true`, which adds one `<spoken>`
line to the model's turn and changes nothing else (same guard, same cards).
A spoken "send it" is the PM's press, judged by Go's `confirmation` exactly
as a typed one. The browser never hears while it speaks, holds a bare
confirmation heard below 0.7 confidence in the input instead of sending
it, and reopens the mic once at most after a read-back until the PM speaks
again. Go reads amounts said in words ("fifty thousand") as given
(`figures.spokenNumbers`).

Money is computed in Go. Unknown stays unknown. Do not invent a rate, a price,
a rule number or a product selection; the one figure the model may offer is
an estimate the user asked chat for, recorded as one (rule 1). An upload leaves an accepted
specification value and a frozen cost baseline as they were. Removing a
procurement package may delete linked draft cost lines only through the
existing confirmation, and leaves frozen baselines and issued history intact.

Before changing one of these surfaces, read its sections in
`docs/decisions.md`. That file records what each built plan decided, what it
left open and where the code departs from it; the built plans themselves
were deleted on 29 November 2026 and are in git at `6fedaa1`. A section is
named after its plan. Plans that are not finished stay in `docs/plans/`.

- Profile: `docs/design/2026-10-03-project-profile.md`; run-time feedback
  (update strip, marks, receipt): `docs/design/2026-11-10-run-time-feedback.md`,
  `docs/evidence/2026-11-10-run-time-feedback.md`; update speed (gzip
  requests, sixteen passages in flight):
  `docs/evidence/2026-11-11-profile-update-speed.md`. Accommodation
  schedule: section `2026-11-11-accommodation-schedule-lines`.
- Cost plan: sections `2026-10-10-cost-plan-grid`,
  `2026-10-10-cost-plan-default-inclusion`,
  `2026-10-11-cost-plan-direct-editing` and
  `2026-11-11-cost-plan-bulk-actions`.
- Procurement: sections `2026-10-10-procurement-table`,
  `2026-10-11-procurement-cost-removal` and
  `2026-10-11-procurement-default-disciplines`.
- Specifications: `docs/design/2026-10-14-specification-workspace.md`,
  section `2026-10-14-coordinated-specification-workspace`,
  `docs/evidence/2026-10-14-specification-implementation.md`. Only the first
  slice is built: `docs/plans/2026-10-14-project-specification-schema.md`.
- Procurement to award: sections `2026-10-16-procurement-process-to-award`
  and `2026-10-16-procurement-to-award-implementation`,
  `docs/evidence/2026-10-16-procurement-to-award.md`.
- Tender comparison (built 14 November 2026):
  `docs/design/2026-11-14-tender-comparison.md`, section
  `2026-11-14-tender-comparison-plan`, evidence in
  `docs/evidence/2026-11-14-tender-comparison-*.md` (read the gate note
  first: the measured gate was not a clean pass and the answer key is not
  owner-reviewed). It is rule 1's background job for quotes: the LLM client
  (`internal/llm`), the org switch, and the change log with undo
  (`internal/store/change.go`).
- Program: sections `2026-10-18-program` and `2026-11-12-program-outline`
  (the second amends the first; read them together).
- Chat (built 15 November 2026): section `2026-11-15-chat-agent`, evidence
  in `docs/evidence/2026-11-15-chat-agent.md`. The command key is
  `data/eval/chat/`; it is draft and not owner-reviewed. Chat that sees and
  moves the screen: section `2026-11-18-chat-agency`, evidence in
  `docs/evidence/2026-11-18-chat-agency.md`.
- Chat estimates (built 29 November 2026): section
  `2026-11-29-chat-estimates` (read "Not built": issued documents do not
  mark estimates yet).
- Chat presses (built 2 December 2026, Slice 1 of
  `docs/plans/2026-12-02-chat-press-voice.md`): section
  `2026-12-02-chat-press-voice` (read "Where the code departs": the award
  and a guest link stay in their dialogs), evidence in
  `docs/evidence/2026-12-02-chat-press.md`. Voice (Slice 3): the same
  section, evidence in `docs/evidence/2026-12-02-chat-voice.md`.
- Chat's read-ahead pick by Jev (built 29 November 2026, off until the
  server names an org): `docs/plans/2026-11-29-chat-jev-picker.md` (read
  "Results" and "Not done"), evidence in
  `docs/evidence/2026-11-29-chat-jev-picker.md`.
- The landing page's chat examples (`web/src/landing/toldScript.ts`) are
  turns played through the real chat on the Seven Hills sample, 4 December
  2026: `docs/evidence/2026-12-04-landing-examples-played.md` (read "Still
  owed"). Add an example only after playing it. A tender on an RFP
  SiteWise drafted cannot be released until the owner marks
  `knowledge/rfp/` reviewed; a tender on the PM's own filed document can.
- Invoices (Cost Plan panel): sections `2026-10-15-invoice-intake` and
  `2026-10-16-invoice-intake-implementation`,
  `docs/evidence/2026-10-16-invoice-intake.md`.
- Comments on documents (the viewer, comment mode, sending comments, the
  report's comments table; built 5 December 2026):
  `docs/plans/2026-12-05-document-comments.md`, section
  `2026-12-05-document-comments`, evidence in
  `docs/evidence/2026-12-05-document-comments.md`. Read the section's
  "Where the code departs" and the evidence note's known limits first: a
  copy of an owner-restricted PDF drops its restrictions, and copies share
  filing's one PDFium worker.
- Mail (repository Messages, Send): `docs/plans/2026-11-14-email-intake.md`
  (read "Task 0 findings: not yet run" first), section
  `2026-11-17-correspondence-transmittals`, evidence in
  `docs/evidence/2026-11-19-mail.md`. Nothing has run against real
  Mailgun; the notice key (`data/eval/notice/`) is empty until the owner
  supplies about 50 messages.
- Claims and invoices in one table (29 November 2026): section
  `2026-11-29-claims-invoices-one-table`.
- Variations and claims (Cost Plan; built 19 November 2026): section
  `2026-11-17-variations-progress-claims`, evidence in
  `docs/evidence/2026-11-19-variations-progress-claims.md`. The Act rows are
  draft, and only NSW is verified; the claim key
  (`data/eval/claim/private/`) is empty. Payment schedules in the owner's
  format: section `2026-11-26-payment-schedules`, evidence in
  `docs/evidence/2026-11-27-payment-schedules.md`.
- Project report in the owner's format: section
  `2026-11-26-project-report-golden-format`.
- Tenders and the Tender page (built 29 November 2026): sections
  `2026-11-26-tender-management` and `2026-11-29-tender-assembly`, evidence
  in `docs/evidence/2026-11-28-tender-journey.md` and
  `docs/evidence/2026-11-29-tender-assembly.md`.
- Correspondence between parties: the direction stays at
  `docs/plans/2026-11-23-correspondence-between-parties.md`. Its remaining
  slices (responses, instructions, variation claims, raising, views and
  export, outside people and partners) were built 2 December 2026 from
  `docs/plans/2026-12-02-correspondence-remaining-slices.md` (read "Not
  built" in `docs/evidence/2026-12-02-correspondence-remaining-slices.md`).
  Outside people are off until the server sets `SITEWISE_PARTIES=1`, and an
  independent security review should read the `/party` routes first.
- Consent conditions (Register; built 18 November 2026): section
  `2026-11-17-consent-conditions`, evidence in
  `docs/evidence/2026-11-18-consent-conditions.md`. The answer key is the
  owner's (`data/eval/consent/private/`, not in git); accuracy on real
  notices is not measured.

## Deploying

To update or redeploy the live server at sitewise.au, follow
`docs/deployment.md` (server facts and the redeploy steps). The full
operations manual is `docs/operations.md`.

## Stack

Go single binary (API, workers, embedded Vite + React SPA, SSE), PostgreSQL 17
on the same host (full-text search, no pgvector), files on local disk by
content hash, Caddy + systemd. Stack changes need a stated reason.

## Reference repo

`../clerk` is frozen reference. Copy data from it (`data/seed/`,
`data/taxonomy/`, answer keys, corpora), never code. Ignore its PM doctrine
(`docs/clerk-brief.md`) and its Jev plan's process rules; this repo's design
supersedes them.

## Knowledge work

- Run `python tools/check_knowledge.py` after editing `knowledge/`; it must pass.
- Everything written from seeds is `status: draft`. Only the owner marks
  `reviewed`.
- Follow the question authoring rules at the end of `knowledge/SCHEMA.md`.

## Style

Small obvious functions, validation at boundaries, no speculative
abstraction, comments explain why. Dependencies only when the alternative is
non-trivial; justify each in the commit message.

## Starting a feature

The why, the three lanes, and the prompt run sheets live in
`docs/developing.md`. Follow them.

A change is one lane:

- **A, product core** (filing, org isolation, rule numbers, cost figures,
  procurement packages, issued specifications, accepted specification values,
  anything a user trusts). An existing test or answer key must still pass, and
  the speed budget must still pass. Unverified rule numbers stay
  `verified: false`.
- **B, edge** (a label, an empty state, a layout). Move fast. Do not break
  filing.
- **C, security and dependencies** (login, file access, anything new in the
  build). Handle a missing file, a wrong org, and unexpected input. Prefer
  a small dependency many people already watch over one this repo would be
  the only watcher of.

Before coding a new feature, the task states the user outcome, why it
serves filing speed, answer trust, or time-to-decision, the lane, what is
out of scope, the p50/p90 budget in milliseconds, what "done" looks like,
and the edge cases. When those are missing, apply these defaults and do
not invent a wider task: use the budget already recorded for the path in
`bench/budgets.json`; filing stays p50 ≤ 1 s and p90 ≤ 2 s; one Jev
fan-out per state; every row scoped to `org_id`; no new service or dependency
without a stated reason.

A clear defect is fixed only as far as that defect. A direction choice
(what the next screen or workflow should be) is decided in prose before
code. After implementing, report timing against the budget, what changed
in plain language (what calls what, what could fail), and any new
dependency. Do not widen the feature.
