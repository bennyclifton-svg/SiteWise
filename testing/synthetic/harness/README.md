# Harness

Drops a scenario's documents into a local SiteWise, wave by wave, as a user
would, then saves what the app built and scores it against the scenario's
answer keys.

## Run

```
bash testing/synthetic/harness/serve.sh          # separate SiteWise on 127.0.0.1:8091
python testing/synthetic/harness/run.py --allow-live-jev --wave-snapshots \
    testing/synthetic/scenarios/ST01-base [more scenarios]
bash testing/synthetic/harness/serve.sh stop
```

`serve.sh` runs its own database (`sitewise_synth`) and file store, so test
projects never mix with the owner's real projects in the `:8080` dev
organisation. `run.py` refuses `:8080` and anything not on loopback.

Start a run with an empty organisation:

```
bash testing/synthetic/harness/serve.sh fresh    # stop, drop and recreate sitewise_synth, then start as usual
```

The firm directory is organisation-wide, so without `fresh` firms read in
earlier runs are matched again in later ones (FINDINGS F37). `fresh` drops
only `sitewise_synth`; the file store is content addressed and kept.

Each run writes `testing/synthetic/runs/<stamp>/<scenario>/`:

| Path | What |
|---|---|
| `run.json` | project id, git head, waves, every drop and its HTTP result |
| `wave-<n>/` | documents and profile after each wave (with `--wave-snapshots`) |
| `snapshot/` | unmodified API bodies after the last wave: documents, document details, profile, profile sources, invoices, procurement board, packages, price tables, cost plan, program, RFP reports |

## What the harness presses

Per wave: the drops, then **Update project profile**, waiting for filing,
proposal and invoice reading, and profile reading to go idle. After the last
wave, the clicks in `SCORING.md` §7: prepare the cost plan, prepare the
program, create one RFP per services package and open it (which assembles
its draft). It never corrects, accepts, dismisses or deletes anything.

Raw Jev exchanges are not recorded: the server has no recording switch,
and this work does not change app code. Every value the app stored is
saved with its band, confidence and who decided it.

## Score

```
R=testing/synthetic/runs/<stamp>/ST01-base
python testing/synthetic/harness/score.py --scenario testing/synthetic/scenarios/ST01-base \
    --snapshot $R/snapshot --json $R/field_score.json
python testing/synthetic/tools/score_shapes.py --shape testing/synthetic/types/T01-new-house/shape.yaml \
    --snapshot $R/snapshot --json $R/shape_score.json [--trigger cdc-pathway]
```

`score.py` covers the register, profile, invoices and fees; `score_shapes.py`
covers procurement, cost plan, program and RFPs. Outcomes are listed in
each file's docstring. There is no blended score.

## Tests

```
python -m unittest discover -s testing/synthetic/harness
```

## Tender simulation (layer 3)

The live run of `docs/plans/2026-11-27-tender-simulation-suite.md`: the
PM through the API, each firm through its own link, read from the mail the
server sent, on the real clock (closing 10 minutes after Release, Addendum
2 extends it by 5).

```
R=testing/synthetic/runs/<stamp>-tender-st01; mkdir -p $R/mail
SITEWISE_SINK_DIR=$PWD/$R/mail bash testing/synthetic/harness/serve.sh fresh mail
python testing/synthetic/harness/run.py --allow-live-jev --out $R testing/synthetic/scenarios/ST01-base
python testing/synthetic/harness/tender.py --allow-live-jev --chat --run $R testing/synthetic/scenarios/ST01-base
python testing/synthetic/harness/score_tender.py --run $R testing/synthetic/scenarios/ST01-base
```

From a worktree with no `.env` or `.tools` of its own, also set
`SITEWISE_HARNESS_ENV` (the `.env` to read) and `SITEWISE_HARNESS_PG_TOOLS`
(the `.tools` holding `pgsql-dist`, `pgdata` and `tesseract`).

- `smtp_sink.py`: a stdlib SMTP server on 127.0.0.1:2525 (no STARTTLS; the
  server's sender uses TLS only when offered). Each message is an `.eml`
  in `$R/mail/` with its envelope in `X-Sink-Envelope-*` headers.
- `serve.sh ... mail`: starts the sink, sets `SITEWISE_MAIL_SEND=1` and
  `SITEWISE_SMTP_ADDR`, turns OCR on (the tender pass reads page images),
  and puts the dev organisation on the team plan with `set-plan` behind a
  placeholder Stripe key, because a free organisation cannot send a
  six-firm tender (FINDINGS F59).
- `tender.py`: plays `scenarios/<s>/tender/cast.json` and `addenda.json`;
  renders each tender's markdown to PDF at lodgement (`pdfmini.py`, text
  only); sweeps every member read and each firm's page for a lodged figure
  while tenders are held; probes the frozen records, link isolation and one
  chat turn. Everything lands in `$R/tender/`. `--resume-post` replays only
  the steps after closing. Where the product refuses a step the harness
  cannot do otherwise, it records a `workaround` event (the RFT/RFP issue,
  FINDINGS F55).
- `score_tender.py`: `invariants.json`, `reading_score.json`,
  `timings.json` and `REPORT.md` in `$R/`.
