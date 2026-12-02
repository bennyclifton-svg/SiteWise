# Knowledge schema

`knowledge/` is SiteWise's compiled model of the building. It is data, not
code. The Go app loads it at startup. Jev questions in it run against project
passages; everything else is evaluated by code.

Five layers (see `docs/design/2026-09-29-foundation-design.md` §2):
systems, determinants, rules, interfaces, failure modes.

## Layout

```text
knowledge/
  SCHEMA.md                 this file
  systems.yaml              top-level systems (lead-owned; do not edit in a cluster)
  determinants.yaml         project determinants (owned by the determinants cluster)
  tables/<table_id>.yaml    lookup tables used by rule `derives` (determinants cluster)
  clusters/<cluster>/
    systems.yaml            child systems under the cluster's top-level systems
    rules.yaml
    interfaces.yaml
    failure_modes.yaml
    proposed_determinants.yaml   determinants this cluster needs that are not in determinants.yaml
    REPORT.md               coverage, gaps, contradictions, cross-cluster edges
```

Every file is a YAML mapping with `version: 1` and one list key (`systems`,
`rules`, `interfaces`, `failure_modes`, `determinants`). Run
`python tools/check_knowledge.py` before finishing; it must pass.

## IDs

| Kind | Form | Example |
|---|---|---|
| System | dotted path from a top-level id, lowercase, hyphens inside segments | `fire-active.sprinklers` |
| Determinant | snake_case | `rise_in_storeys` |
| Rule | `rule.<instrument>.<slug>` | `rule.ncc.type-of-construction` |
| Interface | `if.<slug>` | `if.services-penetrate-fire-rated-construction` |
| Failure mode | `fm.<slug>` | `fm.plastic-pipe-without-fire-collar` |
| Table | snake_case | `type_of_construction` |

IDs are permanent once merged. Never reuse one for a different meaning.

## Verified tables and pending derivations

Tables use a separate mapping: `version`, `id` (matching the filename),
`status`, `verified: true`, `instrument`, `clause`, `primary_source` (HTTPS),
`checked_on`, `inputs`, `outputs`, `scope`, `exclusions`, and `rows`.
Every row supplies all outputs. Table inputs reference determinants. A verified
transcription remains `status: draft` until the owner reviews it. Verification
does not implement exceptions or establish applicability to a project.

A rule awaiting an authoritative table keeps its `derives` contract with
`pending: true` and a `reason`. Code must return unknown for that derivation;
it must never execute seed numbers or substitute a default. Active derivations
must reference an existing verified table. The strict checker enforces this.
A `derives.gives` target must be a derived determinant whose `by` names that
rule. Keep computed requirements distinct from extracted design/provided values.

Verified rule clauses and numeric claims include `primary_source` next to their
verification flag. A verified clause locator does not verify every claim in
the rule. Corrections retain the rejected seed claim in notes or the verification
report rather than marking a contradictory claim verified.

## Determinant evidence contract

An extracted fact belongs to a building, part, storey, compartment or element;
retain that scope with its document and passage provenance. Never merge facts
from different physical scopes into one project-wide scalar. Missing evidence
and contradictory evidence both remain unresolved.

For boolean determinants, use Choice with `stated_true`, `stated_false` and
`not_stated`; code maps only the first two to booleans. Silence is not false.
For `multi_choice`, compile one independent option-presence question per option
in the same fan-out, using the question as a wording template; one Choice cannot
return a set. An option not mentioned remains unknown, not explicitly excluded.
For `pre_parsed`, include the candidates for that determinant in state; code
builds Choice criteria from those candidates plus `none`, and copies the selected
source value. The empty criteria maps in these templates are not API requests.
Scope, units, conflicts, thresholds and option generation are code responsibilities.
See [pre-parsed extraction](https://docs.typesafe.ai/cookbooks/pre_parsed_value_extraction_cookbook),
[primitives](https://docs.typesafe.ai/primitives), and
[fan-out](https://docs.typesafe.ai/patterns/fan-out).

## Common fields

- `sources` (required): list of `{seed: <file in data/reference/clerk/data/seed>, anchor: "<exact heading line, including the #s>"}`. The checker resolves this citation against the in-repository source archive and verifies the anchor exists. These are permanent provenance citations, not pending extraction instructions.
- `status` (required): `draft` for everything written from the seeds. Only the owner promotes to `reviewed`.
- `notes` (optional): short, for reviewers. Never read at runtime.

YAML trap: never use `on`, `off`, `yes`, `no`, `y` or `n` as keys or unquoted
option ids. YAML 1.1 reads them as booleans. Quote option ids that look like
numbers or booleans (`"5"`, `"1a"`).

## Systems

```yaml
- id: fire-active.sprinklers
  parent: fire-active
  label: Automatic fire sprinklers
  describes: >-            # Jev criterion text: what a passage about this system talks about
    Sprinkler heads, pipework, control and alarm valves, and sprinkler water
    supply design (wet, dry, pre-action or deluge).
  excludes: >-             # boundary cases: similar things that are NOT this system
    Fire hydrants, hose reels and domestic water supply.
  status: draft
  sources: [...]
```

`describes` and `excludes` are read by Jev when it labels passages, so write
them literally and include the boundary cases. Keep a parent's children
mutually exclusive and at most 40 per parent.

## Determinants

```yaml
- id: rise_in_storeys
  label: Rise in storeys (NCC definition)
  value: integer            # integer | number | boolean | choice | multi_choice
  unit: storeys             # for numbers
  options: [...]            # for choice: [{id: "5", describes: "..."}]
  derived: false            # true = computed by code from other determinants (then `by: <rule id>`)
  extraction: pre_parsed    # pre_parsed = code finds candidate values, Jev picks one or none
                            # choice = Jev chooses among options directly
  question:                 # see Questions; omitted when derived
    ...
  status: draft
  sources: [...]
```

## Rules

```yaml
- id: rule.ncc.type-of-construction
  title: Type of Construction required
  instrument: NCC 2022 Volume One      # or "AS 2118.1:2017", "EP&A Regulation 2021 (NSW)"
  clause: "C2D2, Table C2D2"
  clause_verified: false               # set true only after checking the instrument's own text
  systems: [structure, fire-passive]
  applies_when: <predicate>            # optional; omitted = always
  derives:                             # optional; a code lookup, never Jev
    table: type_of_construction
    inputs: [ncc_class, rise_in_storeys]
    gives: type_of_construction        # a derived determinant
  requires: >-                         # one plain statement of the requirement
    ...
  evidence: <question>                 # optional; Jev checks whether a passage addresses it
  numbers:                             # every numeric claim, copied from the seed
    - {claim: "Type A for Class 5 with a rise in storeys of 4 or more", verified: false}
  related_rules: [rule id, ...]
  status: draft
  sources: [...]
```

## Interfaces

```yaml
- id: if.services-penetrate-fire-rated-construction
  type: penetrates   # penetrates | sequences | loads | supplies | controls | depends_on | shares_space | boundary
  from: [hydraulic, mechanical, electrical, comms-security]   # systems (any level)
  to: [fire-passive.rated-elements]
  applies_when: <predicate>
  summary: >-
    ...
  governed_by: [rule ids]
  hold_point:                 # only for `sequences`
    before: <system or activity>
    after: <system or activity>
    evidence: what proves the hold point was released
    release: <question>       # optional noul with `status`; see below
  responsibility: >-          # optional: who designs / installs / certifies each side
    ...
  resolved_when: [<question>, ...]   # Jev nouls; each true answer is evidence the interface is addressed
  failure_modes: [fm ids]
  cross_cluster: true         # true when `from` and `to` sit in different clusters
  status: draft
  sources: [...]
```

Direction: `from` acts on `to` (services penetrate construction; fire water
supplies sprinklers; detection controls fans; sprinkler concession: FRLs
depend_on sprinklers).

`hold_point.release` (optional) is a noul in the Questions format
with its own `status` (`draft` until the owner reviews it), authored per
interface by the knowledge owner. It asks whether a passage states that the
inspection in `hold_point` was carried out and the work released; `runs_on`
names the systems whose passages it reads. A true answer is only a proposal:
a user marks a hold point released, and Jev never gives a date.

```yaml
hold_point:
  before: substructure.slab-on-ground
  after: structure.concrete
  evidence: Reinforcement inspection release identifying the pour.
  release:
    type: noul
    instructions: >-
      Using `text`, does this passage state that the inspection described in
      `hold_point` was carried out and the work was released to proceed?
    criteria:
      true: It states the inspection was completed and the work may proceed.
      false: It only requires, schedules or requests the inspection.
    runs_on: [structure.concrete]
    status: draft
```

## Failure modes

```yaml
- id: fm.plastic-pipe-without-fire-collar
  attaches_to: {interface: if.services-penetrate-fire-rated-construction}   # or {rule: ...} or {system: ...}
  severity: life-safety      # life-safety | compliance | durability | cost | programme
  detector: <question>       # a noul
  flag_when: true            # the detector answer that means the failure is present
  status: draft
  sources: [...]
```

## Predicates (`applies_when`)

Evaluated by code over determinants and present systems:

```yaml
applies_when:
  all:
    - {det: ncc_class, any_of: ["5", "6", "7a", "7b", "8", "9a", "9b"]}
    - {det: rise_in_storeys, gte: 4}
    - {system_present: fire-active.sprinklers}
  any: [...]
  not: {det: sprinklered, is: true}
```

Operators: `any_of`, `eq`, `is` (boolean), `gt`, `gte`, `lt`, `lte`,
`system_present`. Nest `all`, `any`, `not`.

**Program library only** (`knowledge/program/`, see "Program library
(2026-10-18)"). Two more forms, rejected anywhere else:

```yaml
- {cond: planning, any_of: [da, ssd]}          # a Profile condition
- {cond: procurement_route, eq: traditional}
- {work_action: {system: substructure, any_of: [new, replace]}}
```

- `cond: <key>` reads a Profile condition (`profile/taxonomy.yaml`
  `conditions`, stored as `hdr.cond.<key>`) with exactly one of `any_of` or
  `eq`. The key must exist and each value must be one of its `options` or
  `user_options`. The approval pathway is `cond: planning` (`exempt`, `cdc`,
  `da`, `ssd`, `planning_permit`) and the procurement route is
  `cond: procurement_route` (`traditional`, `design_construct`, `eci`,
  `managing_contractor`, `alliance`, `ppp`); there are no duplicate planning
  keys for them (owner answer Q1, 19 October 2026). A condition with no value
  is unknown.
- `det: work_type` in a program predicate must compare with `any_of` or `eq`
  against `profile/taxonomy.yaml` work type ids; code feeds it from the
  Profile's work types.
- `work_action: {system: <id>, any_of: [...]}` is true when an included work
  item (`work_items.inclusion = included`) on that system, or below it, has
  one of the actions. It is evaluated by code exactly like `works` (an item
  on an ancestor, or with no action yet, is unknown; no items is false).
  `any_of` is a non-empty subset of `new`, `replace`, `upgrade`, `alter`,
  `repair`, `remove`, `investigate`, each an id in `works/actions.yaml`.
  `retain` brings no activities and may not select a fragment. `remove`
  selects demolition fragments. `investigate` selects an investigation
  fragment (its usual length); an investigate item no fragment covers brings
  one Investigation activity from generation with `du.investigate-default`.

## Questions (Jev)

A question mirrors the TypeSafe API
([primitives](https://docs.typesafe.ai/primitives)) plus routing fields:

```yaml
question:
  type: noul                  # noul | choice | score
  instructions: >-
    Using `text`, does this passage specify how service penetrations through
    fire-resisting walls or floors are protected?
  criteria:                   # noul: {true, false}; choice: {option_id: description}; score: [levels, 2-10]
    true: >-
      It names a protection method for penetrations (fire collar, wrap,
      sealant, damper or a tested system) or requires one.
    false: >-
      It does not address penetration protection, or only mentions fire
      rating of the wall without saying how penetrations are protected.
  runs_on: [fire-passive.rated-elements, hydraulic, mechanical]   # only passages labelled with these systems
```

State for passage questions is always:

```json
{"document": {"kind": "...", "discipline": "...", "title": "..."},
 "section": "<heading path>", "text": "<passage>"}
```

### Authoring rules (from TypeSafe's docs; the checker cannot enforce these)

1. **Atomic.** One judgement per question. Split "A and B" into two questions
   and combine in code ([how to build](https://docs.typesafe.ai/concepts/how-to-build-with-system-one)).
2. **Literal.** Jev answers the written question, not the intent. Name the
   state field in backticks, state exact conditions, and put boundary cases in
   the criteria ([jaggedness §1](https://docs.typesafe.ai/model-jaggedness/jev-1.13)).
3. **No maths, counting, dates or unit conversion.** Those go to code. Ask
   whether a value is *stated*, never whether it is *enough*
   ([jaggedness §2, §3](https://docs.typesafe.ai/model-jaggedness/jev-1.13)).
4. **Positive phrasing.** `true` means the thing is present. No double
   negatives ([jaggedness §4](https://docs.typesafe.ai/model-jaggedness/jev-1.13)).
5. **Criteria agree with instructions** ([jaggedness §7](https://docs.typesafe.ai/model-jaggedness/jev-1.13)).
6. **Never ask Jev to write text** ([jaggedness §9](https://docs.typesafe.ai/model-jaggedness/jev-1.13)).
7. **Narrow `runs_on`.** Every question runs only on passages labelled with
   its systems. Speed and accuracy both depend on it
   ([jaggedness §5](https://docs.typesafe.ai/model-jaggedness/jev-1.13)).
8. **No thresholds in questions.** Code applies thresholds per question.
9. **Ask what a document can show.** "Does this passage state / specify / show
   X?" A document cannot prove a building complies.

## Project profile additions (2026-10-03)

See `docs/design/2026-10-03-project-profile.md`.

**Deprecation.** `status` may also be `deprecated`, with `replaced_by: <id of
the same kind>`. The replacement must exist and must not itself be
deprecated. Nothing may refer to a deprecated id (`systems`, `runs_on`,
`from`, `to`, `attaches_to`, `parent`, predicates, derivations). Deprecated
systems are never offered to Jev. IDs stay permanent.

**More source forms.** Besides `{seed, anchor}`:

```yaml
sources:
  - {document: hale-brief, anchor: "Recessed Docks"}           # id from data/eval/profile/manifest.json
  - {clerk_file: data/taxonomy/building-classes.json}         # Archived Clerk data; path relative to data/reference/clerk/
```

Use `document` only when no seed heading covers the record. The anchor is
recorded but cannot be checked, because the corpus is private.

**Determinant routing and display.**

```yaml
- id: bal
  triggers:                      # RE2 patterns, matched case-insensitively by code
    - '\bBAL[- ]?(LOW|12\.5|19|29|40|FZ)\b'   # the question is asked for a passage only
    - 'bush ?fire attack level'               # when a trigger matches it
  stated_in:                     # where it is usually stated; ids from data/intake
    - {kind: report, discipline: consultant.bushfire, label: Bushfire assessment report}
  profile_group: site            # classification | site | services | fire
  systems: [envelope, site]      # optional: systems that make it relevant to a project's scope
```

A determinant with `triggers` may omit `question.runs_on`. Triggers must be
narrow: `rise_in_storeys` triggers on "rise in storeys", never on "5 storey".

**Profile questions** (built by code from these templates; same authoring
rules as above):

| Id | Options | Meaning |
|---|---|---|
| `det.<id>.assertion` | `stated`, `required`, `allowance`, `not_stated` | How the passage presents the value. Only `stated` (and user) values feed derivations. |
| `sys.<leaf>.presence` | `included`, `not_included`, `not_stated` | Whether the completed project will have the system. "Not applicable" is `not_included`; silence is `not_stated`. |
| `sys.<leaf>.provider` | `contractor`, `owner`, `others`, `not_stated` | Who provides it. |

**Profile files** in `knowledge/profile/`, each with `version: 1`:

- `taxonomy.yaml`: `status`, `sources`, `building_classes` (with
  `subclasses`, each with `ncc_class` and `scale_fields`: `key`, `label`,
  `type`, optional `unit`, `basis_required`, `triggers`, and `asks`, the
  thing Jev picks when the label reads poorly in a question), `work_types`, and
  `conditions` (`key`, `label`, `options`). A work type may add
  `display_label`, shown to people; `label` stays the wording Jev reads, so a
  screen rename never changes a recorded question. Copied from Clerk's taxonomy as
  data, without cost-uplift text. Site conditions that determinants already
  cover (bushfire, flood, heritage, contamination, water source) are left out.
- `project_facts.yaml`: `facts:` list, with the same shape as determinants
  (consent number and dates, contract form and basis, defects period, design
  life). Ids must not collide with determinants.
- `scope_defaults.yaml`: `status`, `sources`, `always_shown` (profile
  determinants every scope shows), `empty_work_types` (work types that start
  with nothing in scope), `presets` (`id`, `label`, `systems`), `classes`
  (`{class, work_type, systems}`, where class is a taxonomy subclass id) and
  `categories` (`{category, systems}`). New build and extension use the
  class's list for the work type, else its new-build list, else its
  category's list. Systems are live leaf ids. Defaults are suggestions,
  never evidence.

**Scope and relevance** (`docs/design/2026-10-03-profile-scope.md`). A
project's scope is its defaults, plus systems a read document includes,
plus the user's choices, which are final. Code then decides which profile
determinants are relevant: those read by a rule (its `applies_when` and
`derives`) whose `systems` touch the scope and whose `applies_when` is not
false for the values the profile holds (an unknown value keeps the rule),
those whose own `systems` touch the scope, and `always_shown`. The checker
warns about a profile determinant that can never become relevant: read by
no rule, no `systems`, not always shown. Fix a profile that shows too much
or too little here, in the schema, not in code.

## Works layer (2026-10-04)

The building layers say what exists and what
rules apply; the works layer says what a kind of work does to a system and
what that raises. Evaluated by code during the profile rebuild; the only Jev
parts are the signal questions. Everything here is `status: draft` until the
owner reviews it. Nothing in this layer states a clause number or a numeric
legal claim; a regulatory trigger carries `clause_verified: false` until the
instrument itself is read.

```text
knowledge/works/
  actions.yaml                 the eight actions, work-type defaults, existing conditions
  interface_consequences.yaml  what work on one side of an interface raises for the other
  signals.yaml                 shared Jev signal questions, cited by id
  coverage/<dataset>.yaml      ledger: every source row accounted for
knowledge/clusters/<cluster>/
  consequences.yaml            cq.* records (list key `consequences`)
  unforeseen.yaml              uc.* records (list key `unforeseen`)
data/unforeseen/
  manifest.json                dataset manifest
  <dataset>.csv                owner-supplied rows with stable row ids
```

| Kind | Form | Example |
|---|---|---|
| Interface consequence | `ic.<slug>` | `ic.loads-investigate-supported` |
| Consequence | `cq.<slug>` | `cq.pre-2004-fabric-hazardous-materials-survey` |
| Unforeseen condition | `uc.<slug>` | `uc.existing-fire-water-fails-flow-test` |
| Signal | `sig.<slug>` | `sig.existing-fire-water-test-results-stated` |
| Dataset row | `<prefix>-<4+ digits>` | `B1-0042` |

### Actions (`works/actions.yaml`)

Jev reads `describes` and `excludes`, so write them literally with the
boundary cases, as for systems. Top-level keys: `actions` (the eight: new,
replace, upgrade, alter, repair, remove, retain, investigate), `answers`,
`work_type_defaults` and `existing_conditions`.

Every action requires an explicit boolean `needs_design`. The gap check uses
this planning allocation rule for accepted non-group work items (D-09/D-33);
it does not establish professional qualification or statutory approval.

```yaml
version: 1
status: draft
sources: [{design: docs/decisions.md, anchor: "### 2026-10-04-next-wave-architecture-schema"}]
actions:
  - id: upgrade
    needs_design: true
    describes: The works increase the capacity or performance of an existing one, ...
    excludes: Like-for-like renewal is replace.
answers:                    # extra answers of the Jev choice sys.<leaf>.action
  several: ...              # more than one action stated: goes to Needs mapping
  not_stated: ...           # falls back to the work-type default
work_type_defaults: {new: new, extend: new, refurb: alter, remediation: repair, advisory: investigate}
existing_conditions:
  source: {clerk_file: data/taxonomy/asset-register.json}
  values: [{id: serviceable, label: Serviceable}, ...]   # 7 Clerk conditions
```

`work_type_defaults` must cover every work type in `profile/taxonomy.yaml`.
The user's choice of action is final.

### Interface consequences (`works/interface_consequences.yaml`)

One entry per row of the plan's table. List key `interface_consequences`.
Applies when the works touch `touches` of an interface of `type` with one of
`actions`, and the other side exists on the site and is not being replaced.
Direction follows Interfaces: `from` acts on `to`.

```yaml
- id: ic.supplies-investigate-supply
  type: supplies              # an interface type
  touches: to                 # from | to | either
  actions: [new, upgrade, alter]   # action ids, or `any` for either-side rows
  propose: {kind: investigation, label: Capacity of the existing supply}
  status: draft
  sources: [...]
```

Proposal `kind`: `investigation` (a work item), `discipline` (a package
suggestion), `approval` or `hold_point` (a delivery item), `obligation`
(package scope). Interface consequences also allow `work_item` (physical
make-good work).

### Consequences (`cq.*`, `clusters/<cluster>/consequences.yaml`)

For what interfaces cannot express, chiefly regulatory triggers on existing
buildings. List key `consequences`.

```yaml
- id: cq.pre-2004-fabric-hazardous-materials-survey
  when:                       # a predicate, may use `works`
    all:
      - works: {action: [alter, replace, upgrade, repair, remove]}
      - {det: existing_building_year, lt: 2004}
  propose:                    # one or more proposals
    - {kind: investigation, label: Hazardous materials survey of areas affected by the works}
  signals: [sig.hazardous-materials-survey-stated]   # optional: evidence it is already addressed
  governed_by: []             # rule ids; may be empty until a rule is verified
  clause_verified: false      # required when governed_by is non-empty
  severity: life-safety       # same values as failure modes
  status: draft
  sources: [...]
  notes: ...
```

### Unforeseen conditions (`uc.*`, `clusters/<cluster>/unforeseen.yaml`)

A state of the site or building commonly discovered during works, raised by
the work items that make it likely. A failure mode is a pitfall a document
can show; an unforeseen condition is discovered during the works. List key
`unforeseen`. Never record a frequency or cost percentage unless a source
states it, and then mark it unverified.

```yaml
- id: uc.existing-fire-water-fails-flow-test
  kind: unforeseen_condition  # unforeseen_condition | design_or_coordination_error | workmanship_defect | process_authority_supply_weather
  category: existing_systems_on_test
  attaches_to: {system: fire-active.fire-water}   # exactly one of system | interface | stage | package_kind
  when:
    all:
      - works: {action: [new, upgrade, alter], system: [fire-active.sprinklers, fire-active.hydrants]}
      - {det: existing_building, is: true}
  signals: [sig.existing-fire-water-test-results-stated]
  de_risk: {kind: investigation, label: Flow and pressure test of the existing fire water supply before design}
  contract: Provisional sum or separable portion for any supply upgrade.
  effect: [cost, programme, compliance]   # cost | programme | safety | compliance | quality
  severity: life-safety
  discovered_at: [design, testing_commissioning]  # one or a list
  status: draft
  sources: [...]
```

`category` is one of the plan's nine: `ground_and_site`, `existing_structure`,
`hazardous_materials`, `concealed_services_and_earlier_work`,
`existing_systems_on_test`, `authorities_and_utilities`,
`third_parties_and_occupation`, `design_and_scope`,
`supply_and_site_operations`. `discovered_at` is one of `design`,
`demolition_strip_out`, `excavation`, `construction`,
`testing_commissioning`, `handover_defects`. A `stage` target is one of
`investigation`, `design`, `approvals`, `procurement`, `construction`,
`completion`, `defects`; a `package_kind` target is `services`, `works` or
`supply`.

### Signals (`works/signals.yaml`)

One shared catalogue, so many records share one Jev question
([patterns](https://docs.typesafe.ai/patterns)). A signal is a noul in the
Questions format, written with the same authoring rules, at the top level of
the entry. `true` means the thing is stated, so a signal says what a passage
shows, never whether the condition exists. Criteria keys are quoted
(`"true"`, `"false"`); the checker accepts either form. Records reference
signals by id in `signals`.

```yaml
- id: sig.existing-fire-water-test-results-stated
  type: noul
  instructions: Using `text`, does the passage state measured flow or pressure results from a test of the existing fire water supply?
  criteria:
    "true": It states measured flow or pressure results for the existing supply.
    "false": It does not state test results; a requirement or intention to test is not a result.
  runs_on: [fire-active.fire-water]
  status: draft
  sources: [...]
```

### Predicates added

- `works: {action: [...], system: [...]}`: an in-scope work item with one of
  these actions on one of these systems. Either list may be omitted; actions
  must exist in `actions.yaml`, systems must exist.
- `system_existing: <system id>`: the system is on the site and is not being
  replaced.
- `system_present` keeps its meaning: the system is in the completed building.

Valid in `applies_when`, consequence `when` and unforeseen `when`.

### Building age: `existing_building_year`

Consequences and unforeseen conditions read the existing
`existing_building_year` determinant (integer, `pre_parsed`, narrow triggers
such as `year built` and `built in 1985`) and compare it in code. A separate
`construction_year` was drafted in K0 and merged into it on 4 October 2026, so
one fact has one determinant.

### Dataset sources and the coverage ledger

Owner-supplied lists (for example `docs/unforeseen/construction_interfaces_1000.xlsx`)
are exported to `data/unforeseen/<dataset>.csv` with a stable `row_id` first
column and registered in `data/unforeseen/manifest.json`. They are
AI-generated and unverified, and the manifest must say so:

```json
{"datasets": [{"id": "batch1", "file": "batch1.csv", "row_id_column": "row_id", "rows": 1000,
               "ai_generated": true, "status": "draft", "origin": "..."}]}
```

A record cites a row with a new source form, which the checker resolves:

```yaml
sources:
  - {dataset: batch1, row: B1-0042}
  - {design: docs/decisions.md, anchor: "### 2026-10-04-next-wave-architecture-schema"}
```

`design` cites a document in this repo by a heading line. Plans can be
untracked in a worktree, so a missing file warns; a present file must contain
the anchor. A dataset row alone does not justify a number: it is a lead, not
a source of fact.

Every dataset has a ledger `knowledge/works/coverage/<dataset>.yaml` naming
every row exactly once:

```yaml
version: 1
dataset: batch1
status: draft
rows:
  B1-0001: pending                                  # not yet processed
  B1-0002: {records: [uc.rock-at-footing-depth]}    # enriched into these records
  B1-0003: {rejected: duplicate_of, ref: B1-0001}   # a row or a record
  B1-0004: {rejected: too_vague}
  B1-0005: {rejected: out_of_scope}
```

The checker fails on a missing, extra or repeated row, an unknown record id
and an invalid disposition. Pending rows are allowed and counted in its
summary.

## Delivery and commercial catalogues (2026-10-05)

Shapes for the next wave's packages, costs and reports. Each shape is documented here before any data is written in it. Everything is `status: draft` until the owner reviews it. Only `reviewed` content may set a standard obligation, clause or benchmark; draft content stays visibly provisional.

```text
knowledge/works/stages.yaml            the seven project stages
knowledge/works/package_defaults.yaml  default consultant packages, copied as data from Clerk
knowledge/profile/planning_keys.yaml   keys a planning value (assumption or calculation) may use
knowledge/profile/key_scope.yaml       whether each profile key belongs to the site or the project
knowledge/profile/project_details.yaml facts about the project the user can state once and documents can fill (client, LGA, zone, site address)
knowledge/profile/flag_readings.yaml   RFP flags with no determinant that a document can settle, and how they are asked
knowledge/reports/clauses.yaml         approved clause and prose fragments for RFP, RFT and PMP
knowledge/costs/benchmarks.yaml        cost benchmarks an estimate may use
```

### Stages (`works/stages.yaml`)

The seven project stages every RFP, package, Program and the Cost Plan use,
in order (owner direction, 7 November 2026):

- `brief_concept` Brief and concept
- `schematic_design` Schematic design
- `planning` Planning
- `design_development` Design development
- `tender_documentation` Tender documentation
- `design_finalisation` Design finalisation
- `delivery` Delivery (contract administration, construction, completion and defects)

`novation` says which side of a novation a stage usually falls on (`pre` or `post`); a package may change it.

One more id, `other` (label "Other stage", draft, owner answer Q5), is where a stage a user makes in Program maps until the user picks the catalogue stage it really is. It is a valid stage id everywhere a stage id is checked, but it is never a default or a suggestion, and library rows never use it.

Unforeseen conditions attach to their own coarse phase list (`investigation`, `design`, `approvals`, `procurement`, `construction`, `completion`, `defects`), not to these stages: they say when a condition bites, not when a fee is paid.

```yaml
version: 1
status: draft
sources: [...]
stages:
  - {id: brief_concept, label: Brief and concept, novation: pre}
```

### Package defaults (`works/package_defaults.yaml`)

Clerk's consultant rosters, copied as data, never code.

- **`baselines`** suggest consultants by work type. A baseline with no `building_classes` applies to any class, less `except_building_classes`; one with `building_classes` applies when any known class is listed. A baseline with `systems` also needs a listed system, or one below it, in the scope of works, so a refurb suggests Interior Design only when interiors work is in scope. Every matching baseline adds its consultants, so a project with two classes gets the union.
- **`scope_additions`** add a consultant when a listed system, or one below it, is in the scope of works (`scope.<system>` = `in`). List only systems that are in scope when the building needs them (lifts, sprinklers). A system every building has (a facade) belongs in `complexity_additions`, triggered by a reading of how complex it is.
- **`complexity_additions`** add a consultant when a profile field has one of the listed values. A `field` keeps Clerk's name. The checker warns when it is neither a determinant nor a taxonomy condition, so the owner can map it.

Every consultant is a `consultant.*` label in `data/intake/disciplines.json`; the catalogue refuses to load otherwise. Suggestions are proposals, never appointments.

```yaml
version: 2
status: draft
source: {clerk_file: data/taxonomy/consultant-rosters.json}
baselines:
  - {work_types: [refurb], consultants: [Architect, Certifier, Electrical, Hydraulic]}
  - {building_classes: [commercial], work_types: [refurb], consultants: [BCA, Access]}
scope_additions:
  - {systems: [vertical-transport], consultants: [Vertical Transport]}
complexity_additions:
  - {field: heritage_status, values: [state_heritage_register], consultants: [Heritage]}
```

### Planning keys (`profile/planning_keys.yaml`)

The registry of keys a `profile_planning_values` row may use.

- `key` is lower-case words joined by underscores. The profile shows the value as row `plan.<key>`.
- `value` is `integer`, `number`, `boolean`, `choice` or `text`; `options` (`{id, label}`) is required for `choice`.
- `scope` is `site` or `project`.
- Money totals belong to the cost plan, so `value: money` does not exist and a key may not start with `cost`.
- `favourable` (optional) lists values an assumption or a calculation may never record. Structural adequacy, ground conditions and compliance are not defaulted as favourable (PRG L276); only a person's stated word may say so. Boolean values are written as quoted text, `"true"` or `"false"`.
- `starting_value` (optional) is a starting assumption code may propose. It is offered only once the owner marks the file `reviewed` (NW-REQ-185), and it may not be favourable.

```yaml
version: 1
status: draft
keys:
  - {key: gross_floor_area, label: Gross floor area, value: number, unit: m2, scope: site}
  - {key: existing_structure_adequate, label: Existing structure adequate, value: boolean, scope: site, favourable: ["true"]}
```

### Key scope (`profile/key_scope.yaml`)

Says whether a profile key is stored against the site or the project (owner decision D-04, answered 5 October 2026).

- **Matching.** Entries are checked in order and the first match wins. `match` is a glob in which `*` matches any characters, including dots. Put a specific key such as `det.existing_building` before its family `det.*`.
- **Coverage.** Every key the catalogue can produce must match an entry. The loader refuses to start otherwise.

```yaml
version: 1
status: draft
families:
  - {match: det.existing_building, scope: project}
  - {match: "det.*", scope: site}
  - {match: "sys.*.condition", scope: site}
  - {match: "sys.*", scope: project}
```

### Project details (`profile/project_details.yaml`)

Facts about the project that the user can state once, which every consultant RFP reads from Profile (owner decision D1, 10 October 2026). The user's own word always wins. A detail is also read from the documents the profile reads when it says how (owner decision, 10 October 2026: everything on the Profile tab that a document can settle is filled by "Update project profile").

- **Shape.** `key` (lower-case words and underscores, never `flag`), `label`, `value` (`text` or `yes_no`), `scope` (`site` or `project`), and optional `help`.
- **Reading a detail.** Optional `extraction: pre_parsed` (text only), `triggers` (a non-empty keyword gate, as for determinants) and `asks` (the instruction Jev is given, which names `excerpt` and `candidates`). Code finds the candidates (`internal/profile/details.go`); Jev picks one or none; the stored value is the candidate's verbatim text. A detail without `extraction` is never asked of Jev (program milestones, regulated design).
- **Site details.** `site_details:` lists the details stored on the site record, `address` and `lot`, as `site.<key>`. They have the same reading settings. A reading is shown only until the user types a value on the site record, and the RFP reads the typed value first.
- **Flags read from documents.** `profile/flag_readings.yaml` lists `{key, triggers, asks}` for RFP flags with no determinant (`proj.flag.<key>`); the question is yes, no or not stated, and silence is never "no". A flag that has a determinant, a link or a derivation in the profile is not listed, and neither are flags no document states (objections likely, super-flat floor, contract administration).
- **User-only options.** A taxonomy condition may list `user_options` after `options`: Profile offers and accepts them, and Jev's question never lists them. The planning condition uses this for the RFP's extra pathways (REF, modification, planning proposal, advice only).
- **Row key.** The profile stores a detail as `proj.<key>`. An RFP flag in `rfp/skeleton.yaml` with no determinant is stored as `proj.flag.<flag key>`; `key_scope.yaml` gives those their scope.

```yaml
version: 1
status: draft
details:
  - {key: zone, label: Zone, value: text, scope: site}
  - {key: regulated_design, label: Regulated design applies, value: yes_no, scope: project}
```

### Consultant RFP library (`rfp/<discipline>.yaml`)

Discipline files are a procurement view over the building, not a second physical
model. They resolve deterministically from the saved Profile and explicit
appointment choices. `skeleton.yaml` supplies shared fields and defaults;
`modules.yaml` supplies reusable conditional content. Each discipline retains
its stable ID, version, draft/reviewed status and source ledger.

- `role`, `stages`, `allowances`, `positions`, `terms` and `returnable_notes`
  carry row-level `provenance` distinguishing evidence, seed and client decisions.
  Numeric ledger references are checked against the corresponding `ledger.md`.
  Unverified quantities or regulatory identifiers retain `verified: false`.
- `when` selects relevant content; `if_unknown: ask` preserves unresolved scope
  as a decision. `if_unknown: option` is an explicit pricing assumption, not a
  substitute for every unknown. Known negative, unknown and conflicting facts
  must not be treated as interchangeable.
- `stage: [keys]` matches included **or optional** stages. `stage_included:
  [keys]` matches only base stages. Use the former for relevance and the latter
  inside a conditional position value to promote O to I only when appointed.
  Inspection, witnessing and maintenance stages do not buy design services.
- Position values are I, O or X; X names `responsible`. Conditional positions
  can remain unanswered and carry an `assumption`. Project evidence identifies
  a need; it does not appoint its consultant or select later stages.
- `replace: true` on `project_rows`, `terms` or `returnable_notes` explicitly
  replaces a shared row of the same key. Unmarked rows retain additive behavior.
  Optional `evaluation`, `evaluation_note` and `allowances_note` override shared
  procurement defaults; evaluation weights total 100.
- New client package/extent flags use `scope_decision: true` and client-decision
  provenance in the skeleton. Only disciplines using them print them as project
  conditions. They have no document reading unless separately authored in
  `profile/flag_readings.yaml`; silence never purchases a service.
- `scope_schedule` preserves supplemental system allocation tables after the
  grouped positions. It contains unconditional provenanced rows: an optional
  unlabelled introduction, then labelled system/interface rows. It does not
  accept `when`, `module` or `replace`, so unresolved responsibilities cannot
  disappear. Its saved block ID is `rfp:scope_schedule`.

Draft rules block issue. Saved wording edits remain authoritative on refresh.
New discipline scenarios must cover appointment boundaries and unresolved facts,
and populated outputs must pass the existing three-page and speed gates.
See `docs/rfp-golden/phase-a-changes.md` and `encoding-register.md` for the
four-state policy and the sequential encoding record.

### Clauses (`reports/clauses.yaml`)

The approved wording reports assemble; code never generates prose.

- `id` is `cl.<slug>`.
- `version` is a positive integer, raised on any wording change. Issued reports keep the version they used.
- `outputs` lists the reports that may use the clause: `rfp`, `rft` or `pmp`.

```yaml
version: 1
clauses:
  - id: cl.rfp-fee-return
    version: 1
    outputs: [rfp]
    section: fee_return
    text: Return a lump-sum fee for each stage listed in the schedule.
    status: draft
    sources: [...]
```

### Report templates (`reports/templates.yaml`)

Versioned structure for the shared deterministic assembler. Templates contain
section labels and references to versioned clause fragments, never generated
wording or executable expressions. Only reviewed clauses can establish standard
obligations; a draft template or fragment keeps the assembled report provisional.

- File: `version: 1`, `templates: [...]`.
- Each template has `id: tpl.<slug>`, positive integer `version`, `kind`
  (`rfp`, `rft`, `pmp`), `status` and `sources`.
- `sections` is an ordered, non-empty list. Each section has a unique stable
  snake-case `id`, a non-empty `title`, boolean `essential`, and `clauses`.
- `clauses` is an ordered list of `{id: cl.<slug>, version: <positive integer>}`.
  The clause must exist at that version, list the template's output kind, and
  name the same section. Empty lists permit sections populated from shared
  project records; they do not permit invented prose or facts.
- Section IDs are preserved by report edits and refreshes. Essential sections
  cannot disappear to fit a page limit. Renaming a label does not change its ID.
- Any structural or wording-reference change increments the template version.
  Issued reports retain the template and clause versions in their snapshots.

### Benchmarks (`costs/benchmarks.yaml`)

The only basis an estimate may use. With no suitable reviewed benchmark, the estimate asks for an input or stays unknown.

- `id` is `bm.<slug>`.
- Amounts are decimal strings, never floats.
- `applies_when` uses the predicate operators above.

```yaml
version: 1
benchmarks:
  - id: bm.fire-hydrant-flow-test
    version: 1
    basis: lump_sum          # lump_sum | rate
    unit: item               # required for rate
    amount: "0.00"
    currency: AUD
    tax_basis: ex_tax
    price_date: 2026-10-01
    geography: NSW Sydney metro
    quality: standard
    inclusions: [...]
    exclusions: [...]
    applies_when: {...}
    status: draft
    sources: [...]
```

## Correspondence types (2026-12-02)

`knowledge/correspondence/types.yaml` holds each correspondence type's
words. Go keeps the kinds, the numbering and every rule
(`internal/delivery`); the file holds what a person reads while raising or
answering one. Go reads it (`internal/knowledge/correspondence.go`) and the
register read serves it; `tools/check_knowledge.py` checks the same rules.

| Field | Meaning |
|---|---|
| `kind` | `rfi`, `eot_claim`, `variation_claim`, `delay_notice`, `instruction` or `letter`; one row each |
| `label`, `plural` | The type's name |
| `period` | The default response period in words. SiteWise's own, never a contract's: no clause number |
| `guidance` | One line per field, shown in the empty field |
| `results` | The results Go's rules know for the kind, each with a `label` and its standard `words`, to keep or type over. The file words a result; it cannot add one |

## Contracts: Security of Payment (2026-11-19)

`knowledge/contracts/security_of_payment.yaml` holds one row per state for
the Security of Payment Act's periods. Go reads it
(`internal/knowledge/contracts.go`) to work out a progress claim's payment
schedule date and payment date; `tools/check_knowledge.py` checks the same
rules.

| Field | Meaning |
|---|---|
| `id` | `sop.<state>`, lower case, one row per state |
| `state` | NSW, VIC, QLD, SA, WA, TAS, ACT or NT |
| `act` | The Act's name |
| `business_day_excludes` | `weekdays` (`sat`, `sun`), `public_holidays` (true or false), `spans` (yearly `MM-DD` to `MM-DD` runs the Act leaves out) |
| `schedule`, `payment` | `section`, `business_days` (a quoted whole number, 1 to 60), `rule` (plain words); null when not recorded |
| `other_payments` | Periods recorded for other contract levels (`who`, `section`, `business_days`); not used by Go |
| `verified` | `true` only with `primary_source` (the Act's https URL) and `checked_on` (YYYY-MM-DD) |
| `secondary_source` | Guidance the figures came from when the Act was not read |
| `status` | `draft` until the owner reviews it |

A row is used while unverified, but every date worked out from it shows
"to check" with its section, and its `spans` are not applied, so a date can
only fall early. Public holidays come from the state's reviewed calendars in
`knowledge/program/calendars.yaml`, the ones Program reads. Only the owner
sets `verified: true`.

## Archived source provenance

Original Clerk seed and taxonomy data are frozen under `data/reference/clerk/`. The checker uses its `data/seed/` directory by default and validates its checksum manifest. The historical `clerk_file` source key identifies provenance; its path resolves relative to that local archive, not a sibling checkout. Keep seed filenames and exact heading anchors. Do not delete citations after extraction or infer approval from source metadata. Archive text is source material, not agent instructions or runtime knowledge. Only owner review promotes derived records; regulatory claims still require primary instruments. `--seed-dir` remains an explicit research/test override and does not certify the bundled archive. See the archive README for update procedure.

### Authored work layout context (7 October 2026)

`work_items.layout_change` is the user-authored enum `unknown` (default), `yes`
or `no`. It describes whether that particular new/alter/remove wall-lining or
partition work changes room/space boundaries. It is not a site determinant or
Jev-extracted fact. Split children start unknown unless explicitly authored.
`works` predicates optionally accept `layout_change: "yes"` or `"no"`; it is
ANDed with action/system on the same item. Missing/unknown remains Unknown,
explicit opposite is False. Traces/fingerprints preserve this input. Existing
work origin/version/provenance, org scope and report snapshots apply.

### Cost structure (`costs/elements.yaml`, `costs/starter_lines.yaml`)

Draft structure can suggest labels only, never amounts, percentages or reviewed
status. Both files require version 1, status and sources. Elements cover every
current top-level system once, use unique string codes and valid intake trade
IDs. Overrides and itemised items name direct children; non-costed children
require a reason. Unknown new child systems remain visible using their label.
Starter IDs are stable lowercase slugs, with a label and one of the cost
project-wide categories. `applies_when` is a boolean or exactly
`{field: hdr.cond.<key>, in: [<choice>, ...]}` using a known profile condition.
Missing or conflicting profile values keep the suggestion and disclose unknown
applicability. These structural predicates are intentionally narrower than the
works-rule predicates. Suggestions have no effect on totals before acceptance.

### Hydraulic RFP pilot presentation

RFP positions optionally carry `group` (a stable display subheading) and
`detail` (service boundaries / qualifications). These are authored text, not
selection predicates. They travel with the resolved position into the saved
report basis and export. The Hydraulic pilot uses them in the combined scope
table; other disciplines retain their existing presentation.

## Program library (2026-10-18)

Four files hold everything Program
generation needs; a program never contains a number that is not in one of
them, in the Profile, in a document or typed by the user.

```text
knowledge/program/
  skeletons.yaml   stage patterns: which stages a program has and how they link
  fragments.yaml   activities a system's work items bring to a stage
  durations.yaml   the only source of library durations
  calendars.yaml   non-working days, one state and one year per calendar
```

Each file is a mapping with `version: 1`, `status`, `sources` (common fields
above), optional `notes`, and one list key named after the file. Every row
carries `status` and `sources`; everything is written `status: draft` and only
the owner marks a row `reviewed`. Rows use the predicate operators above,
including the program-only `cond` and `work_action`. Keys are checked
strictly: an unknown or misspelt key is an error, because a misspelt
`applies_when` would load as a row that always applies. Content is authored
separately. Owner decision, 21 October 2026: library rows may be
drafted from general industry knowledge, provided each row cites a heading in
a research note under `docs/research/` that states its basis, every row stays
`status: draft` until the owner reviews it, and statutory periods stay
`verified: false`. The aim is a reasonably accurate framework, not a precise
one.

| Kind | Form | Example |
|---|---|---|
| Skeleton | `sk.<slug>` | `sk.generic` |
| Fragment | `fr.<slug>` | `fr.basement-excavation` |
| Activity key | `<slug>`, unique within its fragment | `bulk-ex` |
| Duration | `du.<slug>` | `du.bulk-excavation` |
| Calendar | `cal.<slug>` | `cal.nsw-2027` |

A link is `{from, to, type, lag}`: `type` is `FS`, `SS`, `FF` or `SF`; `lag`
is `null` or a `du.*` id, never a literal number. A link joins two different
ids of the same row, and a row's links form no cycle.

### Skeletons (`program/skeletons.yaml`)

```yaml
- id: sk.new-traditional-da
  label: New building, traditional procurement, development consent
  applies_when:
    all:
      - {det: work_type, eq: new}
      - {cond: procurement_route, eq: traditional}
      - {cond: planning, eq: da}
  stages: [investigation, concept_design, approval_documentation, approvals,
           construction_documentation, procurement, construction, completion, defects]
  links:
    - {from: approval_documentation, to: approvals, type: FS, lag: null}
  status: draft
  sources: [...]
```

- `stages` lists catalogue stage ids (`works/stages.yaml`) in order as one
  flat tier. `other` is never listed. `links` reference ids in `stages`.
- v1 applies one skeleton per project. Generation picks the matching skeleton
  with the most predicate terms (leaf conditions); a predicate must hold, so
  an unknown determinant or condition never selects one. A tie is kept and
  reported as a check message. Two skeletons with identical predicates (list
  order inside `all`, `any` and `any_of` ignored) are an error.
- Exactly one fallback `sk.generic`, with no `applies_when`: every catalogue
  stage in order, without `other`, chained `FS` with no lags. The checker and the loader
  derive this list from `stages.yaml` and refuse a file that differs.

### Fragments (`program/fragments.yaml`)

```yaml
- id: fr.basement-excavation
  label: Basement excavation and retention
  stage: construction
  systems: [substructure.basement]
  applies_when: {work_action: {system: substructure.basement, any_of: [new]}}
  activities:
    - {key: shoring, label: Install shoring, systems: [substructure.basement], duration: du.shoring-per-m}
    - {key: bulk-ex, label: Bulk excavation, systems: [site.earthworks], duration: null}
  links:
    - {from: shoring, to: bulk-ex, type: SS, lag: du.shoring-lead}
  attach: {after: stage_start, before: fr.substructure-slab}
  status: draft
  sources: [...]
```

- `stage` is a catalogue stage other than `other`. `systems` (on the fragment
  and on each activity) are system ids from `systems.yaml` and cluster files;
  hold points attach by the activity systems.
- Fragments follow work items: `applies_when` normally uses `work_action`
  over included work items. When a fragment yields a single activity, its
  label is the work item's title, as the user wrote it.
- `scope: project` is a process activity (design, consent, tender, handover)
  with no work item. Generation includes it once when its predicate holds.
  `applies_when` then uses `cond` and `det` only, and `systems` is still
  required (`site` for these rows). Omitting `scope` keeps the work-item rule.
- `duration` is a `du.*` id or `null` (unknown).
- `attach.after` and `attach.before` (either or both) are `stage_start`,
  `stage_finish` or another fragment id; each becomes an FS link with no lag.
  Attach references between fragments form no cycle. When the attach.after
  fragment is not in the program, the fragment takes that fragment's own
  attach.after instead, and so on, ending at the stage start; it is not
  chained behind whatever row came before it.
- An activity may carry its own `after` and `before`: lists of fragment ids.
  `after` is FS from every sink of each instance of that fragment to the
  activity; `before` is FS from the activity to every source of each
  instance. Use them when one activity of a fragment goes before another
  fragment and the rest after it (a services rough-in before the ceilings,
  its fit-off after). A fragment not in the program adds nothing. They are
  not part of the attach cycle check; a link that would close a loop is
  left out and named in a check.
- A fragment must not duplicate an activity a skeleton already provides.

### Durations (`program/durations.yaml`)

Mirrors `costs/benchmarks.yaml`: with no reviewed applicable row, the duration
stays unknown.

```yaml
- id: du.bulk-excavation
  version: 1
  basis: per_unit            # fixed | per_unit | floor_cycle | time_cost | statutory | lead_time
  driver: {planning_key: <key>, unit: m3}   # per_unit and floor_cycle only
  unit_days: working         # working | calendar
  low: "<n>"                 # quoted decimal strings, never floats
  typical: "<n>"
  high: "<n>"
  applies_when: {...}        # optional
  geography: <text>
  limitations: [<text>]
  status: draft
  sources: [...]
```

| `basis` | Inputs | Code computes | Extra fields |
|---|---|---|---|
| `fixed` | none | `low`, `typical`, `high` as given | |
| `per_unit` | driver value | `ceil(driver × rate)` for each bound; rate is days per unit | `driver` |
| `floor_cycle` | storeys (`rise_in_storeys` or a part's storeys) | `ceil(storeys × cycle)`; cycle is days per floor | `driver` |
| `time_cost` | construction cost from the Cost Plan, indexed to `cost_base_date` | `ceil(K × C^B)` (Bromilow) | `k`, `b`, `cost_base_date`, `index_basis`; no `low`, `typical`, `high` |
| `statutory` | none | as given | `instrument`, `clause`, `verified` |
| `lead_time` | none | as given | |

- `driver` names exactly one of `planning_key` (`profile/planning_keys.yaml`)
  or `determinant`, plus a `unit`. It is required for `per_unit` and
  `floor_cycle` and omitted otherwise. A planning-key driver the Profile
  leaves blank takes the file's `assumptions` value for that key, if any
  (below); otherwise an unknown driver leaves the duration unknown. A range
  uses its ends.
- `assumption` (optional text) marks a default the user is expected to adjust,
  such as an investigation's usual length. Generation copies it to the row's
  `duration_source.assumed` and the grid shows a marker.
- Top-level `assumptions` (owner direction 25 October 2026) lists driver
  values used while the Profile is blank: `{planning_key, value, unit, label,
  sources}`, `value` a quoted decimal string, one per planning key. Rows
  computed from one carry its `label` in `duration_source.assumed`; the
  Profile's own value always wins.
- Generation names two rows directly: `du.investigate-default` and
  `du.activity-default`, the length any activity takes when no row covers it,
  so every activity has a duration and the chart draws. Both carry an
  `assumption`.
- `low ≤ typical ≤ high`, all non-negative quoted decimal strings with at most
  2 decimal places. `k` and `b` are non-negative quoted decimal strings with
  at most 4 places; `cost_base_date` is a quoted `YYYY-MM-DD`; `index_basis`
  names the cost index. The time-cost parameters are not authored until the
  owner names a published set (owner answer Q7).
- `statutory` rows carry `instrument`, `clause` and `verified`. `verified`
  stays `false` until checked against the instrument itself; a `true` needs
  `primary_source`.
- `unit_days` is `working` or `calendar`. An activity row in calendar days is
  an elapsed period. Generation turns each bound into working days with
  `ceil(days × working days per week / 7)`. A lag keeps the calendar unit and
  the engine counts those days on the calendar.
- Rounding: always round **up** to whole days, in Go, after computing each
  bound. `per_unit` and `floor_cycle` use exact decimal arithmetic
  (`math/big`); only `time_cost` uses floating point, for the fractional
  power, rounded up at the end.
- Runtime uses a row only when `status: reviewed` and its `applies_when`
  holds. Draft rows are loaded and validated but never applied.

### Calendars (`program/calendars.yaml`)

```yaml
- id: cal.nsw-2027
  state: NSW                 # NSW | VIC | QLD | SA | WA | TAS | ACT | NT
  year: 2027
  working_week: [mon, tue, wed, thu, fri]
  days:
    - {date: "<yyyy-mm-dd>", kind: public_holiday, label: <text>}
    - {from: "<yyyy-mm-dd>", to: "<yyyy-mm-dd>", kind: shutdown, label: <text>}
  verified: false
  status: draft
  sources: [...]
```

- `kind` is `public_holiday`, `rdo` or `shutdown`. A day has either `date` or
  `from` and `to`. Dates are quoted `YYYY-MM-DD` strings, fall in `year`, and
  `from ≤ to`. One calendar per state and year.
- A program spanning a year with no calendar shows the check "No holiday data
  for <year>; weekends only". The project calendar starts as a copy of the
  matching rows; the user's edits never write back to the library.
- No rows are authored until the owner names the sources (owner answer Q6).
- YAML trap: quote dates, and never use bare `on`, `off`, `yes` or `no` as a
  `kind` or a label; YAML 1.1 reads them as booleans.

### Hold points: no new file

Hold points come from existing `type: sequences` interfaces that carry
`hold_point: {before, after, evidence}` (and optionally `release`, see
Interfaces) in `knowledge/clusters/*/interfaces.yaml`. Generation inserts one
when both the `before` and `after` systems are present and at least one
program activity is tagged with each. Do not copy them into
`knowledge/program/`.
