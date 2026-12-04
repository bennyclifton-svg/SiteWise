# Landing page: the chat examples, played through the real chat

4 December 2026. Lanes A (chat's operations, the proposal reader, the
tender comparison's words) and B (the landing page). The owner asked that
every example on the landing page be sent through chat on the sample
project, fixed where it failed, and shown only if it worked.

**Result.** Nineteen examples were played on one new project, in the order a
job runs, from the first consultant tender to the monthly report. Every one
works, and they are the nineteen the page shows, with the cards, figures and
words chat returned. The first run (below) played twelve and stopped when
the model's account ran out of credit; this second run replayed those on a
new project after its fixes and played the seven that had been taken off.

## How it was played

- A private server on `127.0.0.1:8090`, built from a clean worktree of
  `e48935e` holding only this change's files, so other work in progress in
  the tree did not reach it. Its own database (`sitewise_landing_run2`).
  Live Jev and the live model (`claude-haiku-5-5`). A local mail sink took
  every message; nothing left the machine.
- The project was built through the product's own routes: the 48-document
  folder dropped and filed, Update, the fee proposals dropped and five
  consultants awarded, then the construction papers in
  `docs/landing_demo_corpus/seven-hills/landing-cut/5-` to `8-` (builder
  tenders, trade quotes, progress claims, the variation's papers).
- Each prompt was posted to `POST /projects/{id}/chat` as the browser posts
  it, the spoken ones with `spoken: true`, and each card was pressed through
  the route its button uses. Every turn and press was recorded with every
  event.
- Where a fix changed what a card says, the example was played again after
  the fix, and the page shows the fixed card. Examples 1 and 7 were replayed
  on a second new project (the first already held what they make); example
  3 was replayed on the same project and its card dismissed, since the RFIs
  existed.

## The nineteen on the page

Time is the whole turn, Enter to done, one run each. Rounds are model
rounds. "Pressed" means the card was pressed and the change checked.

| # | Prompt as shown | What chat did | Rounds, time |
|---|---|---|---|
| 1 | Write the civil engineer's RFP, invite Catchment Works, Basinworks and Flowmark, and close in two weeks. | One card: start the Civil tender, its RFP drafted from the profile, invite the three, close Friday 18 December 2026 at 5:00 pm. Pressed. | 2, 3.7 s; replayed 2, 3.2 s |
| 2 | Compare the three architects. Has anyone left something out? (said) | Lantern $248,000 lowest, Axis $286,000 ($38,000 above), Commonline $332,000 ($84,000 above); the exclusions all three share; Lantern's waste collection path and six site visits. | 3, 3.9 s |
| 3 | Council's RFI on the DA is in. Register it, due on council's date, then raise an RFI to Axis Studio … and one to Catchment Works …, both due a week earlier. | One card: council's RFI (yours, due 18 December), RFIs to Axis Studio and Catchment Works (due 11 December). Pressed: RFI-004 to RFI-006. | 4, 6.5 s; replayed 6, 8.3 s |
| 4 | Answer council's point on air-conditioner noise from the acoustic report, attach the report and the mechanical plan, and send it to (council's address). | A plan of two presses: respond on RFI-004 with M-100 and ACO-001, send to council with both. Pressed; the message reached the sink. | 6, 8.4 s |
| 5 | What does the consent need before the construction certificate? (said) | Conditions 6 and 9, both open; the register holds seven of the consent's conditions. | 2, 2.3 s |
| 6 | Send the revision D architectural set to the planner and the civil engineer as a transmittal. | One Send card: A-000 to A-300 at revision D, to Civic Pattern Planning and Catchment Works. Pressed. | 2, 3.9 s |
| 7 | Add the QS's pre-tender cost plan to the Cost Plan as construction budget lines. | One card of 13 lines, each with its system and budget, $690,000 to $340,000. Pressed. | 3, 5.2 s; replayed 3, 5.8 s |
| 8 | Start the builder's tender on our RFT: attach the drawings and reports, close it on 29 January at 2 pm and release it to Ironbark, Redgum and Calderline. | The tender's terms set with Undo (RFT-001, 23 drawings and 13 reports, closing Friday 29 January 2027, 2:00 pm), then the Release card to the three. Pressed; three links mailed. | 1, 2.5 s |
| 9 | Redgum has asked whether the detention tank is in the tender. Answer yes, and issue it to all three as an addendum. | Addendum 1 drafted with Undo; the Issue card. Pressed. | 1, 1.5 s |
| 10 | Compare the three builders. Redgum left out the detention tank: add its clarification price to its tender, then tell me who is lowest like for like. (said) | Ironbark $9,340,000 lowest; Calderline $9,460,000 ($120,000 above); Redgum $9,500,000 with the tank ($160,000 above); one card adding $420,000 from Redgum's clarification letter. Pressed. | 4, 6.2 s |
| 11 | Ironbark wants $68,500 for VO-007. What did the QS allow, and what does it do to the date? | CA-014 allows $68,500, a forecast allowance, not approved; PN-006 adds ten calendar days, forecast completion 13 to 23 September 2027; the contract date stays unless an EOT is granted. | 4, 5.6 s |
| 12 | Assess claim 4 as claimed, except roofing at $80,000, the trusses are only half delivered, and nothing for VO-007 until it is approved. Hold $45,000 retention. | One card: accept as claimed; roofing $80,000 to date with the reason; VO-007 $0; hold $45,000. Pressed: claimed $1,048,500, scheduled $900,000, retention $45,000, payable $940,500. | 2, 4.0 s |
| 13 | Issue claim 4's payment schedule and send it to Ironbark. | A plan of two presses: issue (schedule due 18 December 2026, to check), then send it as issued. Pressed; sent with the schedule's PDF. | 2, 3.6 s |
| 14 | Reject EOT-1: the crane is the builder's own plant. Then, said: "Go ahead." (said) | The Respond card; the spoken press. | 2, 3.3 s; the press 30 ms |
| 15 | Grant EOT-2 three days of the five, and tell me the new completion date. Then "Go ahead." (said) | The Respond card, granted in part, 3 days; completion moves from 13 September 2027 to 16 September 2027 once pressed. The spoken press. | 3, 5.1 s; the press 13 ms |
| 16 | Peel's plumbing quote leaves out the rainwater tanks. Add $38,500 for them and compare the three again. | The add applied with Undo; Go's order: Coastline $412,000, Peel $418,500, Tidewater $455,000. | 2, 3.4 s |
| 17 | Ironbark's notice of delay came in today: rain stopped the slab pour for two days. Register it, and remind me in five days to check for their EOT claim. (said) | The notice registered and a reminder of the PM's own, due 9 December 2026, each with Undo. | 2, 3.0 s |
| 18 | Brief me. (said) | Go's answer, no model call: the reminder, due Wednesday; forecast final cost $10,128,500 over the total budget $10,060,000 by $68,500. | 0, 58 to 189 ms over 10 runs |
| 19 | Update this month's report, note that the tank redesign cost ten days, and issue it. Then "Issue it." (said) | The report updated and the note added with Undo; the Issue card; the spoken press: issued, not sent. | 1, 1.5 s; the press 71 ms |

Budgets (`bench/budgets.json`), unchanged: `chat_brief` p50 100 ms, p90
250 ms (ten runs here, median 78 ms, the slowest 189 ms); `chat_press_words`
p50 100 ms (the presses: 13 to 71 ms); `chat_document_answer` p50 8 s, p90
20 s (the turns that read documents: 2.3 to 8.5 s). The single runs above
are not a benchmark.

The page states two times, both from this run: "Ready in 2.5 s" on example 8
(`SPEED.tenderTurnMs`, 2,471 ms, one run, one model round) and "Answered in
78 ms" on the brief (`SPEED.briefMs`, the median of the ten).

### What had to be true first

Most construction examples work only after something a PM would have done
already. The page does not show these steps; each was done through the
screens' own routes unless it says otherwise.

- **5** The notice of determination's conditions read into the register:
  chat prepared that as a card ("Read the conditions of the notice of
  determination into the register.", 3 rounds, 3.0 s); pressed; seven
  conditions.
- **8** The Main Works package with the three builders named on its row and
  their email addresses; the PM's own RFT filed.
- **10** Each tender dropped on its builder's cell, and Redgum's
  clarification filed. Tenders are sealed until closing, so the closing was
  moved into the past in the private database. The first tender pass flagged
  Ironbark's and Calderline's lines as short of their printed subtotals; Read
  again cleared Ironbark's, and Calderline's flag stayed (still owed).
- **11** The variation's papers filed: the QS's advice CA-014, program note
  PN-006 and Ironbark's VO-007 letter.
- **12, 13** Main Works awarded to Ironbark through the Award dialog (six
  lines, $9,340,000); three breakdown lines renamed to the contract's words;
  the contract date (11 May 2026) and 5% retention of the works set; PC-01
  to PC-03 dropped, accepted as claimed and issued; VO-007 recorded
  ($68,500, submitted); PC-04 dropped. Ironbark's ABN was typed into the
  private database: the fix below gives a firm its ABN from its tender, but
  this tender was read before the fix and Read again is refused after award.
- **14, 15** The agreed completion date (13 September 2027) set in the
  project's terms; EOT-1 (crane, 4 days) and EOT-2 (wet weather, 5 days)
  added.
- **16** The plumbing package made and the three quotes dropped on its row.
- **18** After the award the Cost Plan counted the construction budget twice
  (the QS's 13 lines and the adopted contract sum; see "Considered and not
  changed"). The PM's own step was played through chat: "The Ironbark
  contract replaces the QS's construction estimate. Exclude the QS's thirteen
  budget lines from the Cost Plan, and leave the contract lines as they are."
  Applied with Undo, 1 round, 3.6 s.
- **19** The first try updated the report and would not issue it: the
  profile was behind its documents, which holds an issue. The Profile's
  Update was run (22.7 s) and the example played again.

## Changed on the page

- **Seven examples are back, each played:** the variation, the claim (now
  two examples), the EOT part grant, the trade quotes, the notice of delay
  and the report; the brief was played again.
- **The claim is two examples.** A schedule cannot be issued while the
  assessment waits for its press ("12 rows are not assessed"), so "assess,
  issue and send" in one message cannot work. The assessment is one card;
  issue and send are a plan of two presses after it.
- **Reworded to what was played:** example 3 ("due on council's date …
  both due a week earlier"); the notice of delay is received from Ironbark
  with a reminder, not lodged with a superintendent (outside parties are off
  on the live server); the report is issued ("and issue it"), not only made
  ready.
- **Numbers and dates are this project's:** RFI-004 to RFI-006 (001 to 003
  went to adds undone during the run); dates in 2026 and 2027 as the
  sample's papers give them.
- **Example 10's card** was played before the add-or-sub card had words of
  its own (it printed the operation's description). The page shows its
  content as the fixed card says it; the fixed card was played on
  example 16.

## Defects found and fixed in this run

Each is covered by a test in `internal/httpapi/chat_played_test.go`,
`chat_played_internal_test.go`, `chat_tools_test.go`, `chat_plan_test.go`,
`internal/agent/guard_test.go` or `internal/store/firm_blanks_test.go`.

| What failed | Cause | Fix |
|---|---|---|
| Example 4's respond and send were refused | Chat named the operations without their area ("respond" in area delivery) | An operation named without its area is the batch area's (`checkBatch`) |
| A list of ids sent as one string was read as one id | `refList` took the string whole | A string of ids separated by commas is split; a title with a comma is not (`chat_tender_period.go`) |
| An amount printed twice, "9,340,000 $9,340,000" | The guard dropped a figure typed beside its tag only with its dollar sign | The amount without its sign is dropped too (`agent/guard.go`) |
| Chat asked the PM for Redgum's clarification price | Guidance | The amount is the PM's or the firm's own letter's: read the letter first (`areas/procurement.md`) |
| A builder's progress claim was never recognised as its claim | Recognition is by ABN, and a tender dropped on an invited firm's cell never gave the firm its ABN | The reader decides the ABN on a directory match; the commit fills an invited firm's blank ABN when it is valid and no other firm of the organisation holds it (`proposals/read.go`, `store/submissions.go`) |
| "What did the QS allow" was answered from the registers alone | A words-only search kept to the document the question named (Ironbark's letter), and the model took that for a search of everything | The tool result tells the model nothing else was searched (the PM's coverage line is unchanged); guidance: another party's advice is in its own document, searched by subject as well as number (`chat_docs.go`, `system.md`) |
| The assessment card printed the operation's description twelve times | No card words | `claims.assess` says the row, the amount to date and the reason, or the retention (`ops_claims_assess.go`) |
| Chat held the send back after preparing the issue | Guidance | Issue and send are one plan of two presses (`areas/cost_plan.md`) |
| A done line told the PM "Send it with mail.send" | An operation's name in the PM's words | "It has not been sent." (`ops_press.go`) |
| The add-or-sub card printed raw operation text; chat added the firm's sum itself (marked to check), or applied the add and compared nothing | No card words; the sum was the model's | The card names the add, the amount and the firm, with Go's sum and order; an applied add says the new order; the card's own words go back to chat (`ops_tender.go`, `chat_tools.go`) |
| The reminder's date was nowhere on its line | The line had the title only | "yours, due 9 December 2026" (`chat_register.go`) |
| The brief said "Forecast final cost 19928500" | Its figures were printed plain | Dollars (`chat_brief.go`) |
| The civil tender's and the QS budget's cards printed raw operation text | No card words | `start_tender`, `invite_firm`, `set_tender` and `cost_plan.add_line` say what they will do, as the change will once applied (`chat_tender_period.go`, `ops_more.go`, `ops_costs.go`) |
| Cards printed dates as 2026-12-18 | ISO dates | In words on the register, schedule and report cards (`chat_register.go`, `ops_press.go`) |
| An RFI with a firm was refused, and every unknown field's refusal said documents go with a response | `firm` is a tender query's field; one message for every field | An RFI's firm is who it goes to; only documents get the documents sentence (`chat_register.go`) |

Guidance changed alongside, all `status: draft`: `knowledge/chat/system.md`
(another party's advice is in its document), `areas/procurement.md` (the add
or sub's order is Go's; a clarification price is read from the letter) and
`areas/cost_plan.md` (assessing a claim; issuing and sending its schedule).

**What calls what.** Nothing new reaches Jev or the model. The card words
are Go reads of records the operation already reads: the packages, the
price table, the Cost Plan's systems and the documents. An applied add or
sub reads the price table once more after its write, for the order; if that
read fails the change stands without the order. The reader's ABN rule asks
no new question.

**What could fail.** A tender that prints one valid ABN which is not the
firm's would put it on an invited firm that had none, unless another firm of
the organisation holds it, and that firm's progress claims would then be
recognised by it. The card and the applied change give an order only when
every firm on the comparison has a like-for-like sum.

## Considered and not changed

Awarding Main Works adopted the contract sum ($9,340,000) as its budget
beside the QS's 13 pre-tender lines, so the construction budget counted
twice. The award leaves the budget alone when the package already has an
estimate, but the QS's lines name systems, not the package, and the check
looks only at lines that name it. A fix that resolves each line's package
as the Cost Plan does was written and tested, then taken out: it changes
what an award writes to the Cost Plan, which is the owner's direction of
7 November (a package with no budget adopts the contract sum). On the
played project the PM excluded the QS lines through chat instead (step 18
above). The owner's decision is owed.

## Still owed

1. The award and estimate double count above.
2. Calderline's tank line is misread by the tender pass, and its flag stayed
   after Read again.
3. Example 10 replayed with the add-or-sub card's new words.
4. Chat's text between rounds sometimes names row ids ("column cb573b71").
5. The command key (`data/eval/chat/`) was not re-run against the live model
   after the guidance changed.

## The first run

The first run played twelve on another project and stopped at turn 61, when
the model's account ran out of credit (HTTP 400; chat answered "Chat is
unavailable. Nothing was changed."). It found and fixed these, all still in
place:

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

Example 1 lost "and release it" then, and still has: SiteWise cannot release
a tender on an RFP it drafted until the owner marks `knowledge/rfp/`
reviewed, on the screen as in chat. A tender is released on the PM's own
filed document, as example 8 does.

## Checks

Run 4 December 2026, in a clean worktree holding only this change, against
a private PostgreSQL (port 5434) so no other session's database was touched.

- `go test -count=1 -p 1 ./...`: every package passes except two tests in
  `internal/httpapi`, `TestTransmittalFromAndGlobalCap` and
  `TestTransmittalPools`. Both count every organisation's mail sent that day
  in the shared test database, and the run's earlier tests had already sent
  some (1 free, 8 paid). On an empty test database, every `TestTransmittal`
  test passes. This change touches no mail code.
- Playwright `tests/landing.spec.ts`: 4 passed.
- `npm run build` and `tsc`: pass. vitest: 330 pass; the 3 known failures in
  `program/engine.test.ts` are unchanged.
- `python tools/check_knowledge.py`: 0 errors, 1 warning (already there).
- `tools/check.ps1` was not run as one script: the tree also held the other
  sessions' work. The checks above are the ones it would run for this change.
