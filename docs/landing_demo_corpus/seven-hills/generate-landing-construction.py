"""Writes the construction-stage documents of the Seven Hills landing cut.

Run from the repository root:

    python docs/landing_demo_corpus/seven-hills/generate-landing-construction.py

It writes four folders of landing-cut and leaves the others alone:

    5-builder-tenders/     three tenders for the main works and one clarification
    6-trade-quotes/        three plumbing quotes
    7-progress-claims/     the builder's progress claims 1 to 4
    8-variation-papers/    the papers behind variation VO-007

They are what the chat examples on the landing page read
(docs/evidence/2026-12-04-landing-examples-played.md). Everything is
invented: the address, land, firms, people, ABNs, numbers and advice. Each
ABN passes the checksum, because SiteWise takes a progress claim for its
contract by the builder's ABN and keeps no ABN that fails it.
"""

from __future__ import annotations

import shutil
from pathlib import Path

ROOT = Path(__file__).resolve().parent / "landing-cut"
FOLDERS = ["5-builder-tenders", "6-trade-quotes", "7-progress-claims", "8-variation-papers"]

ADDRESS = "14–18 Wianamatta Avenue, Seven Hills NSW 2147"
PROJECT = f"11 townhouses and Torrens subdivision, {ADDRESS}"
CLIENT = "Wianamatta Developments Pty Ltd"


def valid_abn(text: str) -> bool:
    digits = [int(c) for c in text if c.isdigit()]
    if len(digits) != 11 or digits[0] == 0:
        return False
    digits[0] -= 1
    return sum(d * w for d, w in zip(digits, (10, 1, 3, 5, 7, 9, 11, 13, 15, 17, 19))) % 89 == 0


def money(amount: int) -> str:
    return f"${amount:,}"


def cents(amount: float) -> str:
    return f"-${-amount:,.2f}" if amount < 0 else f"${amount:,.2f}"


def write(folder: str, name: str, text: str) -> None:
    path = ROOT / folder / name
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(text.strip() + "\n", encoding="utf-8", newline="\n")


# name, ABN, address, contact, email, phone
FIRMS = {
    "ironbark": ("Ironbark Building Group Pty Ltd", "71 629 418 053", "18 Artisan Circuit, Seven Hills NSW 2147", "Dana Whitlock, Estimating Manager", "tenders@ironbarkbuilding.example.com", "02 9674 4401"),
    "redgum": ("Redgum Constructions Pty Ltd", "84 801 264 719", "Unit 6, 40 Station Road, Seven Hills NSW 2147", "Marcus Bell, Director", "tenders@redgumconstructions.example.com", "02 9838 2206"),
    "calderline": ("Calderline Projects Pty Ltd", "53 956 740 128", "Suite 12, 3 Carlingford Road, Epping NSW 2121", "Yasmin Aziz, Commercial Manager", "estimating@calderlineprojects.example.com", "02 9868 5530"),
    "peel": ("Peel Plumbing Pty Ltd", "11 715 330 482", "Unit 3, 27 Tucks Road, Seven Hills NSW 2147", "Liam Peel, Director", "quotes@peelplumbing.example.com", "02 9624 7718"),
    "coastline": ("Coastline Hydraulics Pty Ltd", "49 640 118 275", "14 Forge Street, Blacktown NSW 2148", "Renee Castillo, Estimator", "estimating@coastlinehydraulics.example.com", "02 9671 3049"),
    "tidewater": ("Tidewater Plumbing Services Pty Ltd", "76 618 204 937", "Unit 9, 2 Holbeche Road, Arndell Park NSW 2148", "Greg Nolan, Contracts Manager", "greg.nolan@tidewaterplumbing.example.com", "02 9831 9902"),
    # The same details as the quantity surveyor's and the architect's own documents in 1-project-folder.
    "measureline": ("Measureline Quantity Surveying Pty Ltd", "24 263 157 819", "Suite 30, 110 George Street, Parramatta NSW 2150", "Balwinder Kaur, Associate", "b.kaur@measureline.example.com", "02 9891 5520"),
    "axis": ("Axis Studio Pty Ltd", "", "Studio 3, 18 Railway Parade, Blacktown NSW 2148", "Mei Chen, Director", "mei.chen@axisstudio.example.com", "02 9831 4470"),
}
for _name, _abn, *_ in FIRMS.values():
    assert _abn == "" or valid_abn(_abn), f"{_name}: ABN {_abn} fails the checksum"


def letterhead(key: str) -> str:
    name, abn, address, contact, email, phone = FIRMS[key]
    lines = [name] + ([f"ABN {abn}"] if abn else []) + [address, f"Contact: {contact}", f"{email} | {phone}"]
    return "\n".join(lines)


def head(title: str, label: str, number: str, date: str) -> str:
    return f"Title: {title}\n{label}: {number}\nDate: {date}\nClient: {CLIENT}\n\n# {title}\n"


# ---------------------------------------------------------------------------
# 5. The builders' tenders
# ---------------------------------------------------------------------------

SCHEDULE = [
    "Preliminaries and site establishment",
    "Demolition and remediation allowance",
    "Earthworks, subdivision and below-ground services",
    "Structure and framing",
    "Roofing and external envelope",
    "Windows and external doors",
    "Internal finishes and fitout",
    "Hydraulic, electrical and mechanical services",
    "External works and landscaping",
    "120 cubic metre on-site detention tank",
]
TANK = SCHEDULE[-1]

# firm: tender number, the sum, the schedule's amounts (None: not priced)
TENDERS = {
    "ironbark": ("IBG-T26-044", 9_340_000, [820_000, 420_000, 1_500_000, 1_620_000, 1_150_000, 500_000, 1_100_000, 1_150_000, 690_000, 390_000]),
    "redgum": ("RG-26031", 9_080_000, [850_000, 450_000, 1_350_000, 1_650_000, 1_200_000, 550_000, 1_150_000, 1_200_000, 680_000, None]),
    "calderline": ("CP-26-118", 9_460_000, [870_000, 430_000, 1_550_000, 1_680_000, 1_180_000, 520_000, 1_130_000, 1_170_000, 570_000, 360_000]),
}
REDGUM_TANK = 420_000


def tender(key: str) -> None:
    name = FIRMS[key][0]
    number, total, amounts = TENDERS[key]
    assert sum(a or 0 for a in amounts) == total, key
    rows = "\n".join(f"| {label} | {money(a) if a is not None else 'Not included'} |" for label, a in zip(SCHEDULE, amounts))
    if amounts[-1] is None:
        tank = f"Excluded: the design, supply, excavation, installation, connection and commissioning of the 120 cubic metre on-site detention tank shown on C-201 and S-202. The tender sum of {money(total)} does not include it."
    else:
        tank = "Included: the complete 120 cubic metre on-site detention tank shown on C-201 and S-202, with its excavation, structure, fittings, connection, testing and commissioning. It is within the tender sum."
    short = name.replace(" Pty Ltd", "")
    write("5-builder-tenders", f"Main works tender - {short}.md", f"""
{head("Tender for the main works", "Tender no", number, "17 April 2026")}
{letterhead(key)}

Project: {PROJECT}

## Tender offer

{name} offers to carry out and complete the whole of the building works described by the tender documents for {money(total)} excluding GST, subject to the qualifications stated in this tender.

## Price schedule

| Trade or work package | Amount (ex GST) |
|---|---|
{rows}
| **Total** | **{money(total)}** |

Total tender sum {money(total)} excluding GST. All amounts exclude GST.

## On-site detention tank

{tank}

## Qualifications and exclusions

- Authority fees and charges
- Latent conditions and contamination beyond the demolition and remediation allowance
- Changes directed by the principal after the tender date

## Contract and program

AS 4000-1997 lump sum, construct only. Mobilisation within 15 business days of site possession. Construction period 58 weeks from site possession, excluding approved extensions of time. This tender is open for 90 days.

{FIRMS[key][3].split(",")[0]}
{FIRMS[key][3].split(", ")[1]}, {name}
""")


def clarification() -> None:
    name = FIRMS["redgum"][0]
    number, total, _ = TENDERS["redgum"]
    write("5-builder-tenders", "Tender clarification - Redgum Constructions.md", f"""
{head("Tender clarification: on-site detention tank", "Ref", number + "-ADD-01", "24 April 2026")}
{letterhead("redgum")}

Project: {PROJECT}
Tender: {number}

## Clarification

In answer to the tender query on the on-site detention tank, {name} confirms that its tender of {money(total)} excluding GST left out the complete 120 cubic metre on-site detention tank.

## Price to add

| Addition | Amount (ex GST) |
|---|---|
| Design coordination, excavation, supply, construction, connection, testing and commissioning of the 120 cubic metre on-site detention tank | {money(REDGUM_TANK)} |
| **Total addition** | **{money(REDGUM_TANK)}** |

With this addition the tender is {money(total + REDGUM_TANK)} excluding GST. Every other qualification in tender {number} stands.

Marcus Bell
Director, {name}
""")


# ---------------------------------------------------------------------------
# 6. Three plumbing quotes
# ---------------------------------------------------------------------------

PLUMBING = ["Sanitary plumbing and drainage, in ground", "Cold and hot water reticulation", "Sanitary fixtures and tapware, supply and install",
            "Heat pump hot water units, 11", "Downpipes and stormwater connections", "Rainwater tanks, pumps and connection, 11"]
QUOTES = {
    "peel": ("PP-Q-2291", "16 November 2026", [118_000, 96_000, 104_000, 46_000, 16_000, None], 380_000),
    "coastline": ("CH-1184", "17 November 2026", [121_000, 99_000, 106_000, 47_000, 15_000, 24_000], 412_000),
    "tidewater": ("TPS-Q-0672", "18 November 2026", [130_000, 108_000, 115_000, 52_000, 18_000, 32_000], 455_000),
}


def quote(key: str) -> None:
    name = FIRMS[key][0]
    number, date, amounts, total = QUOTES[key]
    assert sum(a or 0 for a in amounts) == total, key
    rows = "\n".join(f"| {label} | {money(a)} |" for label, a in zip(PLUMBING, amounts) if a is not None)
    exclusions = ["Excavation in rock", "Authority fees and the water meter"]
    if amounts[-1] is None:
        exclusions.insert(0, "Rainwater tanks, their pumps and connection (11 tanks are shown on H-200); by others")
    short = name.replace(" Pty Ltd", "").replace(" Services", "")
    write("6-trade-quotes", f"Plumbing quote - {short}.md", f"""
{head("Quotation: plumbing and drainage", "Quote no", number, date)}
{letterhead(key)}

Project: {PROJECT}
Drawings priced: H-100 revision B and H-200 revision B.

## Price

| Item | Amount (ex GST) |
|---|---|
{rows}
| **Total** | **{money(total)}** |

Total price {money(total)} excluding GST. All amounts exclude GST.

## Exclusions

{chr(10).join("- " + e for e in exclusions)}

## Terms

Monthly progress claims, payment within 15 business days. This quotation is open for 60 days.

{FIRMS[key][3].split(",")[0]}
{FIRMS[key][3].split(", ")[1]}, {name}
""")


# ---------------------------------------------------------------------------
# 7. The builder's progress claims
# ---------------------------------------------------------------------------

CONTRACT = dict(zip(SCHEDULE, TENDERS["ironbark"][2]))
VO = ("VO-007 Detention tank structural change", 68_500)
RETENTION_RATE = 0.05

# claim: date, then claimed to date on each schedule line that has a claim
CLAIMS = [
    ("PC-01", "31/08/2026", {SCHEDULE[0]: 180_000, SCHEDULE[1]: 250_000, SCHEDULE[2]: 130_000}, 0),
    ("PC-02", "30/09/2026", {SCHEDULE[0]: 270_000, SCHEDULE[1]: 420_000, SCHEDULE[2]: 550_000}, 0),
    ("PC-03", "30/10/2026", {SCHEDULE[0]: 360_000, SCHEDULE[1]: 420_000, SCHEDULE[2]: 1_050_000, TANK: 120_000, SCHEDULE[3]: 290_000, SCHEDULE[7]: 120_000}, 0),
    ("PC-04", "30/11/2026", {SCHEDULE[0]: 450_000, SCHEDULE[1]: 420_000, SCHEDULE[2]: 1_200_000, TANK: 200_000, SCHEDULE[3]: 730_000, SCHEDULE[4]: 160_000, SCHEDULE[7]: 180_000}, VO[1]),
]
NOTES = {
    "PC-04": "Roofing and external envelope: the roof trusses for townhouses 1 to 11, fabricated and delivered. VO-007 is the change to the detention tank's base and walls on S-202 revision C; it is claimed while the superintendent's decision is awaited.",
}


def claims() -> None:
    name, abn, address, _, email, phone = FIRMS["ironbark"]
    before, vo_before, held_before = {}, 0, 0.0
    for number, date, to_date, vo in CLAIMS:
        rows, works, works_before = [], 0, 0
        for label in SCHEDULE:
            now, was = to_date.get(label, 0), before.get(label, 0)
            assert was <= now <= CONTRACT[label], (number, label)
            rows.append(f"| {label} | {cents(CONTRACT[label])} | {cents(now)} | {cents(was)} | {cents(now - was)} |")
            works, works_before = works + now, works_before + was
        value = sum(CONTRACT.values())
        if vo or vo_before:
            rows.append(f"| {VO[0]} | {cents(VO[1])} | {cents(vo)} | {cents(vo_before)} | {cents(vo - vo_before)} |")
            value += VO[1]
        gross, gross_before = works + vo, works_before + vo_before
        held = round(gross * RETENTION_RATE, 2)
        rows.append(f"| Retention | | {cents(-held)} | {cents(-held_before)} | {cents(-(held - held_before))} |")
        net, net_before = gross - held, gross_before - held_before
        rows.append(f"| Total | {cents(value)} | {cents(net)} | {cents(net_before)} | {cents(net - net_before)} |")
        this = net - net_before
        note = f"\n{NOTES[number]}\n" if number in NOTES else ""
        write("7-progress-claims", f"Progress claim {number} - Ironbark Building Group.md", f"""
{name.upper()}
ABN {abn}
{address}
{email} | {phone}

# Progress claim

| Claim no | {number} |
|---|---|
| Date | {date} |
| Reference date | {date} |
| Contract | Main works, {ADDRESS} |
| To | {CLIENT} |
| Superintendent | Ridgeline Project Management Pty Ltd |

| Item | Contract value | Claimed to date | Previous claims | This claim |
|---|---|---|---|---|
{chr(10).join(rows)}

| | |
|---|---|
| Amount this claim | {cents(this)} |
| GST | {cents(this * 0.1)} |
| Total payable | {cents(this * 1.1)} |
{note}
This is a payment claim made under the Building and Construction Industry Security of Payment Act 1999 (NSW).
""")
        before, vo_before, held_before = to_date, vo, held
    # What the landing page's claim example rests on.
    works_4 = sum(CLAIMS[3][2].values()) - sum(CLAIMS[2][2].values())
    assert works_4 == 980_000 and works_4 + VO[1] == 1_048_500


# ---------------------------------------------------------------------------
# 8. The papers behind VO-007
# ---------------------------------------------------------------------------

ADVICE = [("Additional reinforcement to the base and walls", 22_800), ("Thicker base slab: concrete and formwork", 18_700),
          ("Local piled supports and pile caps", 19_500), ("Shop drawings and coordination", 7_500)]


def variation_papers() -> None:
    assert sum(a for _, a in ADVICE) == VO[1]
    rows = "\n".join(f"| {label} | {money(a)} |" for label, a in ADVICE)
    write("8-variation-papers", "Cost advice CA-014.md", f"""
{head("Cost advice: detention tank structural change", "Ref", "CA-014", "23 November 2026")}
{letterhead("measureline")}

Project: {PROJECT}
Change: S-202 revision B to revision C, detention tank base and wall reinforcement.

## Advice

We have measured the change to the on-site detention tank between S-202 revision B and revision C. We recommend a forecast allowance of {money(VO[1])} excluding GST.

| Cost component | Allowance (ex GST) |
|---|---|
{rows}
| **Total** | **{money(VO[1])}** |

## Status

This is the principal's forecast allowance for the revised design. It is not an approved variation. It should not be counted twice if the contractor's priced variation is later approved.

Balwinder Kaur
Associate, Measureline Quantity Surveying Pty Ltd
""")
    write("8-variation-papers", "Program note PN-006.md", f"""
{head("Program note: detention tank structural redesign", "Ref", "PN-006", "24 November 2026")}
{letterhead("axis")}

Project: {PROJECT}
Change: S-202 revision B to revision C, detention tank base and wall reinforcement.

## Effect on the program

The structural redesign of the on-site detention tank needs one new activity of 10 calendar days, "Coordinate and approve the detention tank structural revision", before construction of the tank can start.

With that activity added, the forecast date for practical completion moves from 13 September 2027 to 23 September 2027.

## Status

This note is a forecast only. It does not grant an extension of time. The date for practical completion under the contract stays 13 September 2027 unless an extension of time is granted.

Mei Chen
Director, Axis Studio Pty Ltd
""")
    write("8-variation-papers", "Variation request VO-007.md", f"""
{head("Variation request: detention tank structural change", "Ref", "VO-007", "25 November 2026")}
{letterhead("ironbark")}

Project: {PROJECT}
Contract: main works, AS 4000-1997.

## Request

Ironbark Building Group Pty Ltd requests a variation for the change to the on-site detention tank on S-202 revision C: more reinforcement, a thicker base slab, local piled supports and new shop drawings.

Amount claimed: {money(VO[1])} excluding GST.
Time claimed: 10 calendar days.

## Status

The variation is not approved. It is submitted for the superintendent's decision.

Dana Whitlock
Estimating Manager, Ironbark Building Group Pty Ltd
""")


def main() -> None:
    for folder in FOLDERS:
        shutil.rmtree(ROOT / folder, ignore_errors=True)
    for key in TENDERS:
        tender(key)
    clarification()
    for key in QUOTES:
        quote(key)
    claims()
    variation_papers()
    for folder in FOLDERS:
        print(folder, len(list((ROOT / folder).iterdir())))


if __name__ == "__main__":
    main()
