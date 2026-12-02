# Chat plans (Slice 2 of the press, plans and voice plan)

Date: 2 December 2026. Plan: `docs/plans/2026-12-02-chat-press-voice.md`,
Slice 2. Decisions: `docs/decisions.md` (`2026-12-02-chat-press-voice`).
Lanes A (each step is a forwarded operation that may send mail or freeze a
record) and C (the plan is pressed by the PM's click or the PM's own "send
it" only). Built by an agent overnight; the owner has not seen it.

## What calls what

- The model sends the applies of one instruction, in the order the PM said
  them. `chatBox.apply` (`chat_tools.go`) keeps the turn's waiting steps in
  order (`chatBox.waiting`). Once one step waits, every later apply of the
  turn is prepared, not applied, even one with Undo (its line ends "It can
  be undone."). An apply before any waiting step applies at once with Undo,
  as before.
- A press step is prepared by `preparePress` with the turn's earlier
  waiting steps in its context (`withAhead`). Its checks may ask `relyOn`
  (`chat_plan.go`) whether one of them will make what it needs. Two checks
  ask: `checkSendDialog` for a claim whose schedule a `claims.issue_schedule`
  step issues first, and `readSend` for `issue: latest` after a
  `reports.issue` step. The card gets the line "Uses the payment schedule
  issued in step 1, which runs first."; the stored card text does not hold
  that line.
- At the end of the turn `closePlan` sends one `plan` event when two or
  more steps wait: `{type:"plan", plan:{steps:[{prepared_id, line, act,
  final}], say}}`. Past 12 steps it dismisses them all and says so.
- "Do all": `POST /projects/{id}/chat/plans/{turn}/apply` → `runPlan` →
  for each step still waiting, in order, `decidePrepared` (the card worked
  out again and compared, `TakeChatPrepared`, `applyOps`, the screen's own
  route) → a `step` event `{type:"step", step:{prepared_id, state:"done",
  card}}` or `{…, state:"refused", note, open}`. It stops at the first
  refusal, then sends an answer in words and `done`.
  `…/plans/{turn}/dismiss` dismisses what still waits (JSON
  `{dismissed:n}`).
- "send it", "do it", "do all" (whole message): `pressByWords` finds the
  latest turn's plan, runs `runPlan` on the chat stream, no model call.
  "cancel" runs `dismissPlan`.
- Every press, plan or single card, keeps what came of it in
  `chat_prepared.result` (`{card}` or `{refused}`); `GET /chat` returns
  each turn's prepared states, so a reload shows a plan with its steps done,
  refused and waiting.
- Web: `Chat.tsx` draws the plan card (`PlanCard`); `chatPlan.ts` works
  out each step's state (a waiting step after a refused one "did not run"),
  the head and the button.

## What could fail

- A step refused by its route (mail off, a firm with no email): the plan
  stops, the step reopens and can be pressed again; the steps after it did
  not run and wait.
- A step whose card no longer matches the records: refused with "This
  changed since the card was made", dismissed; nothing of it went.
- A press that needs a reversible step that waits (the turn read a
  document, or the step came after a press) cannot be prepared; it is
  refused at prepare time and the model is told to say so.
- The PM closes the strip mid-run: the run goes on to its end on the server
  (each step is whole); the reload shows where each step stands.
- Two plans' presses at once (two tabs): each step is taken once
  (`TakeChatPrepared`), so a step runs once; the other tab's step reads
  "already applied".

## Tests run

All on the shared test database, `-p 1`.

- `go test ./internal/httpapi/ -run 'TestChatPlan|…'`:
  `TestChatPlanRunsInOrder` (the RFI story: respond, send to an address the
  PM typed, a reminder said after the press waits with it; nothing applied
  before the press; one press runs the three in order; the RFI answered,
  one message queued, the action on the register owned by the PM with the
  date; a reload returns each step applied with its done card),
  `TestChatPlanStopsAtARefusal` (step 2's RFI withdrawn under the card:
  step 1 done, step 2 refused in its own words, step 3 did not run and
  still waits; the states read back; "cancel" dismisses with no model
  call), `TestChatPlanDoItInWords`, `TestChatPlanHoldsTwelveSteps`,
  `TestChatPlanSendsWhatAnEarlierStepIssues` (a send of an unissued
  schedule alone is not prepared; issue then send is, saying it uses step 1;
  nothing issued or sent before the press; the press issues, then sends):
  pass. `TestChatSendItAsksAndKeepsToTheLatestTurn` now expects two cards of
  one turn to be one plan pressed whole. `TestChatReadsCalcAndFind` gains
  `add_days` from today. The route walk, `TestOperationsAreWellFormed`,
  `TestOnlyChatReachesTheModel` (`chat_plan.go` added: it uses the agent's
  event types only and calls no model) and the Slice 1 press tests pass.
- `go test ./internal/httpapi/` (whole package): every test passes except
  `TestTransmittalPools` (known) and `TestTransmittalFromAndGlobalCap`, both
  refused with "SiteWise has sent all the mail it sends in a day": the
  shared test database's count of today's mail across every org, which the
  plan tests' own sends add to. Neither test touches chat. `./internal/agent/`
  and the store's chat tests: pass.
- `go test ./cmd/chat-eval/ ./internal/chateval/`: pass, with `pp6` to
  `pp8` scored offline.
- `npm --prefix web run build`: passes. `npm --prefix web run test`: 311 of
  314; the 3 failures are the known ones in `src/program/engine.test.ts`.
  `chatPlan.test.ts` (4 cases) passes.

Timing (stand-in model, local database): a plan of two steps pressed by
"do it" took 32 ms end to end (`TestChatPlanDoItInWords`), inside
`chat_press_words` (p50 100 ms, p90 250 ms, plus the routes run). No budget
row was added: a plan's press is its steps' routes in turn, each on the
same path as a single press. Preparing a plan adds no model round.

## Not built

- Voice read-back (Slice 3). The plan event's `say` is Go's sentence for
  it; it names addresses as written, which a speech engine reads badly.
- A browser walk of the plan card; it was type-checked, built and
  unit-tested only. The tick animation and the stopped state were not seen.
- A live run of `pp6` to `pp8`: whether the real model sends every step in
  one round, in the PM's order, is not measured.
- Prepare-time reliance beyond the two built (a schedule after its issue,
  the report's latest issue after its issue). Anything else that needs a
  waiting step is two turns.
- "undo that" does not reach a plan step done by a press; the step has its
  own Undo on the card.
- The done line for a send says the subject and recipients, not the TR
  number: the forwarded operation's done words are written before the route
  answers.
