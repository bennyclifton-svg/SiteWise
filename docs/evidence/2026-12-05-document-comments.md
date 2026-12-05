# Comments on documents: mark up, send back, keep and report

Date: 5 December 2026. Plan: `docs/plans/2026-12-05-document-comments.md`,
Slices 1 to 6. Decisions: `docs/decisions.md`
(`2026-12-05-document-comments`). Lanes C (the viewer: a new dependency and
file access), A (the record, the copy and the send) and B (layout). Built by
agents in one day, commits `a996908` to `3040111`, live since 6 December
2026 (see "Before and after the deploy"). The owner has not used it yet. No screenshots are attached to this
note.

## What was built

**Slice 1, the viewer (`a996908`).** PDF.js (`pdfjs-dist` 6.5.438, pinned
exactly) draws a PDF's pages in `web/src/PdfView.tsx`, loaded with a dynamic
`import()` so it is not in the main bundle. A Vite plugin
(`web/vite.config.ts`) serves its worker, standard fonts, cmaps and the
plain-JavaScript image decoders from SiteWise's own origin. The CSP line in
`internal/httpapi/server.go` is unchanged, and WebAssembly is off
(`useWasm: false`). The header is one row: a close cross, the number and
title, Filing and the three dots; the breadcrumb row is gone. A page and
zoom control sits at the foot of the page, and arrows (and Alt+Up, Alt+Down)
step through the documents panel in its displayed order. A one-page
document opens with the whole page in view. When PDF.js cannot open a file,
a password-protected one included, the browser's own frame is shown instead.

**Slice 2, the record (`4b861a7`).** Migration 104 adds `document_marks` and
`document_mark_numbers` (the highest number given per document, with no
capture trigger, so Undo never brings a number back into use). The trigger
`protect_document_mark` freezes a sent mark. Writes are captured for Undo in
the change log's new area `documents`. Routes: GET, POST, PATCH and DELETE
under `/projects/{id}/documents/{doc}/marks`; a sealed tender document takes
no marks, and another org's or project's document answers 404. The
documents list carries each document's count of unsent comments. Chat gains
the read area `comments` and the operations `documents.comment`,
`documents.comment_edit` and `documents.comment_remove`, each with Undo. The
`comments` area is held out of Jev's read-ahead pick (`notPlaces`).

**Slice 4, part one, the copy (`dcad44f`).** `internal/markup.Build` takes
the original file and the marks and returns a new PDF. It uses PDFium's page
editing through `go-pdfium` (already in the build), adding the marks as page
objects so the drawing stays vector. A page PDFium cannot write falls back to
gopdf's page import, then to a 150 dpi image of the page. Words are set in Go
Regular; a character the font lacks prints as "?". Placement is proved for
pages rotated 0, 90, 180 and 270 and for a crop box that does not start at
zero, by reading a token's position back out of the copy.

**Slice 3, comment mode (`b2c12d3`).** The Comment button turns on six tools
(Select, Comment, Box, Cloud, Line, Pen), red or blue, and Undo; redo is by
keys only. A mark's line width and text size come from the zoom at which it
is made and are saved with it. Every change saves at once. Comments are
numbered and listed in a column that takes Filing's place, with a line for a
general comment and a flag for the report. In a narrow viewer the page and
the column split the height. The Comment button counts every comment with
words; a documents row shows a pen and the count of unsent ones. Comment mode
stays on when the arrows step to the next document. Hide comments shows only
when the document has marks.

**Slice 4, the send (`3ee810f`).** `POST /projects/{id}/transmittals` takes
`comments` (`"marked"` or `"pack"`) and `track`. Each document with unsent
comments goes as a copy named "<number> <title> - comments.pdf". The marks
are frozen by id and version in the transaction that queues the message; a
mark that moved refuses the send with 409, and every refusal freezes nothing
and keeps no copy. A copy's message part carries no `document_id`. A
document whose unsent comments are all general goes as filed, and those
comments are frozen. `track` raises an outgoing letter linked to the
message; if that fails the send stands and the answer says so. The Send
dialog shows one extra group when a listed document has unsent comments. To
is filled from the sender of the message the document arrived on, else the
firm of its first submission with an email, else blank. Chat's `mail.send`
takes the same two fields, and its press card lists each marked document and
carries every comment's id and version, so a change after the card was made
refuses the press.

**Slice 5, chat, drafts and the report (`90d7e82`).** `askChat` in
`web/src/chatBrief.ts` lets a screen send a chat message, or place one in
the input, on the PM's click. Ask SiteWise… (the row menu and the viewer's
three dots, for a filed, unsealed document, with the org's model on) fills
the input with "Summarise this document."; the summary comes with a card
that keeps it as a general comment. Draft beside a register item's reply box
and at the Send dialog's cover note sends a chat message. Chat reads one
register item's words (`read area=delivery` with `item`); the read counts as
outside text unless the host raised the item, and also when a party's
response or a filed document's title is listed. `respond` joined the `view`
tool's dialogs. `knowledge/chat/system.md` gained "# Summaries and drafts".
The project report lists comments flagged in its period in a table, `notes`
("Comments on documents"), in section 06 between the design table and the
surveys table, left out when empty.

**Slice 7, the next revision and Snip.**
Both parts were built. A document that supersedes one with sent comments
lists them in comment mode under "From Rev A", each with a tick to close or
reopen it; chat has `documents.comment_close` with Undo. Snip (key S) copies
a region with its marks to the clipboard as a PNG, drawn again at about
1,600 px when the region would come out small, and "Add to report" puts it
in a row of the PM's own under 06 Design management. A To that Go filled in
for Send no longer replaces one the PM typed. Checked: Go tests
`TestCloseSentComment`, `TestCloseCommentFromTheNextRevision` and
`TestSendFillMarksASuggestedTo`; vitest for the snip's geometry; Playwright
`comments-revision.spec.ts` and the snip case (a 1600 by 986 image for a
small region of an A1 sheet at whole-page zoom). Not checked: a browser other
than Chromium, the snip's fallback to screen pixels, a chain of more than two
revisions.

## Timing against the plan's budgets (section 4)

| Path | Budget p50 / p90 | Measured p50 / p90 | Where measured |
|---|---|---|---|
| `document_marks_read` (one document's marks, 200 marks) | 50 / 150 ms | 2.1 / 2.8 ms | `TestDocumentMarksBudget`, local database |
| `document_marks_write` (create, edit or delete one mark) | 50 / 150 ms | 1.6 / 2.1 ms | same |
| `project_document_list` with the count | 50 / 150 ms (existing row) | 1.8 / 2.3 ms | `4b861a7` commit |
| `comments_copy` (one A1 sheet, 20 marks, to stored blob) | 500 / 1,000 ms | 133 / 141 ms | `TestCommentsSendBudgets` |
| `markup.Build` alone, four real A1 sheets, 20 marks | 500 / 1,000 ms | 37 to 196 / 40 to 342 ms | `TestRealSheets`, local files only |
| `comments_send` (five marked A1 sheets, press to answer) | 2,000 / 4,000 ms | 671 / 689 ms | `TestCommentsSendBudgets` |
| Viewer: click to first page drawn, A1 CAD sheets | 1,000 / 2,000 ms | 317 to 507 / 332 to 528 ms | `viewer-speed.spec.ts`, local e2e server, 12 runs each |
| Viewer: one zoom step drawn sharp | 1,000 / 2,000 ms | 262 to 313 / 265 to 319 ms | same |
| Report Update | existing row | not separately recorded | the whole Go suite ran with `90d7e82` |

The copy on the four real sheets is 70 to 89 KB larger than the original
(the embedded font). The zoom step's p90 figures are from the builder's
report; the commit message records its p50 only. `TestRealSheets` and
`viewer-speed.spec.ts` run only when a local drawing is named
(`SITEWISE_MARKUP_SHEETS`, `SITEWISE_VIEWER_SHEET`), because client
drawings are never committed; elsewhere they skip.

## Checks run (from the commit messages)

All Go tests on the shared test database with `-p 1`.

- `a996908`: `npm run build`; vitest (only the three known failures in the
  Program engine); Playwright intake, register-edit, chat-view,
  visual-identity, the OCR specs and the new viewer spec, 21 passed.
- `4b861a7`: `go build`, `go vet`, `go test -count=1 -p 1` over store,
  httpapi, latency and db, failing only where they fail without this change.
- `dcad44f`: `go test ./internal/markup/...`, `go build ./...`, `go vet`.
- `b2c12d3`: `npm run build`; vitest 367 passed (the three known failures
  only); Playwright comments, viewer, intake, register-edit and chat-view,
  20 passed.
- `3ee810f`: `go build`, `go vet`, `go test -count=1 -p 1` over markup,
  store, httpapi, latency and db (known failures only); `npm run build`;
  vitest; Playwright, 34 passed over ten specs.
- `90d7e82`: `go build`, `go vet`, the whole Go suite with `-p 1` (only the
  four failures that fail without this change: `TestTransmittalPools`,
  `TestTransmittalFromAndGlobalCap`, `TestMeridianAnswerKey`,
  `TestTaxInvoiceLinkRuleCases`, the last flaky); `npm run build`; vitest;
  Playwright 34 passed; the offline chat-eval cases `cm1` to `cm3`.

This note was written without running any test; only
`python tools/check_knowledge.py` was run after writing it.

## Not checked

- A real print dialog.
- A scanned JBIG2 or JPX file under PDF.js's JavaScript decoders.
- A tablet pen or touch.
- Nothing was run against the live model: the quality of a real summary,
  drafted reply or cover note is not measured. The chat-eval cases `cm1` to
  `cm3` are draft, not owner-reviewed, and scored offline only.
- No send went through real Mailgun; Mail's Task 0 has still not run
  (`AGENTS.md`, Mail).

## After an independent review, 6 December 2026

Seven defects fixed (lanes A and C); `docs/decisions.md`, section
`2026-12-05-document-comments`, lists what changed and why.

New limits:

- A document's unsent pen strokes hold at most 200,000 points together
  (`store.MarkPenPointsMax`), checked when a pen mark is made or its shape
  changed.
- One send draws copies at a time in the process; the whole of it, the wait
  included, has 2 minutes, past which it is refused with 503 and nothing is
  frozen or kept.
- An original drawn on is at most 64 MB, and a send draws on at most 256 MB,
  both from the recorded sizes before any file is read. A pack already over
  Send's 10 MB is refused then too, in Send's own words.
- A page the flatten fallback cannot render within 24 million pixels even at
  50 dpi is refused as "could not mark up".
- Send carries and freezes only marks drawn on a page; a comment with no
  place is never sent and is not counted as unsent.

Checks run before the commit:

- `go build ./...` and `go vet ./...`: clean.
- `go test -count=1 -p 1` over markup, store, httpapi, latency, db and
  reports: the only failures were `TestTaxInvoiceLinkRuleCases` (flaky),
  `TestTransmittalPools` and `TestTransmittalFromAndGlobalCap`, all of which
  fail without this change. `TestCloseCommentFromTheNextRevision` also failed,
  because its unsent fixture comment had no place. It now has one, and it
  passes.
- Every new test failed before its fix. F4, F5 and F7 were checked by
  reverting each fix in turn and running its test.
- `python tools/check_knowledge.py --strict`: no errors (one warning that was
  there before).
- `npm run build`.
- vitest: 391 passed, with only the three known failures in the Program
  engine.
- Playwright `comments`, `comments-send`, `comments-revision`, `chat-drafts`
  and `viewer`: 15 passed.

Timing after the fixes, on the local test database, from
`TestDocumentMarksBudget` and `TestCommentsSendBudgets`:

| Path | Budget p50 / p90 | Measured p50 / p90 |
|---|---|---|
| `document_marks_write` (now including 500-point pen creates, which run the cap's query) | 50 / 150 ms | 1.7 / 3.2 ms |
| `document_marks_read` | 50 / 150 ms | 2.6 / 3.7 ms |
| `project_document_list` | 50 / 150 ms | 1.9 / 2.5 ms |
| `comments_copy` | 500 / 1,000 ms | 133 / 140 ms |
| `comments_send` (with the gate and the size check) | 2,000 / 4,000 ms | 686 / 704 ms |

## Before and after the deploy, 6 December 2026

Release `3040111` went live at 01:41 (`docs/deployment.md`).

- The whole Go suite with `-p 1` on `6adae7c` failed four tests. Three fail
  without this work (`TestTransmittalPools`,
  `TestTransmittalFromAndGlobalCap`, `TestMeridianAnswerKey`). The fourth
  was the draft chat case `cm3`: its fixture held only general comments,
  which Send no longer carries. `3040111` gives the fixture a comment drawn
  on the page, and `go test ./cmd/chat-eval` passes.
- Playwright on `3040111`: 36 passed over `comments`, `comments-send`,
  `comments-revision`, `chat-drafts`, `viewer`, `chat-view`, `intake`,
  `register-edit`, `correspondence`, `delivery` and `project-report`.
- The whole browser suite was run on `0610141` (74 failed, 135 passed, 11
  skipped) and on `c59a423`, the code before this work (83 failed, 111
  passed, 10 skipped). Every test that fails on `0610141` also fails on
  `c59a423`; nine that failed there now pass. The failing specs are for
  screens this work did not change (Program, RFP, tenders, procurement,
  Profile), and the chat specs since the restyle; they need their own
  repair. The whole suite was not run again after the review's fixes.
- On live after the deploy: `/healthz`, the start-up log, migrations 103
  and 104, `document_marks` and its triggers, the row counts, the two public
  pages, the CSP header, and the viewer's worker, fonts, cmaps and decoders
  under `/assets/`. Nobody signed in: no document was opened, marked or
  sent on live.

## Known limits

- PDF form fields are drawn, not editable.
- A copy of marked pages only drops an owner-restricted PDF's restrictions,
  and the file's permission bits are not checked.
- Copies share filing's single PDFium worker, so a send can make filing
  wait, at most for one send's 2 minute deadline; one send draws at a time.
- A send stops at its deadline between documents, between pages and every
  64 drawn objects within a page. One PDFium call (opening a large file,
  saving the copy, rendering a fallback page) is not interrupted, so a send
  can run past 2 minutes by that one call.
- A general comment, or any comment with no place on a page (the only kind
  chat makes), is not sent: its words reach the other party only through the
  PM's own cover note.
- A small window lies between the press card's check and the route building
  the copies; the version check at freeze still catches a moved mark.
- Chat's done line does not mention a tracking letter that failed to be
  raised; the route's answer does.
- A character Go Regular lacks prints as "?" in the copy.
