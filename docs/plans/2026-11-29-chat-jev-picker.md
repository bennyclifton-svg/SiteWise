# Chat: Jev picks what a question reads ahead

Date: 29 November 2026. Lane A (it changes rule 1). Built the same day, not
committed, off on every server until an org is named.

## Outcome

A PM's question in chat is answered in one model round more often, because
the right areas are already read when the model is first asked. Before
this, Go guessed the areas from a keyword list
(`internal/httpapi/chat_prefetch.go`) that covers 10 of chat's 15 read
areas and none of the documents or mail. A question with no keyword in it
("Are we exposed on the façade?") cost a model round just to ask for a
read. This serves time-to-decision: a saved round is seconds.

The idea came from a talk on Jev as a router: a small fast model picks the
intent, code does the rest, the large model is the fallback.

## Owner decisions (29 November 2026, in conversation)

1. **Jev replaces the keyword list only.** The model still answers and can
   still read anything else. A wrong pick costs time, never a wrong answer.
2. **Eighteen places.** Chat's 15 read areas and three stores of words: the
   list of filed documents, their text, and the project's mail. Picking
   single attributes (a profile field, a cost line) is the next step and is
   not built; it needs its own decision because it puts project data in
   Jev's state.
3. **The turn waits at most 500 ms.** Past that, or on any failure, the
   keyword list is used as before. Commands are not sent to Jev.
4. **Jev sees the PM's message, the screen's name and the last question
   with where it was answered from.** Nothing from a document, a message or
   a record.
5. **Read every place past a cut-off, at most three, strongest first.** The
   cut-off is engineering's, recorded in `data/chat/thresholds.json`; it is
   not an owner-approved band, because the pick is never shown and changes
   no record.
6. **Gate before switching on:** at least 95% of needed places picked on
   the key and better than the keyword list; the median question still one
   round; `chat_first_response` inside its budget with the wait included;
   a stalled or refused Jev falls back within the wait. The key is draft
   until the owner reads it; the picker may run for the owner's own org on
   a draft key and for no other org.
7. **Rule 1's new wording** (AGENTS.md): "A chat turn makes at most one Jev
   call, before the model is asked. It sees the PM's message, the screen
   and the last question, and nothing from a document or a message. It
   picks which areas Go reads ahead. Its pick is never shown, is never a
   record, and changes nothing. Every other Jev read from chat is still a
   card for the PM's click."

## What was built

- `internal/chatpick`: the 18 places, each with what it holds and what it
  does not; the one request (a noul per place, the boundary in each
  question's true and false criteria); the thresholds and the pick; reading
  which places a recorded turn read. TypeSafe pages are cited in the code:
  many nouls in one request for a checklist (primitives/noul, patterns),
  a high value meaning yes, state values named by path, small state
  (how-to-build, jev-1.13), thresholds set by the cost of error
  (confidence, noul).
- `internal/httpapi/chat_pick.go`: the call, with the wait held whatever
  the client does; the state; the org list. `chat_prefetch.go`: `readAhead`
  (Jev's pick, else the keyword list), the calls each place becomes, the
  subject words for the two searches, and the rule that keeps a request put
  as a question ("can you add…") from Jev.
- `chat.go`: one call per question turn before the model; the places a turn
  read and how they were chosen are stored on the turn (`answer.read`,
  `answer.pick`: place ids and a time, no words) and logged.
- `cmd/sitewise`: `-chat-data` (default `data/chat`) and
  `SITEWISE_CHAT_PICK_ORGS`. Both are needed or the picker is off.
- `cmd/chatpick-eval`: live run, replay, sweep, and mining one org's
  recorded turns. Key: `data/eval/chatpick/questions.json` (144 cases,
  draft). Recording of the final wording: `data/eval/chatpick/recording.json`.
- `bench/budgets.json`: `chat_pick`, p50 350 ms, p90 500 ms (release row).
- Release packaging copies `data/chat` and the service passes `-chat-data`.

What calls what: `postChat` → `readAhead` → (`ChatPick.pick` → Jev client,
interactive, one attempt) → `prefetchPlaces` → the agent's existing
read-ahead, which runs the same read tools the model would call.

## Results

See `docs/evidence/2026-11-29-chat-jev-picker.md`. In short, on the draft
key with the final wording (`chatpick-3`), cut-off 0.30, within 0.25 of the
strongest, at most three:

| | Jev's pick | Keyword list |
|---|---|---|
| Needed places read ahead | 94% and 97% (two runs) | 35% |
| Questions fully covered | 94% and 96% | 31% |
| Reads per question | 1.9 | 0.6 |
| Reads that were not needed | 0.7 per question | 0.2 |
| Jev call | p50 193 ms, p90 210 ms, none over 500 ms | none |

## Deviations from what was agreed

- **A margin was added to the cut-off.** A cut-off alone read 1.4 unneeded
  places per question. Reading only places within 0.25 of the strongest
  halves that for the same coverage. It is a second number in the
  thresholds file.
- **Commands put as questions are stopped by a Go rule, not by Jev.** A
  screening question ("does this ask for information?") was tried in the
  same request and could not tell "What should I be doing today?" (0.06)
  from "Can you rename the stage?" (0.04). It was removed.
- **The mined test set is three questions.** The dev database holds 13
  chat turns. The written key carries all the weight, and it was written
  by the agent that tuned the wording against it.
- **The picker is off unless the server names an org**
  (`SITEWISE_CHAT_PICK_ORGS`), which is how decision 6's "owner's org only"
  is held.

## Not done

- **The gate is not a clean pass.** 94% on the recorded run is under 95%;
  another run of the same wording gave 97%. Jev's answers move a little
  between runs. Treat the gate as borderline on a draft key.
- **Rounds per question with the live model are not measured.** The
  measure that matters to the PM (fewer two-round answers) needs
  `cmd/chat-eval -live` run with the picker on, or a week of the owner's
  own use read from the turn log (`ahead=jev … rounds=`).
- **The size of each area's read on a real project is not measured**, so
  the cost in tokens of 0.7 unneeded reads per question is not a known
  number. The two word stores are the heaviest (up to 14 passages).
- **Vague questions** ("How is the project going?") pick the Program, the
  report and invoices and miss the attention list (3 of 6 covered).
- **Questions that span two areas** are the weakest group (79% of needed
  places): Jev scores the second area low.
- **Statements that are questions** ("I need to know where the façade
  money went") are not sent to Jev: Go's question test misses them. Not
  counted yet.
- Nothing is deployed. The owner has not read the key.

## How chat runs it

Nothing for the PM to learn and nothing on screen: the same strip, the same
answers, sooner.
