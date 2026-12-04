# Landing page: the times it states, and the sample project behind it

3 December 2026. Lane B (the public landing page). Nothing in the product
changed.

The landing page now shows the Seven Hills Townhouses sample
(`docs/landing_demo_corpus/seven-hills/landing-cut`) and states how long things
took. Every time on the page comes from `web/src/landing/speed.ts`, and every
figure in that file was measured as set out here. The page states no time
that was not measured.

## What was measured

All on the development machine (Windows, the Go server on `127.0.0.1:8080`,
PostgreSQL on the same machine), with live Jev calls, timed from the client
by `web/scripts/measure-landing-speed.mjs`.

| What the page says | Figure | How it was taken |
|---|---|---|
| A folder of 48 documents filed | 2,020 ms | The 48 files of `1-project-folder` posted to a new project six at a time, as a browser sends a dropped folder. From the first upload to the last document reading `filed`. All 48 filed. Each document, upload to filed: p50 246 ms, p90 273 ms, max 331 ms. |
| One document filed | 230 ms | 16 of the same files posted one at a time to another new project. Upload to `filed`: min 216, p50 230, p90 252, max 255 ms. The upload's own reply: p50 16 ms. |
| The folder read into the project profile | 20,999 ms | `POST /profile/read` on the 48-document project, to three quiet readings of `/profile/progress` in a row (the 1.2 s of waiting taken off). Up to 22 documents in flight. The profile went from revision 0 to 44. |
| Cost plan opens | 6 ms | `GET /cost-plan` on the sample project, 20 calls after one to warm the connection: p50 6, p90 8 ms. |
| Program: 28 activities dated | 6 ms | `GET /program`, which works the dates out on each read: p50 6, p90 8 ms. |
| Three tenders compared | 27 ms | `GET /procurement/packages/{main works}/prices`, the evaluation table: p50 27, p90 32 ms. |
| "Brief me" answered | 74 ms | `POST /chat` with "Brief me" (Go, no model call), to the end of the reply: 5 calls, p50 74, max 82 ms. |

Also measured, not on the page: the profile read 18 ms, the register 3 ms.

## What these figures are not

- They are one run on one machine, not a benchmark. The budgets in
  `bench/budgets.json` are unchanged and remain the product's promise
  (filing p50 1 s, p90 2 s).
- The sample's documents are short text files. A scanned drawing set or a
  long PDF takes longer to upload and to read; the 2.0 s is this folder's
  time, which is why the page says "on the sample project shown here".
- The server and the database were on the same machine as the client, so
  there is no network time in the screen reads.

## Cost

The page says 10 cents a document on Starter. That is the published price
divided out: $50 a month for 500 documents. It is not a measured running
cost.

## The sample project

The pictures were taken from the Seven Hills project in the development
database (`7fda0388-…`), prepared through the product's own routes:

- Building services is one row holding its three quotes (it was three
  disciplines combined, which left nine empty firm cells in the picture).
- The suggested head contract became "Main works"; the three builders'
  tenders were dropped on it and read. Redgum's tender leaves out the on-site
  detention tank, so $420,000 was typed against it (its own clarification
  letter's figure). Like for like: Redgum $9,500,000, Ironbark $9,340,000,
  Calderline $9,460,000. Ironbark was awarded through the Award dialog.
- Cost plan: the estimate lines the award replaced were deleted; the
  $180,000 section 7.11 contribution and a $460,000 construction contingency
  were typed in.
- Program: start 22 April 2025 and construction 290 days, which puts
  construction at 5 May 2026 to 14 June 2027, as the client brief has it.
- Profile: the quality level (read as "mid-range custom home", which is not a
  townhouse choice) was marked unknown.
- Four consultant rows with no quotes were removed, and an RFP or RFT was
  created on every remaining row.

One change was made in SQL, not through a screen: eight evaluation rows that
no builder priced were retired on the Main works package, standing in for an
RFT whose schedule lists the seven lines the builders used.

## The pictures

`web/scripts/make-landing-shots.mjs` now captures all five screens (profile,
cost plan, program, procurement, the Main works evaluation), measures every
cover from the live page at the same moment, and writes the `.webp` files and
`shots.json` itself. The two tender pictures are no longer measured by hand.

## The chat examples

4 December 2026: the examples in `web/src/landing/toldScript.ts` were played
through the real chat on the sample project, and the page shows only the
nineteen that worked, with the cards, figures and words chat returned
(`docs/evidence/2026-12-04-landing-examples-played.md`, the second run on a
new project). Two carry a time:

| What the page says | Figure | How it was taken |
|---|---|---|
| "Brief me" answered | 78 ms | `POST /projects/{id}/chat` with "Brief me" on the played project at the end of the run (Go, no model call), Enter to done: 10 calls, 58 to 189 ms, median 78 ms. The first run's five took 57 to 182 ms. |
| The builder's tender ready to release | 2,471 ms | `POST /projects/{id}/chat` with example 8's message, Enter to done: the tender's document, 36 attachments and closing set with Undo and the Release card prepared, in one model round. One run, on a private server on the same machine. The first run took 2,238 ms. |
