# Landing page: the chat examples, played through the real chat

4 December 2026. Lanes A (chat's operations, the proposal reader) and B (the
landing page). The owner asked that every example on the landing page be
sent through chat on the sample project, fixed where it failed, and shown
only if it worked.

**Result.** Twelve examples were played and work; they are the twelve the
page now shows. Five were not played and were taken off the page. The run
stopped when the model's provider began refusing requests (below), so one
fix and the clean end-to-end run are still owed.

## How it was played

- A private server built from the working tree, on `127.0.0.1:8090`, with
  its own database (`sitewise_landing_check`, on the development
  PostgreSQL). Live Jev and the live model (`claude-haiku-5-5`). A local
  mail sink took every message; nothing left the machine.
- The project was built through the product's own routes: the 48-document
  folder dropped and filed, Update, the 15 fee proposals dropped, five
  consultants awarded, the 14 invoices dropped.
- Each prompt was posted to `POST /projects/{id}/chat` as the browser posts
  it, and each card was pressed through the same route its button uses.
  67 turns and presses were recorded, with every event.

## The twelve on the page

Time is the whole turn, Enter to done, one run each. Rounds are model
rounds.

| # | Prompt as shown | What chat did | Rounds, time |
|---|---|---|---|
| 1 | Write the civil engineer's RFP, invite Catchment Works, Basinworks and Flowmark, and close in two weeks. | One card: start the Civil tender, draft its RFP, invite the three, close 18 December. Pressed. | 3, 7.0 s |
| 2 | Compare the three architects. Has anyone left something out? | Answer from the three fee proposals: the three sums and Lantern's exclusion. | 2, 3.8 s |
| 3 | Council's RFI on the DA is in. Register it, then raise an RFI to Axis Studio … and one to Catchment Works …, each due a week before council's date. | One card adding RFI-001 (due 18 December) and RFI-002 and RFI-003 (due 11 December). Pressed. | 5, 9.9 s |
| 4 | Answer council's point on air-conditioner noise from the acoustic report, attach the report and the mechanical plan, and send it to (council's address). | A plan of two presses: respond on RFI-001, send to council with both documents. Pressed; the message reached the sink. | 3, 4.9 s |
| 5 | What does the consent need before the construction certificate? | Conditions 6 and 9, both open. | 3, 5.4 s |
| 6 | Send the revision D architectural set to the planner and the civil engineer as a transmittal. | One Send card: six drawings at revision D, to the two awarded firms. Pressed; delivered. | 2, 3.9 s |
| 7 | Add the QS's pre-tender cost plan to the Cost Plan as construction budget lines. | One card: 13 budget lines, $9,800,000. Pressed. | 3, 7.0 s |
| 8 | Start the builder's tender on our RFT: attach the drawings and reports, close it on 29 January at 2 pm and release it to Ironbark, Redgum and Calderline. | Tender started, the RFT set as its document, 36 documents attached and the closing set, all with Undo; then the Release card. Pressed; three firms mailed their links. | 1, 2.2 s |
| 9 | Redgum has asked whether the detention tank is in the tender. Answer yes, and issue it to all three as an addendum. | Addendum 1 drafted with Undo; the Issue card. Pressed. | 2, 3.0 s |
| 10 | Compare the three builders. Redgum left out the detention tank: add its clarification price to its tender, then tell me who is lowest like for like. | The three sums in order (Ironbark lowest) and one card adding $420,000 to Redgum. Pressed. | 6, 8.8 s |
| 11 | Brief me. | Go's answer, no model call: RFI-002 overdue, two cost lines over budget. | 0, 57 to 182 ms over five runs |
| 12 | Reject EOT-1: the crane is the builder's own plant. Then, said: "Go ahead." | The Respond card; the spoken press. | 1, 2.1 s; the press 21 ms |

Budgets (`bench/budgets.json`), unchanged: `chat_brief` p50 100 ms, p90
250 ms (five runs here: 57 to 182 ms); `chat_press_words` p50 100 ms (the
press: 21 ms); `chat_document_answer` p50 8 s, p90 20 s (the turns that read
documents: 3.8 to 9.9 s). The single runs above are not a benchmark.

The page states one new time, "Ready in 2.2 s" on example 8
(`SPEED.tenderTurnMs`, 2,238 ms): one run, one model round.

### What had to be true first

Four examples work only after something a PM would have done already.
The page does not show these steps.

- **5** The notice of determination's conditions must be read into the
  register (chat prepared that as a card; pressed; 7 conditions).
- **8** The Main Works package existed with the three builders named on its
  row with their email addresses, and the PM's own RFT was filed.
- **10** Tenders are sealed until closing, so the comparison cannot be read
  before 29 January. The closing was moved into the past in the private
  database for this example. Calderline's tank line was misread on the first
  tender pass and right after Read again: the model's reading varies.
- **11** For the brief to have something overdue, RFI-002 was opened and its
  date set to 2 December, and EOT-2's due date set, through the operations
  route as a screen edit does.

Also set by hand in the private database, once: the test account was aged
30 days, and Catchment Works' email address was typed in (the defect fixed
below is why it was missing).

## Changed on the page

- **Example 1 lost "and release it".** SiteWise cannot release a tender on
  an RFP it drafted. Every file in `knowledge/rfp/` is `status: draft`, so
  each RFP carries the check `rfp:check:discipline_review` and cannot be
  finalised, and Release needs a finalised RFP. This is so on the screen
  too, not only in chat. It lifts when the owner marks the RFP rules
  reviewed. Until then a tender is released on the PM's own filed document,
  as example 8 does.
- **Examples 3, 4, 7, 8 and 10 were reworded** to what was played. Example 4
  names council's address because council is not a firm on the project.
- **Example 5 lost "Show me only those".** The answer was right but the
  register was not filtered: chat did not move the screen. Its guidance was
  changed; that was not replayed.
- **Example 12 is the rejection that was played**, not the part grant the
  page had before (item 2 under "Still owed").
- **Taken off, not played:** progress claim 4, the VO-007 question, the
  notice of delay, the three plumbing quotes, the monthly report. The claim
  example also needs sample claim documents with a valid ABN (the sample's
  ABNs fail the checksum, so its claims filed as plain invoices). The notice
  of delay as written lodges with an outside party, which is off on the live
  server (`SITEWISE_PARTIES`).

## Defects found and fixed

Each is covered by a test in `internal/httpapi/chat_played_internal_test.go`,
`internal/httpapi/chat_played_test.go`, `internal/store/firm_blanks_test.go`
or `internal/store/tender_ops_test.go`.

| What failed | Cause | Fix |
|---|---|---|
| "Council's RFI" found no document | Document search needed every word in the title | Commas are alternatives; a builder's synonyms are tried (`words.yaml`: rfi); with no exact match the closest titles are offered (`chat_docs.go`) |
| "The revision D architectural set" found nothing | Search read the title and number only | It also reads the kind, discipline and revision; a word of one or two letters must stand alone (`searchText`, `holdsWord`) |
| "The planner and the civil engineer" refused as unnamed recipients | The address guard knew firms by name only | A role names the firm awarded that package, when one appointed firm holds it; a firm is also named without "Pty Ltd" (`namedAddresses`, `MailContact.Role`) |
| A firm invited by name had no email after its proposal arrived | A directory match took the directory's (blank) details and skipped the proposal's own | The proposal's contact details fill the directory's blanks by the reader's existing rules; a held detail is never replaced (`proposals.settleFirm`, `store.fillFirmBlanks`) |
| "Invite Basinworks" made a second firm | The typed name was sent as a new name | One directory firm whose name begins with the typed words is that firm (`spokenFirm`) |
| "Attach the drawings and reports" asked which documents | The tender took document ids only | `add_kinds` adds every current filed document of a kind; the PM's own tender document is found by words of its name (`chat_tender_period.go`) |
| The model named the wrong builder as lowest | It ranked three sums itself | `calc lowest`: Go orders named figures and says how far each is above the lowest (`chat_calc.go`) |
| The add-or-sub card failed when pressed (422) | Chat sent the short ids its read printed, and could not name a row the same apply adds | Short ids are made whole; `new` names the row an earlier edit of the batch adds; a switch written as "true" is read (`ops_tender.go`, `store.NewAdjustment`) |
| An EOT claim was refused with Go's decoding error | Days sent as text; no title | Days as text are read as the number, or refused in plain words; a claim with no title is named by its cause (`chat_register.go`) |
| "Grant EOT-2 three days" moved no date | An edit left the result on an open row | A decided outcome on an open EOT claim assesses it; chat is told to prepare the decision as the PM's response (`delivery.respond`) |
| "A week before council's date" | calc could only count forward | `before` counts back (`chat_calc.go`) |
| The register read refused "consent" as a part | The read's description named neither conditions nor the gates | Both are named in the description and in the refusal (`chat_tools.go`, `chat_register.go`) |

Guidance (`knowledge/chat/system.md`, `areas/documents.md`,
`areas/procurement.md`) was changed alongside: answer the question after
applying, never rank figures without calc, how a tender is assembled from
one message, how an addendum is drafted and issued. It stays
`status: draft`.

**What calls what.** Nothing new reaches Jev or the model. The new searches
and the ranking are Go over records chat already reads. The proposal
reader's change adds no question: it applies the one-candidate rules it
already used for a new firm to a firm the directory matched.

**What could fail.** A proposal that prints one email address which is not
the firm's (and no other) would put that address on a directory firm that
had none. That is the reader's existing rule for a new firm, and the Send
and Release cards show every address before anything goes. A role word
names a firm only when exactly one awarded package's title holds it, so
"the engineer" with two engineers appointed names nobody and chat asks.

## Still owed

1. **The run stopped at turn 61.** The model's provider refused the
   requests with a billing error (HTTP 400), and chat answered "Chat is
   unavailable. Nothing was changed." No model turn could be played after
   that. "Brief me", "undo that", "send it" and the screens make no model
   call and went on working.
2. "Grant EOT-2 three days of the five, and tell me the new completion
   date" was fixed in code and guidance and is covered by a test of the
   operation, but was not replayed through the model.
3. The guidance changed after examples 3 to 7 were played; they were not
   replayed after it. One clean run of all twelve on a new project is owed.
4. The five examples taken off the page, each to be played before it
   returns. Three need new sample documents (a valid-ABN progress claim,
   three plumbing quotes, the variation's papers).
5. The command key (`data/eval/chat/`) was not re-run against the live
   model after the guidance changed.

## Checks

- `go test -count=1 -p 1 ./...`: every package passes except two tests
  this work did not touch. `TestTaxInvoiceLinkRuleCases` (`internal/store`)
  fails when it runs after `TestTaxInvoiceBeforeTheScheduleAndAnUnplacedOne`
  and passes alone; it fails the same way on a clean checkout of `a6fe23b`.
  `TestMeridianAnswerKey` (`internal/profile`) reads 73/78, as it has since
  26 November.
- The speed budgets' tests are in that run and pass.
- `python tools/check_knowledge.py --strict`: 0 errors.
- `npm run build` passes. Vitest: 330 pass; the 3 failures are the known
  ones in `web/src/program/engine.test.ts`.
- `web/tests/landing.spec.ts` (Playwright): 3 pass.
- Not run: the fee-proposal answer key (`cmd/proposal-eval`); its private
  data is not on this machine. The reader's path for a firm the directory
  does not hold is unchanged.
