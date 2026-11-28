# Tender simulation, layer 3: 20261128-052203-tender-st01

Mail: SMTP sink, 43 messages saved as .eml. Every figure below is from this run's files; nothing is blended.

## Harness workarounds (each is a finding)

- trade.main_works: issue route refused (unreviewed_clauses); draft marked issued in sitewise_synth as e2eserver /__e2e/issue-rft does, with the draft's exported PDF as the issue file
- consultant.structural: issue route refused (unreviewed_clauses); draft marked issued in sitewise_synth as e2eserver /__e2e/issue-rft does, with the draft's exported PDF as the issue file

## Invariants

| # | Invariant | Result |
|---|---|---|
| 1 | Same information, same time | pass |
| 2 | Closing is the server's | fail |
| 3 | Late follows the switch | pass |
| 4 | Held and sealed (leak sweep) | pass |
| 5 | Frozen | fail |
| 6 | Only the PM's press sends | pass |
| 7 | A link opens one firm's page | pass |
| 8 | Award from priced cells; Undo restores | pass |

## Readings (counts)

| Outcome | Count |
|---|---|
| addenda_acknowledged:right | 5 |
| addenda_acknowledged:to_check | 3 |
| exclusion:right | 3 |
| firm:right | 8 |
| line:blank | 22 |
| line:right | 46 |
| total:blank | 3 |
| total:right | 5 |

### trade.main_works

| Firm | Total expected | Total read | Lines right/of | Addenda | Exclusions |
|---|---|---|---|---|---|
| A Kestrel Built Pty Ltd | 100952000 | 100952000 (right) | 12/12 | [1, 2] (right) | none keyed |
| B Marlow & Hext Constructions Pty Ltd | 110455000 | None (blank) | 0/12 | [] (to_check) | none keyed |
| C Halvorsen Building Group Pty Ltd | 96035000 | 96035000 (right) | 12/12 | [1] (right) | right, right |
| D Northgate Residential Pty Ltd | 109555000 | 109555000 (right) | 12/12 | [1, 2] (right) | none keyed |

### consultant.structural

| Firm | Total expected | Total read | Lines right/of | Addenda | Exclusions |
|---|---|---|---|---|---|
| A Okoro Structural Pty Ltd | 880000 | 880000 (right) | 5/5 | [1, 2] (right) | none keyed |
| B Lindqvist Engineering Pty Ltd | 948000 | None (blank) | 0/5 | [] (to_check) | none keyed |
| C Castellan Engineers Pty Ltd | 845000 | 845000 (right) | 5/5 | [1] (right) | right |
| D Varga Structures Pty Ltd | 970000 | None (blank) | 0/5 | [] (to_check) | none keyed |

## Timings against bench/budgets.json

| Path | Samples | p50 ms | p90 ms | Budget p50/p90 | Within |
|---|---|---|---|---|---|
| account | 2 | 7.7 | 12.5 | no row |  |
| award_write | 8 | 48.4 | 63.2 | 200.0/500.0 | True |
| cost_plan | 6 | 4.1 | 24.3 | no row |  |
| documents | 15 | 4.5 | 21.3 | no row |  |
| filing | 1 | 30.8 | 30.8 | no row |  |
| guest_lodge | 10 | 33.1 | 38.6 | 3000.0/6000.0 | True |
| guest_open | 40 | 22.6 | 32.3 | 100.0/250.0 | True |
| guest_question | 2 | 27.9 | 41.1 | 100.0/250.0 | True |
| invoices | 11 | 6.9 | 32.6 | no row |  |
| mail | 11 | 5.3 | 19.9 | no row |  |
| mail_delivery | 12 | 375.0 | 480.9 | 3000.0/10000.0 | True |
| packages | 2 | 12.4 | 17.4 | no row |  |
| price_table_tender | 9 | 35.0 | 52.0 | 150.0/300.0 | True |
| probe | 3 | 61.7 | 67.3 | no row |  |
| procurement_row | 1 | 17.6 | 17.6 | no row |  |
| report | 13 | 41.0 | 49.6 | no row |  |
| report_create | 1 | 17.3 | 17.3 | no row |  |
| report_draft | 1 | 85.0 | 85.0 | no row |  |
| report_edit | 10 | 56.0 | 126.3 | no row |  |
| reports | 2 | 5.5 | 9.0 | no row |  |
| tender_addendum | 4 | 72.7 | 99.3 | 200.0/500.0 | True |
| tender_close_out | 2 | 30.2 | 30.9 | 200.0/500.0 | True |
| tender_edit_record | 30 | 13.6 | 28.3 | 100.0/250.0 | True |
| tender_record | 2 | 12.6 | 12.9 | 100.0/250.0 | True |
| tender_release | 2 | 105.5 | 113.7 | 200.0/500.0 | True |
| tender_sheet | 55 | 8.8 | 28.4 | 100.0/250.0 | True |
| transmittal_send | 2 | 17.2 | 18.2 | 100.0/250.0 | True |
