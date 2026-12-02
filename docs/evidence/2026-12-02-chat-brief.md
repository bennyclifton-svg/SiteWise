# The brief and all my jobs (Slice 4 of the press, plans and voice plan)

Date: 3 December 2026. Plan: `docs/plans/2026-12-02-chat-press-voice.md`,
Slice 4. Decisions: `docs/decisions.md` (`2026-12-02-chat-press-voice`,
"Slice 4"). Lanes A (the brief's figures) and C (the Projects page route and
org isolation). Built by an agent overnight; the owner has not seen it.

## What calls what

- A project's strip: `POST /projects/{id}/chat` with a whole message that
  asks for the brief (`briefAsked`, `internal/httpapi/chat_brief.go`) is
  answered after the chat-available check and the undo and press checks,
  before any Jev or model call. `projectBrief(…, briefFull)` reads at the
  same time: `ReadDelivery` (the register, with With, days late and due
  dates), `loadAttention` for every other record (ledger, packages and
  tenders, documents, Program, implications, cost plan, last report) and
  `MailMessages` (the latest 200). The register rows are converted once for
  `reports.Attention` (`deliveryRecords`, split out of `loadAttention`).
  `composeBrief` is pure and writes the lines; the answer event carries
  `text`, `lines` (each with its `view` or `go`) and `say`. The turn is
  stored like any other, with no model, rounds or tokens.
- `GET /projects/{id}/chat` reads `briefNeeds` beside the turns:
  `projectBrief(…, briefCount)`, the register and the ledger only. It
  returns `needs` when something is overdue with the PM, else 0.
- The Projects page: `ProjectsChat.tsx` (lazy, its own 3.9 kB chunk) posts
  to `POST /chat` (`internal/httpapi/chat_home.go`). Origin check and the
  member session, then `ProjectSummaries(org)`, the Projects list's own
  query. "brief me" runs `projectBrief(…, briefHome)` (register, ledger,
  tenders, mail) for each of the 30 most recently active projects not
  archived, six at a time, and ranks them. "open X" and "in X, …" match the
  name in Go and return `open` and `hand_off`; the client leaves the words in
  `chatBrief.ts` (module state, taken once) and navigates; the project's
  `Chat.tsx`, on its first read, sends them as if typed, with `spoken`.
- The model is never reached from either path: `chat_brief.go` imports the
  agent package for its event types only, and `chat_home.go` imports
  neither it nor the model client and does not touch `Deps.Chat`
  (`TestOnlyChatReachesTheModel` checks both files).

## Timings

Local test database (`sitewise_test` on 5433), Windows laptop, 20 samples
each, 3 December 2026:

| Path | Budget p50 / p90 | Measured p50 / p90 | Held by |
|---|---|---|---|
| `chat_brief` (one project, six register rows, the whole turn stored) | 100 / 250 ms | 23 / 43 ms | `TestChatBriefBudget` |
| `chat_brief_all` (eleven projects, ten with rows) | 250 / 600 ms | 13 / 41 ms | `TestChatBriefAllBudget` |

An earlier run gave 26 / 55 ms and 12 / 43 ms. The all-projects brief is
quicker than one project's because it skips the attention list's other
records (documents, Program, cost plan, implications) and reads six
projects at once. In the browser walk the Projects page's brief took 86 ms
on the e2e server (first call, cold) and the project's brief 165 ms
including the stream and the stored turn. Both rows are in
`bench/budgets.json` and `TestCommittedBudgets`; the production server
observes them as `chat_brief` and `chat_brief_all`.

## What could fail

- A record that cannot be read (ledger, tenders, mail) leaves its lines
  silent and is logged; the register's lines still stand. A register read
  that fails ends the turn with "The brief could not be read. Nothing was
  changed." On the Projects page, one project's failure fails the brief
  ("Try again").
- `MailMessages` reads the latest 200 messages; a project receiving more
  than that in a day undercounts.
- The Projects-page brief reads up to 30 projects; each is a register read
  (about ten queries in one snapshot) plus the ledger, the packages board
  and the mail. At ten projects it is well inside its budget; at 30 heavy
  projects it has not been measured.
- A hand-off is held in the page's memory: a full reload between the
  Projects page and the project drops it (nothing is sent).
- With chat off for the org, a hand-off waits in the project's input
  rather than being sent.

## Tests

- Go, pure: `TestBriefWords` (the phrases), `TestComposeBrief` (overdue
  with me, due this week, overdue with others, a claim awaiting its
  schedule and mail, in that order, with their moves, `say` and the
  count; and "Nothing is owed today."), `TestDayWords`, `TestHandOff`
  (with `openWords`), `TestMatchProjects` (one, two, none).
- Go, routes: `TestChatBriefIsGos` (empty project, then three rows; no
  model call; the placeholder count), `TestHomeChat` (worst first; open
  one, two ask, none; hand-off by comma and by colon; anything else; a
  second organisation's project never named, opened or counted, and its own
  brief sees only its own), `TestChatBriefBudget`, `TestChatBriefAllBudget`,
  `TestOnlyChatReachesTheModel`, the route walk.
- `TestCommittedBudgets` now lists `chat_press_words` (it had been
  failing since Slice 1) and the two new rows.
- Web: `chatBrief.test.ts` (the hand-off is taken once by its project; the
  placeholder words; the read-back uses Go's `say`). `npm run build` and
  `npm run test` pass but for the three known `engine.test.ts` failures.
- Playwright: `web/tests/chat-brief.spec.ts`, the Projects page's brief
  with nothing owed, then "Hand-off: brief me" opening the project and
  briefing it there.

Results: `internal/agent`, `internal/reports` and `internal/latency` pass.
`internal/httpapi` passes except `TestTransmittalPools` and
`TestTransmittalFromAndGlobalCap`, known failures before this slice.
`internal/store` passes except `TestTaxInvoiceLinkRuleCases`, which fails
the same way with this slice's store change stashed (not this slice's;
likely date-dependent, not investigated). The Playwright spec passes.

## Not built

- The Projects page keeps no history; its turns are not stored.
- No Playwright walk of a brief line's screen move.
- "Due this week" is the next seven days, not the calendar week.
- Reminders (follow-up, 3 December 2026): the PM's own open actions due
  today or before ("remind me in five days") are a brief line of their own
  right after "overdue with you" (`Reminder: "<title>" (due today)` or
  `(3 days ago)`, linking to the rows), counted in `Needs`, the placeholder
  and `say`; one due within seven days joins "due this week". Other
  people's actions do not show. `reports.Overdue` and the project report's
  attention list are unchanged, so an action past its date is still not
  "overdue" there.
- "Closed and unopened" tenders: SiteWise keeps no record of the PM opening
  a closed tender, so the line is "closed in the last seven days and not
  awarded".
- No chat eval key case for the brief (it never reaches the model).
