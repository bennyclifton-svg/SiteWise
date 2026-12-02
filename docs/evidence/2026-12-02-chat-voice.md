# Chat voice (Slice 3 of the press, plans and voice plan)

Date: 2 to 3 December 2026. Plan: `docs/plans/2026-12-02-chat-press-voice.md`,
Slice 3. Decisions: `docs/decisions.md` (`2026-12-02-chat-press-voice`,
"Slice 3, voice"). Lane B (the strip), with lane C for the spoken
confirmation. Built by an agent overnight; the owner has not seen it.

## What calls what

- The mic (`MicButton` in `web/src/ChatVoice.tsx`) calls `useVoice().start`
  (`web/src/useVoice.ts`), which makes a browser `SpeechRecognition` (or
  `webkitSpeechRecognition`), `lang = "en-AU"`, interim results on. A tap is
  one utterance (`continuous = false`): the browser ends it after a pause
  and the strip sends it. Space held in the empty input is `continuous =
  true` and is sent on release. Tap again or Esc stops it and leaves the
  words unsent.
- Each result is tidied (`tidyHeard` in `web/src/voice.ts`: register
  numbers only) and written into the input; an overlay draws the words, grey
  while interim and ink once final.
- When a hearing ends, `heardAction` decides: send, or hold a bare
  confirmation heard below 0.7 confidence in the input. Sending is the strip's
  own `submit`, the same `POST /projects/{id}/chat` as a typed message, with
  `spoken: true`.
- Go (`internal/httpapi/chat.go`) reads `spoken`. "undo that", "send it" and
  "cancel" are answered first, as for a typed message, with no model call. A
  model turn gets `agent.Request.Spoken`, which puts
  `<spoken>The PM dictated this message; names and numbers may be
  misheard.</spoken>` in the turn's own message (`internal/agent/agent.go`,
  `dictated`), before `<on_screen>`. `knowledge/chat/system.md` has a
  "Spoken messages" section. The log line has `spoken=`.
- The figure guard's book (`internal/figures`) now also reads runs of
  number words as one number (`spokenNumbers`).
- When the turn ends and it was spoken and voice replies are on,
  `readBack` (`voice.ts`) picks what to say from the turn's events (plan
  `say`, press card, waiting card, change cards, answer, error),
  `speakable` makes it fit for the ear, and `useVoice().speak` says it with
  `speechSynthesis` (an `en-AU` voice when there is one). If it asks
  something and `mayReopen` allows, the mic reopens for six seconds, 300 ms
  after the speech ends.
- Nothing about voice reaches SiteWise but the words and the flag. No new
  route, no new dependency, no server-side speech provider.

## What could fail

- The browser's recogniser is a network service in Chrome and Edge. Offline
  or blocked, the strip says "The browser's speech service can't be
  reached. Type instead." Denied permission, no microphone, nothing heard:
  one plain line above the strip.
- Chrome's own recogniser (on the vendor's servers) may mishear names. The
  model is told the message was dictated and to ask rather than guess; Go's
  figure guard still refuses a figure the PM did not say.
- The app could hear its own read-back on a speaker phone. Guarded three
  ways: recognition is aborted before speaking, results arriving while
  speaking are dropped, and the mic reopens only after speech ends plus 300
  ms. Even then, a spoken "send it" only presses the one card the latest
  turn left waiting, through Go's `confirmation`.
- A low-confidence "send it" is not sent by itself. Safari reports
  confidence 0 (none); that is not held, so on Safari a misheard "send it"
  would be sent; Go still presses only the waiting card.
- `speechSynthesis` voices load late in Chrome; the first read-back may use
  the default voice with `lang = en-AU`. iOS Safari may refuse speech not
  started from a tap; the read-back then stays silent and the screen shows
  the result as always.
- A read-back that was cut off (Esc, typing, a tap) never reopens the mic.

## Browser support found

From the API surface (not tested on devices tonight): Chrome and Edge on
desktop and Android have `SpeechRecognition` (prefixed and, in current
Chromium, unprefixed) and `speechSynthesis`. Safari on macOS and iOS (14.5
and later) has `webkitSpeechRecognition` and `speechSynthesis`. Firefox has
`speechSynthesis` but no recogniser, so it shows no mic and no switch. The
mic and the switch are absent wherever the recogniser is.

## Tests

- Go, `go test -count=1 -p 1`:
  - `./internal/figures`: `TestNumbersSaidInWords` (fifty thousand, two
    hundred and fifty thousand, twenty-five, a million, a thousand and one;
    never "one two three" summed, never the tail of "one point five
    million"). Pass.
  - `./internal/agent`: pass.
  - `./internal/httpapi -run 'Chat|Prompt|OnlyChat|Route'`: pass (76 s),
    including the new `TestChatSpokenTurn`: the `<spoken>` line is in a
    spoken turn's message and not a typed one's, the cached prefix is the
    same, a spoken "Send it." presses the waiting response with no model
    call, and a variation claim for "fifty thousand dollars" passes the
    guard as $50,000.
- Web, `npm --prefix web run test`: `src/voice.test.ts`, 15 cases
  (register numbers joined and left alone, the bare press and its
  confidence hold, addresses, RFI numbers, money, dates, ids, the two-
  sentence cap, what to say for an answer, a change, a press and a plan,
  and the reopen-once rule). Whole suite: 326 pass, 3 fail, all in
  `src/program/engine.test.ts`, known and not this work.
- `npm --prefix web run build`: passes.
- Playwright, `npx playwright test tests/chat-voice.spec.ts tests/chat.spec.ts`
  (recogniser and speech stubbed with `addInitScript`; the stand-in model
  of `web/tests/e2eserver/chat.go`): 7 pass. The voice spec: a spoken
  command is sent with `spoken: true`, read back ("… budget forty-five
  thousand dollars. Say undo to take it back."), the mic reopens and hears
  "undo that", Go undoes it, and a typed turn is never read aloud; a bare
  "send it" heard at 0.41 waits in the input and nothing is sent; at 390 px
  the mic is the largest control at the foot, the input is 16 px and the
  open chat fills the screen.

Screens looked at (Playwright screenshots, desktop and 390 px): the strip
listening with the first-use line, heard words inking over the input and
the ground line; Esc leaving the words in the input.

## Not built

- No chat eval key case for a spoken turn: the eval runner does not send
  `spoken`.
- Not tried with a real microphone, a real phone or a real voice; the
  walk stubs both APIs.
- No `AudioContext` level meter: the ground line reacts to the recogniser's
  own sound events, so no second microphone prompt.
- Dates said with ordinal words ("the seventh of December") are not read
  by the figure guard; "7 December", which recognisers usually write, is.
- Slice 4 (the brief) is not started.
