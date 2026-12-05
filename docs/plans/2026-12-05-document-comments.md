# Comments on documents: mark up, send back, keep and report

Date: 5 December 2026. Status: plan, approved by the owner in conversation
the same day ("all that flow sounds good, let's proceed"). Lanes: C for the
viewer (a new dependency, file access), A for the records and the send, B
for layout.

## 1. What the PM gets

A PM reviews a consultant's or builder's drawings and reports all through a
project. Today that means a PDF editor or a snip pasted into Word, saved,
attached and emailed. This plan puts it where the document already is.

1. **Read.** A document opens in SiteWise's own viewer: a close cross at
   the top left, page and zoom controls, and arrows to the next document.
2. **Comment.** One button turns on a small pen set. The PM drags from a
   spot on the drawing to where the words should sit, and types. Boxes,
   clouds, lines and a freehand pen are there for the rest. Comments are
   listed beside the page. Nothing is saved over the original.
3. **Send back.** The existing Send carries the drawings with the marks on
   them, either the commented sheets only or the entire pack, under the
   PM's own cover note. The marks then lock.
4. **Keep and report.** A comment can be flagged for the report. The next
   report Update lists flagged comments under 06 Design management.
5. **Ask.** "Ask SiteWise" on a document opens chat on it. A summary can be
   kept on the document as a general comment. "Draft" in a reply box or in
   the cover note asks chat to write it; the PM edits and presses.

Why this and not a side quest: design review is done on every project at
every stage, and it is time-to-decision work the PM now leaves SiteWise to
do. The record of what was asked, on which revision, and when it went, is
answer trust.

## 2. Decisions

The owner's, 5 December 2026:

- The consultant gets the drawing itself with the marks on it. No separate
  comment sheet.
- No status codes. The cover note is the PM's own words.
- Send offers "Commented sheets only" (the default) or "Entire pack".
- A small pen set, not a Bluebeam. No DWG or DXF viewing.
- A kept summary is not a correspondence type.
- Chat drafts the cover note and a reply to a register item on request.

Engineering's, to be recorded in `docs/decisions.md` when built:

- **One record.** A comment, a shape and a kept summary are all rows of one
  table, `document_marks`. A general comment has no page.
- **A review is a transmittal.** No new register kind and no review table.
  A sent mark points at its `mail_messages` row and is frozen from then.
- **No Notes tab.** Flagged comments reach the report as one table in an
  existing section. Cut: the Notes tab proposed in conversation.
- **One door for sending.** No new row-menu item for sending: the existing
  "Send…" offers the comments when the documents have any.
- **PDF.js draws the pages** (`pdfjs-dist`, Mozilla, Apache-2.0, the viewer
  inside Firefox). Reason: the browser's own viewer tells the page neither
  its scroll position nor its scale, so nothing can be drawn over it. The
  old frame stays as the fallback when PDF.js cannot open a file.
- **Drafting is a chat turn.** A Draft button sends a chat message, exactly
  as if the PM typed it. No screen handler reaches the model
  (`TestOnlyChatReachesTheModel` stays as it is). This amends
  `2026-11-17-rfis-review-comments` ("no register button"): the button now
  exists and is only a shortcut to chat.

## 3. Rules that bind every slice

- Read `AGENTS.md` first. Jev is not called anywhere in this plan. The LLM
  is reached only by a chat turn.
- The model never decides an outcome. A drafted reply is body text only: no
  days granted, no amount approved, no result. Those stay the PM's typing.
- Sending is the PM's press: the Send button, or chat's `mail.send` press
  card showing exactly what goes. A card the marks have moved under is
  refused (`pressStale` already recomputes the card).
- Every row is scoped to `org_id` and `project_id`. A mark on a document of
  another org or project is a 404. A sealed tender document takes no marks.
- A sent mark is never edited or deleted (trigger), except that it goes
  with its document or project.
- The original file is never changed. A marked-up copy is a new blob made
  at Send.
- Every new non-GET route has one home in `internal/httpapi/ops_routes.go`
  (`TestWriteRoutesHaveOperations`). Give each an operation; do not park
  one as pending.
- No clutter. Every control named here is the whole list. Do not add
  banners, helper paragraphs, counters, tabs, onboarding or settings that
  this plan does not name. Square corners; heads in the table-head blue.
- CSP stays `default-src 'self'` (`internal/httpapi/server.go:665`). No
  `unsafe-eval`, no `blob:`, no inline style. If scanned PDFs cannot be
  drawn without WebAssembly, `script-src 'self' 'wasm-unsafe-eval'` may be
  added, with the failing file named in the evidence note.
- Do not rebuild or restart the dev server on :8080. Check screens through
  Playwright on the e2e server (`web/playwright.config.ts`) and look at the
  screenshots.
- Go tests run as `go test -count=1 -p 1 ./...` with the environment from
  `tools/check.ps1`. Never run Playwright while Go tests run: they share
  one database. Failing before this work on 5 December 2026 (not yours):
  `TestTransmittalPools`, `TestTransmittalFromAndGlobalCap`,
  `TestMeridianAnswerKey`, `TestTaxInvoiceLinkRuleCases` (flaky).
- `npx tsc -b` litters `.js` files beside sources; use `npm run build`.
- Do not commit, push or deploy. The orchestrating session does that.
- Client files (Petersham and others) are never committed. Make fixtures
  with code.

## 4. Speed

| Path | p50 | p90 | Where held |
|---|---|---|---|
| `document_marks_read` (one document's marks) | 50 ms | 150 ms | `bench/budgets.json`, `internal/latency/gate_test.go` |
| `document_marks_write` (create, edit, delete one mark) | 50 ms | 150 ms | same |
| `project_document_list` with the new count | 50 ms | 150 ms | existing row, unchanged |
| `comments_copy` (one A1 sheet with 20 marks, to stored blob) | 500 ms | 1 s | new row |
| Send with five marked sheets, to the 200 | 2 s | 4 s | new row `comments_send` |
| Viewer: click to first page drawn, an A1 CAD sheet, local | 1 s | 2 s | evidence note; a Playwright bound of 4 s |
| Viewer: a zoom step redrawn sharp | 1 s | 2 s | evidence note |
| Report Update | existing row | | must still pass with the notes read |

If a budget cannot be met, stop that slice, report the numbers and say what
would have to be traded. Do not add a round trip, a retry or a heavier
library to hide it.

## 5. The viewer (Slice 1)

Files: `web/src/DocumentWorkspace.tsx` (the frame is `PdfPage`, line 227),
`web/src/document-workspace.css`, `web/src/Project.tsx:907`,
`web/src/Register.tsx` (displayed order is the `ordered` memo, line 202).

**Pages.** Add `pdfjs-dist` at an exact version (read its current docs; do
not rely on memory). Load it with a dynamic `import()` so it is not in the
main bundle. The worker is a same-origin asset. Set `isEvalSupported:
false`. Fetch `/api/documents/{id}/file` (no Range support; whole file).
Continuous scroll, pages drawn as they near the screen, fit to width on
open (a one-page document opens with the whole page in view), redrawn
sharp after a zoom (PDF.js's own `PDFViewer` component does
all of this and is preferred over a hand-written loop). Fonts that are not
embedded must still draw (ship PDF.js's standard fonts and cmaps from the
same origin). On any PDF.js failure show the old frame instead, silently.

**Header, one row.** The breadcrumb row goes. Left to right:

- A close cross, 2.5 rem square, `aria-label="Close"`, title "Close (Esc)".
- The number and title, then the identity line as now.
- Right side: **Comment** (with a count once there are any), **Filing**
  (as now), and the three dots: Ask SiteWise…, Download original, Open in
  new tab, Print, Hide comments.

Esc still closes (it now also works while the page has focus, which the
frame prevented). Esc first cancels a drawing in progress, then leaves
comment mode, then closes.

**Page control.** One quiet pill at the bottom centre of the page area:
previous page, "2 / 20", next page, zoom out, the percent, zoom in, Fit. A
one-page document shows only the zoom part. Ctrl+wheel and + / − zoom.

**Next document.** Two quiet round arrows at the middle of the page area's
left and right edges step through the documents panel in its displayed
order (Register reports its order up; Project steps). Hidden at either end.
Alt+Up and Alt+Down do the same.

**Tests.** `web/tests/intake.spec.ts:228-302` pins the frame's `src` and
the "Back to" button; rewrite those to the new viewer, keep every other
assertion (inline headers on `?view=1`, Escape keeps selection and focus,
mobile width, the markdown and error cases). `web/tests/filing.ts`
`closeDocument` clicks the cross. Add: a PDF draws a canvas under the real
CSP with no console CSP violation; the fallback frame appears when the
file is not a PDF PDF.js can open; next and previous document.

## 6. The record (Slice 2)

Migration `104_document_marks.sql` (103 is another session's, already in
the tree):

```
document_marks(
  org_id, id, project_id, document_id,
  page int NULL,              -- NULL: a general comment on the whole document
  kind text,                  -- 'comment' | 'box' | 'cloud' | 'line' | 'pen'
  shape jsonb,                -- see below; {} for a general comment
  body text,                  -- the words; '' for a bare shape
  colour text,                -- 'red' | 'blue'
  number int NULL,            -- per document, 1.. in order made, for marks with words; never reused
  report_at timestamptz NULL, -- set when the PM flags it for the report
  sent_message_id uuid NULL,  -- the mail_messages row it went out on
  sent_at timestamptz NULL,
  closed_at timestamptz NULL, closed_by uuid NULL,  -- Slice 7
  created_by, created_at, updated_at, version
)
```

Shapes are in page points, in the page as displayed (after its rotation),
origin top left, y down: exactly PDF.js's viewport at scale 1. Each shape
carries `page_w` and `page_h` so the server can check and scale.

- comment: `{tip:[x,y]|null, at:[x,y], lines:[...], size, page_w, page_h}`.
  `lines` are the words as the screen broke them, so the copy breaks them
  the same way.
- box, cloud: `{rect:[x,y,w,h], width, ...}`.
- line, pen: `{points:[[x,y],...], width, ...}`; at most 2,000 points (the
  screen simplifies a pen stroke before saving).

Limits, checked at the boundary: body 4,000 characters, shape 64 KB,
numbers finite and within the page by a 10 percent margin, 2,000 marks a
document. A trigger refuses any change to a row whose `sent_message_id` is
set, other than setting `closed_at`/`closed_by` and `report_at`, and
refuses its delete unless its document or project is going (copy
`protect_item_message`, `098_item_messages.sql:43`). The table is captured
for Undo (`capture_change`, the `captured` list in
`internal/store/change_undo.go:23`, the area CHECK in
`077_change_areas.sql`).

Routes, all through `memberSession` with the project and org checked, and
classed in `ops_routes.go`:

- `GET /projects/{id}/documents/{doc}/marks`
- `POST …/marks`, `PATCH …/marks/{mark}` (body, shape, colour, flag),
  `DELETE …/marks/{mark}`

The documents list (`ListProjectDocumentViews`) gains one number per
document: unsent marks with words.

Operations (each with Undo unless the turn read outside text, when the
existing rule makes it a card): `documents.comment` (a general comment, or
one on a page with no place: `document`, `page`, `body`, `report`),
`documents.comment_edit` (words, flag on or off), `documents.comment_remove`.
Chat cannot draw; it can read, add words, flag and remove. A new read area
`comments` lists one document's comments (number, page, words, sent or
not, flagged) or, with no document, every unsent or flagged comment on the
project.

## 7. Comment mode (Slice 3)

An SVG layer sits over each page with its `viewBox` in page points, so
marks scale with the page for free. Pointer events, so a tablet pen works.

**Tools.** A slim vertical strip at the left edge of the page area, shown
only in comment mode. Icons with a tooltip and a one-key shortcut:

| Tool | Key | Gesture |
|---|---|---|
| Select | V | click a mark; drag to move; handles on a box, cloud or arrow end; Delete removes; double-click words to edit |
| Comment (the default) | C | drag from the spot to where the words sit: an arrow and a text box. A click without a drag places words alone. Enter saves, Shift+Enter breaks the line, Esc cancels |
| Box | B | drag |
| Cloud | K | drag |
| Line | L | click point to point; double-click or Enter ends; Shift keeps it straight |
| Pen | P | freehand |

Under the tools: two colour dots (red, the default, and blue) and Undo.
Ctrl+Z and Ctrl+Shift+Z undo and redo create, delete, move and edit within
the session. A tool stays chosen until another is picked. In any tool,
clicking an existing mark selects it and does not start a new one.

Stroke width and text size are set from the zoom at which a mark is made,
so it looks right as it is drawn: about 2 px of line and 13 px of text on
screen, turned into page points (`width = 2 / scale`, `size = 13 / scale`),
held within `[0.75, page_w / 300]` for the line and `[8, page_w / 40]` for
the text. Both are saved with the mark, so the screen and the copy agree.

**How a mark is drawn, on screen and in the copy.** The screen (SVG) and
the copy (`internal/markup`) draw from the same saved numbers by the same
rules, so the consultant sees what the PM saw:

- Colours: red `#D32F2F`, blue `#1565C0`. Lines have round joins and caps.
- box: the outline of `rect`, stroke `width`, no fill.
- cloud: `rect` with scallops. For each side of length L, `n = max(2,
  round(L / (6 * width)))` chords of L / n, each a semicircle bulging
  outward.
- line and pen: a polyline through `points`, no smoothing.
- comment: `lines` are set at `size` with a line height of `1.3 * size`.
  The block's top left is `at`. Inside a padding of `0.35 * size` it holds,
  first, a square of one line height filled with the colour and carrying
  the comment's number in white, then, `0.35 * size` to its right, the
  lines. The block has an opaque white ground and a border of half
  `width` in the colour. When `tip` is set, a straight line of `width`
  runs from the point on the block's border nearest `tip` to `tip`, ending
  in a filled triangular head `5 * width` long with a half angle of 25
  degrees.
- The screen may measure text a little differently from the copy; the
  copy sizes each block's ground to its own measure of the lines.

**Saving.** Every change saves at once. A save that fails leaves the mark
on the page in a "not saved, retry" state. Nothing is lost silently.

**The comments column** takes the Filing column's slot; opening one closes
the other when they sit beside the page.

- Head: "Comments".
- One line per mark with words: its number, "p. 3" on a document of more
  than one page, the words. Click goes to the mark and selects it. The
  words edit in place. On hover: a flag (For the report; it stays shown
  when on) and delete.
- A ghost line at the end: "Add a general comment".
- Foot, only when something is unsent: **Send comments…**
- Sent comments fold into one line per send: "Sent 5 Dec 2026 · TR-014 ·
  4 comments", which opens to the locked comments and links the message.
- An empty column shows one line: "Drag from a spot on the page to where
  your words should sit."

Outside comment mode the marks still show on the page (unless Hide
comments is on); clicking one opens comment mode on it. A row in the
documents panel with unsent comments shows a small pen and the count
beside its title, nothing more.

**Tests.** Vitest for geometry, simplification, numbering and undo.
Playwright: draw a comment by drag, see it listed, reload and see it
again; edit; undo; a general comment; flag; a sent mark cannot be moved;
keys V C B K L P; another org's document gives no marks.

## 8. Sending (Slice 4)

**The copy.** New package `internal/markup`:
`Build(original, marks, onlyMarkedPages) ([]byte, error)`.

- The drawing must stay vector: after the build, the page's own text is
  still extractable.
- Preferred engine: PDFium's page-editing calls through `go-pdfium`,
  already in the build and the engine filing reads with
  (`internal/identity/pdf_sheet.go:59` already copies pages out with
  `FPDF_ImportPagesByIndex`). Second choice: `gopdf`'s `ImportPage` (its
  importer may not read every modern PDF; recover from its panics). Last
  resort for a page neither can write: flatten that page to an image
  through the existing page-image helper (`internal/identity/pages.go:44`)
  and draw on it. If none works, refuse with "SiteWise could not mark up
  <file>; send the original and your comments separately."
- Rotated pages and a crop box that does not start at zero must place
  marks where the screen showed them. Prove it: build a copy with a
  comment whose words are a known token at a known point, read the token's
  position back with the existing text extractor, and compare, for
  rotations 0, 90, 180 and 270 and for an offset crop box.
- A comment prints its number, its words on a white ground with a thin
  border, and its arrow. Characters common on drawings (° ² ³ × Ø ’ “ ” –)
  must print.
- "Commented sheets only" on a document of several pages keeps only the
  pages with marks, in order. General comments are not printed on the
  page; they go in the cover note's draft.
- File name: `<number> <title> - comments.pdf`, falling back to the file's
  own name.

**The send.** `POST /projects/{id}/transmittals` (`transmittalBody`,
`internal/httpapi/transmittals.go:233`) gains `comments`: `""`, `"marked"`
or `"pack"`.

- `marked`: each listed document with unsent marks goes as its copy
  (marked pages only); documents with none are dropped.
- `pack`: each listed document goes whole, as its copy if it has unsent
  marks and as the filed document if not.
- Copies go through `Blobs.Put` and `store.Outbound.Files`
  (`internal/store/mail_send.go:56`), with the part's `doc_number`,
  `doc_revision` and `doc_title` filled so Messages names them. The
  existing 10 MB cap and every existing refusal apply unchanged.
- In the same transaction as the queued message, every unsent mark on
  those documents takes `sent_message_id` and `sent_at`. If the message
  cannot be queued, no mark is frozen.
- `track: true` also raises a letter (direction out, title the subject,
  body the note, `sent_message_id` the message), due by the letter's
  default. If raising it fails the send stands and the answer says the
  letter was not raised.

**Send dialog** (`web/src/SendDialog.tsx`). When any listed document has
unsent comments, one extra group appears and nothing else changes:

- "With my comments" as a tick, on by default when Send was opened from
  Send comments…, off when opened from the row menu.
- Under it, two choices: Commented sheets only, Entire pack.
- "Track a reply in the Register", off by default.
- A quiet **Draft** link at the cover note, shown while the note is empty
  and the org's model is on.

To is filled from where the document came from, in this order: the sender
of the message it arrived on (`mail_parts.document_id`), the firm of its
submission, else blank. Opening the dialog while it is already open fills
the named fields and keeps what the PM typed in the others.

**Chat.** `mail.send` (`internal/httpapi/ops_press.go:118`) gains
`comments` and `track`. Its press card adds one line per marked document
("CC-A-144 Rev A: 3 comments") and the choice made. "Send my comments on
the waterproofing plans to the architect" is then one press card.

**Tests.** The geometry proof above; `marked` against `pack`; marks frozen
only when queued; a second send carries only new marks; a mark added after
a card was made refuses the press; wrong org; a sealed document; the cap.

## 9. Chat, drafts and the report (Slice 5)

**Asking from a screen.** Add one small public function beside
`web/src/chatBrief.ts` (`handOffTo` is the only path today and is read
once at load): `askChat(text)` opens the chat strip and sends `text` as a
typed message; `askChat(text, {fill: true})` only places it in the input,
selected. Chat listens for it. Nothing else changes in how a turn runs.

**Ask SiteWise…** in the viewer's three dots and as one item after Open in
the documents row menu: opens the document and fills the chat input with
"Summarise this document." selected, so Enter sends it and typing replaces
it. When the PM asks for a summary of the open document, the model also
prepares `documents.comment` with the summary as a general comment, so one
click keeps it. A turn that read a document already prepares instead of
applying; nothing new is needed for that.

**Reading a register item.** No chat tool returns an item's question or
its responses today (`readRegister`, `internal/httpapi/chat_register.go:66`,
gives list columns only). Add to `read area=delivery` an `item` argument
that returns that one item's words: title, body, who raised it, each
response, and the ids and titles of its documents, which `passages` can
then read. Words that came from another party are outside text
(`Outside`), so the existing rules apply.

**Draft a reply.** `respond` is handled by the `view` tool
(`chat_view.go:197`, `checkRespondDialog`) but is missing from the tool's
enum (`chat_tools.go:106`); add it. In `Responses`
(`web/src/ItemThread.tsx:61`), beside the box, a quiet **Draft** link,
shown while the box is empty and the org's model is on. It calls
`askChat("Draft a reply to <No.> and put it in the reply box.")`. Chat
reads the item and its documents and opens the reply filled in
(`sheetFill.reply`). The PM edits and presses Record reply. The link shows
"Drafting…" until the fill arrives or the turn ends.

**Draft the cover note.** The Send dialog's Draft link calls
`askChat("Draft the cover note for my comments on <numbers>.")`. Chat
reads the comments and opens Send filled with the note. The model's
instructions say: say what the comments ask for in the PM's voice, name
the sheets, never state an outcome, a date or an amount that is not in
the comments.

**The report.** In `goldenInputTx` (`internal/store/report_monthly.go:399`)
read the project's marks whose `report_at` falls in the report's period
(the same period rule the other "this period" tables use). In section
`design` add a table `notes`, columns Document and Note, one row per mark,
key `note:<mark id>`, kind `record`. The Document cell is the number,
revision and title; the Note cell is the words. Leave the table out
entirely when there are no rows, so a report with nothing flagged prints
exactly as it does today and `TestGoldenSectionsInTheOwnersOrder` still
passes. The PM hides, moves and types over rows as in any table.
`reports.update` needs no change.

**Tests.** The enum; the item read is org-scoped and marks outside text;
`askChat` sends once; the report table appears only with a flagged
comment in the period, and survives Update; offline chat-eval cases for
"keep that as a comment", "flag comment 2 for the report" and "send my
comments on … to …".

## 10. Writing it down (Slice 6)

- `docs/decisions.md`: a section `2026-12-05-document-comments` (what was
  decided, what is open, where the code departs, not built).
- `AGENTS.md`: one paragraph for the surface, in the style of the others
  (what calls neither Jev nor the LLM; what is a press; what is frozen),
  and the amended RFI line.
- `PRODUCT.md`: the viewer and comments.
- `docs/evidence/2026-12-05-document-comments.md`: the measured numbers
  against section 4, the files tried, screenshots, what was not checked.
- Fix the stale comment at `internal/httpapi/transmittals.go:26-29`.

## 11. Last, only if slices 1 to 6 are green (Slice 7)

- **The next revision.** When a document supersedes one with sent
  comments, its comments column lists them under "From Rev A", each with a
  tick to close it (`closed_at`). Nothing is copied onto the new page.
- **Snip.** A seventh tool: drag a region; the region with its marks is
  copied to the clipboard as an image, and one button offers it to the
  report's images.

If either is not solid, leave it out and say so in the decisions section.

## 12. Not in this build

Measuring and scale, take-off, layers, stamps, overlaying two revisions,
several people marking at once, DWG and DXF viewing, a consultant replying
on the drawing, marks on files that are not PDFs, find within a document,
Range requests on the file route, lifting a comment into an RFP or RFT by
a button (chat can already write RFP wording from what it has read).

## 13. Edge cases every slice answers for

A document deleted while its viewer is open; a mark saved after its
document was superseded (allowed: the mark belongs to that revision); a
page number past the file's last page (refused at Send, not at save,
because the stored page count is not trusted); a 300-page specification
(pages draw lazily; marks load once); a scanned drawing with no text; a
rotated sheet; a password-protected PDF (fallback frame, no marks); the
org's model off (no Draft links, no Ask SiteWise); mail not set up (Send
says so, as today, and no mark is frozen); two tabs editing one mark (the
row's `version` refuses the stale one); a narrow window (the comments
column goes over the page, as Filing does).
