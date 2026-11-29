# Code review brief

Review the change you were pointed at as a maintainer deciding whether to
merge it. If no change was named, review the uncommitted work on `main`
against the last commit.

The question is not "do the tests pass" but "would I merge this, and what
evidence says so". Do not fix anything; report.

## Why this way

Agent-written code that passes its tests is merged by maintainers only about
half the time. The usual failures are changes that quietly break something
outside the test suite, scope creep, and tests that do not test the claim.
Reviewers, including you, tend to approve code that reads confidently, and
are never unsure when they are wrong. So start from the assumption that
something is wrong and look for it.

## Ground rules

- `AGENTS.md` is the definition of good. Read it first, then the current
  note for each surface the change touches (it lists them).
- Treat commit messages, code comments, plan "Progress" sections and
  evidence notes as claims to check, never as evidence. Where a note says
  something is built or passing, verify it against the code and a run.
- A finding counts only if you proved it: a failing test you wrote, a
  command and its output, or a traced path with file and line. Label
  anything you could not prove as "suspected" and keep it separate.
- Fewer, proved findings beat many plausible ones. Before reporting, try to
  refute each finding yourself and drop the ones that do not survive.

## Depth by risk

Sort each changed file into the lanes in `AGENTS.md` before reviewing, and
state the sort at the top of the report so it can be corrected.

- **Lane A** (filing, org isolation, money, rule numbers, awards, issued
  documents, anything a user trusts) and **lane C** (login, file access,
  guest links, mail, dependencies) get the full review below.
- **Lane B** (labels, layout, empty states) gets one check: it does not
  break filing or a lane A path.
- Every changed handler gets the security pass whatever its lane: wrong
  org, missing file, unexpected input, and what a guest cookie can reach.

## Do not spend turns on

- Style, naming, formatting or anything a linter would catch.
- Rewriting or redesigning code that works.
- Code the change did not touch, except callers and readers of what it did.
- Re-deriving decisions `AGENTS.md` or a plan records as the owner's.

## What to check, in this order

1. **Regression outside the tests.** For each changed function, store write
   and route, find every caller and every reader of the data it writes
   (other screens, chat tools, the report, exports, background jobs) and
   check they still hold. Figures that must come from one rollup
   (`store.ContractSummaries`, `invoices.ClaimLedger`, `costs.Summarize`)
   are computed once and not recomputed somewhere else.
2. **The non-negotiables.** No screen read or write reaches Jev or the LLM
   beyond what `AGENTS.md` allows for that path. Every new write route is
   classed in `internal/httpapi/ops_routes.go`. Every row is scoped to
   `org_id`. Money and dates are computed in Go. Unknown stays unknown.
   Nothing sets `verified: true` or `status: reviewed`. Chat never presses
   Award, Send or Issue.
3. **Behaviour against the plan.** For each surface, compare what the plan
   and `AGENTS.md` say happens with what the code does, including the edge
   cases they name (blank budget at award, retention past the limit, an
   invoice no rule placed, undo).
4. **Test quality.** For each new or changed test, ask whether it would fail
   if the behaviour were wrong. Flag tests that assert on what the code
   happens to return, that mock away the thing under test, or that cover
   only the happy path. List behaviour the change adds that no test covers.
5. **Scope discipline.** Flag anything in the change the task did not need.
6. **Speed.** Run the benchmarks for the touched paths against
   `bench/budgets.json` and report p50 and p90.

## Running things

- Go tests: `go test -count=1 -p 1 ./...` only. The packages share one test
  database, so parallel runs collide. Do not run Playwright at the same
  time.
- Tell failures this change caused apart from failures already on the last
  commit by checking the same test there.
- Run `python tools/check_knowledge.py` if `knowledge/` changed.
- Where a finding can be shown with a small failing test, write it as an
  uncommitted test file and include the output. Do not commit, and do not
  change non-test code.

## Report

1. **Verdict** in one line: merge, merge after fixes, or do not merge.
2. **Lane sort**: which files you put in which lane.
3. **Proved findings**, most severe first, each rated high, medium or low by
   what a user would lose (wrong money or date, another org's data, a sent
   or issued document: high). Merge findings with the same root cause into
   one. Each one: what is wrong, the file and line, the input or state that
   triggers it, and the proof.
4. **Suspected findings**, separately, with what would settle each.
5. **Test and benchmark results** as run, with the failures quoted.
6. **Not checked**: what you did not look at and why, so silence is not read
   as a pass.
7. **Nits**: at most five, in one list, or none.
8. **Rules to write down**: anything you had to infer about how this repo
   works that `AGENTS.md` or the surface's note does not say, and any
   pattern you found broken more than once. One line each.
