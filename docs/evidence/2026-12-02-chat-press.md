# Chat presses (Slice 1 of the press, plans and voice plan)

Date: 2 December 2026. Plan: `docs/plans/2026-12-02-chat-press-voice.md`,
Slice 1. Decisions: `docs/decisions.md` (`2026-12-02-chat-press-voice`).
Lanes A (the operations send mail and freeze records) and C (the
confirmation path). Built by an agent overnight; the owner has not seen it.

## What calls what

- The model prepares a press with `apply`, as any operation. `chatBox.apply`
  (`chat_tools.go`) runs the figure guard and `pressAddressCheck`, then
  `preparePress`: the operation's `PressCard` reads the records and gives the
  card's lines and exact words. The card is stored (`chat_prepared`, its text
  in `summary`) and sent as a `prepared` event with `act`, `head`, `words` and
  `final`. Nothing is written but the prepared row. No Jev call; the model
  round is the turn's own.
- The PM's click: `POST /chat/prepared/{id}/apply` → `decidePrepared`
  (`chat_press.go`) → `pressChanged` works the card out again and compares it
  with the stored text → `TakeChatPrepared` → `applyOps` → the operation's
  `Send` → `callRoute` runs the screen's own handler with the PM's cookie and
  origin. The route does its own checks and its one store write.
- The PM's "send it": `postChat` → `confirmation` (a pure word match) →
  `pressByWords` reads the latest turn's stored events for press cards still
  waiting (`ChatPreparedOf`) → one: `decidePrepared` as above, with the chat
  request's session; two or more: Go names them and asks; none: the message
  goes to the model. No model call on the Go path.
- `view` dialog `respond` → `checkRespondDialog` → `readResponse` (the same
  reading as the press) → the strip's `respond` dialog in `Project.tsx`
  opens the item's sheet and fills `Responses`' reply box.

Pressed routes: `POST /delivery/{item}/messages` (`delivery.respond`),
`PUT /delivery/{item}/addressees` (`delivery.lodge`), `POST /transmittals`
(`mail.send`), `…/tender/release`, `…/tender/addenda/{rep}/issue`,
`…/tender/close-out`, `POST /invoices/{inv}/schedule`
(`claims.issue_schedule`), `POST /reports/{r}/issue` (`reports.issue`).

## What could fail

- A route refuses at the press (mail off, a firm with no email, a held
  report): the refusal comes back in its own words, the card is reopened and
  nothing went.
- The records moved under a card (a title, a status, a firm, a figure, a
  closing): the press is refused with "This changed since the card was
  made", the card is dismissed, nothing goes. The check is the card's whole
  text, so a change that does not show on the card does not refuse it; the
  route's own version check still applies where the route has one (a formal
  response, the report's draft version).
- A card's own check refuses at the press (released already, every letter
  sent, rows not assessed): said in words, card dismissed.
- Words that look like a confirmation but are not the whole message go to
  the model, which may prepare a new card; it never presses one.
- `delivery.lodge` answers "off on this server" while `SITEWISE_PARTIES` is
  not set.

## Tests run

All on the shared test database, `-p 1`.

- `go test ./internal/httpapi/ ./internal/agent/ ./internal/store/` (whole
  packages, before the last edits): agent ok; httpapi failed only
  `TestTransmittalPools` (known: "SiteWise has sent all the mail it sends
  in a day", the shared database's daily pool); store failed only
  `TestTaxInvoiceLinkRuleCases`, which passes run alone (order-dependent on
  the shared database; this change touches no invoice code).
- After the last edits, run again by name: `TestChatRespondIsAPress`
  (the card's verb, head, words and final; nothing written before the press;
  another organisation's press is 404; "Yes, send it." presses with no model
  call and freezes exactly the card's words, the RFI answered; a title
  changed under a card refuses the press with 409 and nothing goes; an
  address nobody gave is refused, one the PM typed is kept),
  `TestChatSendItAsksAndKeepsToTheLatestTurn` (two cards: Go asks; the same
  cards a turn later go to the model; "send it and remind me on Friday"
  goes to the model; "Cancel that" dismisses with no model call),
  `TestConfirmationWords` (the phrase table), `TestChatPressWordsBudget`,
  `TestWriteRoutesHaveOperations`, `TestOperationsAreWellFormed`,
  `TestOnlyChatReachesTheModel` (`chat_press.go` added to the chat files that
  may import the agent loop: it uses the card type only and calls no model),
  `TestForwardedOperations`, `TestChatPreparesWhatNeedsAClick`,
  `TestChatGoWorkBudgets`: all pass.
- `go test ./cmd/chat-eval/ ./internal/chateval/`: pass, with `pp1` to `pp5`
  scored offline.
- `npm --prefix web run build` (tsc and vite): passes.
  `npm --prefix web run test`: 307 of 310; the 3 failures are the known
  ones in `src/program/engine.test.ts`.

Timing against the budget (stand-in model, local database):

| Path | Budget p50 / p90 | Measured p50 / p90 |
|---|---|---|
| `chat_press_words` ("send it", the response route, the turn stored) | 100 / 250 ms | 9 / 15 ms |
| `chat_simple_command` (unchanged path, for comparison) | 1,500 / 3,000 ms | 28 / 71 ms |

Preparing a press card is one model round as any command; its Go part reads
the records once for the card and once more at the press.

## Not built

- Slices 2 to 4 of the plan (plan cards, voice, the brief).
- `procurement.award` and `shares.create` as presses: see "Where the code
  departs" in the decisions section. Chat opens their dialogs filled in.
- A Playwright walk of the RFI-003 story. The web side was type-checked,
  built and unit-tested only; the press card's look (verb button, the grey
  "This cannot be undone." line, the words clipped to four lines with "Show
  all the words") was not seen in a browser.
- No live run of the new chat-eval cases (`pp1` to `pp5`); they are scored
  offline with the stand-in model only. Whether the real model prepares the
  press when asked for the act, and opens the dialog when asked to see it,
  is the live run's to measure.
- Each press except `delivery.respond` is covered by the route walk, the
  registry checks and its route's own tests, not by a test of its own card.
