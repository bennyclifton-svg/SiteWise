# Chat's read-ahead pick by Jev: evidence

Date: 29 November 2026. Plan: `docs/plans/2026-11-29-chat-jev-picker.md`.
Model `jev-1.13.0`. All figures are from `cmd/chatpick-eval` over
`data/eval/chatpick/questions.json`, a key of 144 questions that the agent
wrote and the owner has not read (`status: draft`). The agent also tuned
the wording against this key, so the figures flatter the picker; treat them
as an upper estimate until the key is real questions.

## The key

144 cases in nine groups: the place is named (20), paraphrased with no
keyword (40), a follow-up to the question before (15), decided by the
screen (10), spanning two or more places (10), a word pointing the wrong
way (15), vague (6), answered from documents or mail (18), and nothing to
read (10). Each case lists the places that must be read (`needs`) and fair
extras (`also`). The keyword list is scored on the same cases as the
server uses it: on a question only, at most two areas.

## Final wording, recorded run

`chatpick-3`, cut-off 0.30, within 0.25 of the strongest, at most three
places. Recording: `data/eval/chatpick/recording.json`. Re-score it with
`go run ./cmd/chatpick-eval -replay data/eval/chatpick/recording.json -misses`.

| Group | Chooser | Needed places read ahead | Questions fully covered | Reads per question | Unneeded reads per question |
|---|---|---|---|---|---|
| plain | Jev | 100% (20/20) | 100% (20/20) | 1.50 | 0.45 |
| | keywords | 75% (15/20) | 75% (15/20) | 0.95 | 0.20 |
| paraphrase | Jev | 98% (39/40) | 98% (39/40) | 2.10 | 0.85 |
| | keywords | 12% (5/40) | 12% (5/40) | 0.35 | 0.20 |
| follow | Jev | 100% (15/15) | 100% (15/15) | 1.80 | 0.67 |
| | keywords | 20% (3/15) | 20% (3/15) | 0.27 | 0.07 |
| screen | Jev | 100% (10/10) | 100% (10/10) | 2.00 | 0.90 |
| | keywords | 30% (3/10) | 30% (3/10) | 0.60 | 0.30 |
| multi | Jev | 79% (15/19) | 60% (6/10) | 2.50 | 0.90 |
| | keywords | 74% (14/19) | 50% (5/10) | 1.70 | 0.10 |
| trap | Jev | 100% (15/15) | 100% (15/15) | 2.13 | 0.73 |
| | keywords | 53% (8/15) | 53% (8/15) | 1.33 | 0.67 |
| vague | Jev | 50% (3/6) | 50% (3/6) | 3.00 | 1.00 |
| | keywords | 33% (2/6) | 33% (2/6) | 0.50 | 0.00 |
| words | Jev | 100% (18/18) | 100% (18/18) | 1.72 | 0.56 |
| | keywords | 0% (0/18) | 0% (0/18) | 0.22 | 0.22 |
| all | Jev | 94% (135/143) | 94% (126/134) | 1.90 | 0.72 |
| | keywords | 35% (50/143) | 31% (41/134) | 0.62 | 0.22 |

Of the ten cases with nothing to read, Jev's pick leaves six alone and the
keyword list seven. Four of the ten are requests put as questions, which
Go's rule keeps from Jev.

The eight questions not fully covered: one paraphrase (an RFI answer, read
from mail and documents instead of the register), four that span two areas
(the Program or the cost plan scored 0.14 to 0.39 as the second area), and
three vague ones (the Program, the report and invoices filled the three
places and the attention list, at 0.40 to 0.46, was fourth).

## The gate (plan, decision 6)

| Condition | Result |
|---|---|
| At least 95% of needed places picked | **Borderline.** 94% on the recorded run; 97% on an earlier run of the same wording (same key, same thresholds). Jev's answers move between runs |
| Better than the keyword list | Yes: 94% against 35% |
| Median question still one round, fewer two-round answers | **Not measured.** Needs the live model with the picker on |
| `chat_first_response` inside p50 1.5 s, p90 3 s with the wait | Jev's call: p50 193 ms, p90 210 ms, slowest 337 ms over 144 calls; none past the 500 ms wait. The Go share of the row is unchanged (see Tests). Not measured end to end with the live model |
| A stalled or refused Jev falls back within the wait | Yes: `TestChatPickFallsBackToTheKeywordList` (stalled, circuit open, refused, nothing picked) |

Not a clean pass. The picker is off on every server until
`SITEWISE_CHAT_PICK_ORGS` names an org.

## How the wording and the thresholds were reached

Three wordings were run live on the whole key, about 30 seconds each.

| Wording | Question | At cut-off 0.5, cap 3: needed places read, unneeded reads per question |
|---|---|---|
| `chatpick-1` | "Would a project manager need X to answer `question`? It holds …" | 84%, 1.52. The specifications and document text were picked for most questions; probabilities sat near 0.5 ("When does the Planning stage finish?" gave the Program 0.48) |
| `chatpick-2` | "Is its answer found in X?", with true and false criteria naming what X holds and what it does not | 78%, 0.25. Far fewer unneeded reads, but the false criterion ("found somewhere else") pushed down both areas of a two-area question |
| `chatpick-3` | "Is the answer, or a part of it, found in X?", the false criterion "the whole answer is found somewhere else" | 85%, 0.53 |

With `chatpick-3` the cut-off was lowered, because a missed place costs a
model round and an unneeded one costs tokens. At 0.30 with no margin:
97%, 1.38 unneeded reads per question. Adding the margin (only places
within 0.25 of the strongest): 96% to 97% on that run, 0.67 to 0.69. A
higher bar for the document and mail stores was tried and gave little, so
it was not added. The numbers were kept round; the sweep is printed by
`cmd/chatpick-eval -replay … -fit`.

A screening noul in the same request ("Does `question` ask for information
about the construction project?") did not separate requests from
questions: the ten nothing-to-read cases scored 0.01 to 0.31, and real
questions scored as low ("What should I be doing today?" 0.06, "Which
emails have we not replied to?" 0.08). It was removed and a Go rule
(`isRequest`) keeps "can you / could you / please" plus a doing verb from
Jev.

## Mined questions

`cmd/chatpick-eval -mine` on the local dev database (`sitewise_dev`, the
dev owner's org, 60 weeks): 12 finished turns, 3 questions. Too few to be a
test. For the record: 4 of 5 needed places for Jev, 1 of 5 for the keyword
list. Live turns were not read.

## Not measured

- Rounds per question and time to first word with the live model and the
  picker on.
- Tokens added by an unneeded read on a real project (Seven Hills).
- Accuracy on questions a PM actually typed.

## Tests

`go test -count=1 -p 1 ./...` on 29 November 2026, with the test database
on `127.0.0.1:5433`.

New tests, all passing: `internal/chatpick` (the pick, the wording, the
thresholds file, reading a turn's places) and in `internal/httpapi`
`TestChatPickReadsAheadWhatJevPicks`, `TestChatPickReadsAtMostTheCap`,
`TestChatPickIsNotAskedAboutACommand`,
`TestChatPickFallsBackToTheKeywordList`,
`TestChatPickSeesTheLastQuestionAndTheScreen`,
`TestChatPickRunsOnlyForNamedOrgs`, `TestPlacesAreTheReadAreas`,
`TestPrefetchPlacesAreReads`, `TestIsRequest`, `TestSubjectWords` and
`TestOnlyThePickReachesJevFromChat`.

Still passing: every existing chat test, `TestPrefetchFor` (the keyword
list is unchanged), `TestOnlyChatReachesTheModel`, `TestChatGoWorkBudgets`
and `TestChatScreenCommandBudget` (Go's share of the chat rows), the
budget list (`TestCommittedBudgets`, with `chat_pick` classed as a
component row), and `cmd/intake-bench`.

Failing, and not from this change:

- `TestMailBudgets`: `mail_inbound_accept` p50 about 453 ms against 300 ms.
  It fails the same way with this change stashed.
- `TestTransmittalFromAndGlobalCap` and `TestTransmittalPools`: the day's
  mail pool is spent in the shared test database.
- `TestMeridianAnswerKey`: 73 of 78, as recorded before.
- `TestMailRepairMigrationIsIdempotent` hit a deadlock once in the full
  run and passed when `internal/db` was run again on its own.

The last three were not re-run without the change; none touches chat.
