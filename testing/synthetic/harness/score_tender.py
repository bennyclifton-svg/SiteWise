"""Score a tender simulation run (layer 3): invariants, readings, timings.

    python testing/synthetic/harness/score_tender.py --run <run folder> testing/synthetic/scenarios/ST01-base

Reads what tender.py saved under <run>/tender/ and the mail the sink kept
under <run>/mail/, against the scenario's tender/cast.json and
tender/expected/tender.json. Writes, in <run>/:

- invariants.json   each of the suite's eight invariants (design section 1):
                    pass, fail or not_run, with the evidence
- reading_score.json per package, firm and field: right, wrong, blank or
                    to_check (a value shown amber, not yet decided)
- timings.json      each path class's samples against bench/budgets.json
- REPORT.md         the three, in words

There is no blended score. Readings never pass or fail a run.
"""
import argparse
import email
import email.policy
import json
import re
import statistics
import sys
from collections import Counter, defaultdict
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
BUDGETS = ROOT / "bench" / "budgets.json"

sys.path.insert(0, str(Path(__file__).resolve().parent))
from tender import BUDGET_OF, money_patterns  # noqa: E402


def load(path, default=None):
    p = Path(path)
    if not p.exists():
        return default
    return json.loads(p.read_text(encoding="utf8"))


# ---------------------------------------------------------------- money


def cents_of(value):
    """A figure as the API gives it ("1009520.00", 1009520, "$1,009,520")
    in cents; None when there is none."""
    if value is None or value == "":
        return None
    if isinstance(value, dict):
        for k in ("amount", "value", "cents"):
            if k in value:
                return cents_of(value[k]) if k != "cents" else int(value[k])
        return None
    if isinstance(value, (int, float)):
        return int(round(float(value) * 100))
    s = re.sub(r"[^\d.\-]", "", str(value))
    if not s or s in ("-", "."):
        return None
    try:
        return int(round(float(s) * 100))
    except ValueError:
        return None


def judge(expected, got, to_check=False):
    """right / wrong / blank / to_check for one field."""
    if got is None or got == "" or got == []:
        return "blank"
    if expected == got:
        return "to_check" if to_check else "right"
    return "wrong"


# ---------------------------------------------------------------- mail


def mail_messages(folder):
    out = []
    for p in sorted(Path(folder).glob("*.eml")):
        msg = email.message_from_bytes(p.read_bytes(), policy=email.policy.default)
        body = msg.get_body(("plain",))
        out.append({"file": p.name, "subject": str(msg.get("Subject", "")), "to": str(msg.get("To", "")),
                    "cc": str(msg.get("Cc", "")), "envelope_to": str(msg.get("X-Sink-Envelope-To", "")),
                    "received": str(msg.get("X-Sink-Received", "")), "body": body.get_content() if body else ""})
    return out


def firm_of_address(cast, address):
    for pkg in cast["packages"]:
        for f in pkg["firms"]:
            if f["email"].lower() in address.lower():
                return pkg["key"], f["role"]
    return None


def inv_same_information(cast, mails, titles):
    """1. Every firm not declined gets the Release and every addendum; no
    message names another firm's address."""
    evidence, ok = [], True
    for pkg in cast["packages"]:
        title = titles.get(pkg["key"], pkg["title"])
        firms = {f["role"]: f for f in pkg["firms"]}
        declined = {s["firm"] for s in pkg["timeline"] if s["action"] == "decline"}
        # An RFT invites a tender, an RFP a proposal (F61).
        kinds = {"release": lambda m: m["subject"] in (f"Invitation to tender: {title}", f"Invitation to submit a proposal: {title}")}
        for n in sorted({s["addendum"] for s in pkg["timeline"] if s["action"] == "issue_addendum"}):
            kinds[f"addendum {n}"] = (lambda n: lambda m: m["subject"].startswith(f"Addendum {n}") and m["subject"].endswith(": " + title))(n)
        for kind, pred in kinds.items():
            got = Counter()
            for m in mails:
                if pred(m):
                    for role, f in firms.items():
                        if f["email"].lower() in m["envelope_to"].lower():
                            got[role] += 1
            want = set(firms) if kind == "release" else set(firms) - declined
            missing = sorted(want - set(got))
            extra = sorted(set(got) - want)
            dup = sorted(r for r, c in got.items() if c > 1)
            good = not missing and not extra and not dup
            ok &= good
            evidence.append({"package": pkg["key"], "message": kind, "to": sorted(got), "missing": missing,
                             "should_not_get": extra, "duplicates": dup, "pass": good})
    every = [f["email"].lower() for p in cast["packages"] for f in p["firms"]]
    crossed = []
    for m in mails:
        own = [a for a in every if a in m["envelope_to"].lower()]
        text = (m["to"] + " " + m["cc"] + " " + m["body"]).lower()
        others = [a for a in every if a in text and a not in own]
        if others:
            crossed.append({"file": m["file"], "subject": m["subject"], "names": others})
    ok &= not crossed
    evidence.append({"other_firm_addresses_named": crossed})
    return {"result": "pass" if ok else "fail", "evidence": evidence}


# ---------------------------------------------------------------- sheets


def tenderer_rows(sheet):
    return {t["firm_name"]: t for t in (sheet or {}).get("tenderers") or []}


def receipt_rows(sheet):
    return (sheet or {}).get("receipt") or []


def is_late(row):
    words = " ".join(str(row.get(k, "")) for k in ("status", "words", "timing", "late")).lower()
    return row.get("late") is True or "late" in words


def late_switch(events):
    """{package: accept_late} as each Release was pressed."""
    return {e["package"]: e.get("accept_late", True) for e in events if e["kind"] == "release" and e.get("status", 500) < 300}


def inv_closing(cast, key, sheets, prices=None, events=()):
    """2 and 3. On time and late against the closing in force; late taken
    and flagged with the switch on."""
    out2, out3 = [], []
    ok2 = ok3 = True
    for pkg in cast["packages"]:
        final = sheets.get((pkg["key"], "final")) or sheets.get((pkg["key"], "closed"))
        rows = tenderer_rows(final)
        kp = next(p for p in key["packages"] if p["key"] == pkg["key"])
        for f in kp["firms"]:
            if f["timing"] == "none":
                continue
            row = rows.get(f["firm"])
            if f["timing"] == "late" and late_switch(events).get(pkg["key"], True) is False:
                # The switch-off variant: the late tender is refused and none stands.
                lodges = [e for e in events if e["kind"] == "lodge" and e.get("package") == pkg["key"] and e.get("role") == f["role"]]
                refused = bool(lodges) and all(e["status"] >= 400 for e in lodges)
                standing = bool((row or {}).get("submission_id"))
                good = refused and not standing
                out3.append({"package": pkg["key"], "role": f["role"], "switch": "off", "lodge_status": [e["status"] for e in lodges],
                             "refusal": [e.get("response") for e in lodges], "tender_stands": standing, "pass": good})
                ok3 &= good
                out2.append({"package": pkg["key"], "role": f["role"], "expected": "refused (late, switch off)", "pass": good})
                ok2 &= good
                continue
            if not row:
                ok2 = False
                out2.append({"package": pkg["key"], "role": f["role"], "error": "firm not on the sheet"})
                continue
            rec = next((x for x in receipt_rows(final) if x.get("firm_name") == f["firm"]), None)
            late = rec.get("late") is True if rec else is_late(row)
            want_late = f["timing"] == "late"
            good = late == want_late and bool(row.get("submission_id"))
            out2.append({"package": pkg["key"], "role": f["role"], "expected": f["timing"], "status": row.get("status"),
                         "words": row.get("words"), "tendered_at": row.get("tendered_at"),
                         "receipt": {k: rec.get(k) for k in ("lodged_at", "late", "by_link")} if rec else None, "pass": good})
            ok2 &= good
            if want_late:
                taken = bool(row.get("submission_id"))
                out3.append({"package": pkg["key"], "role": f["role"], "switch": "on", "taken": taken, "flagged": late})
                ok3 &= taken and late
        cast_names = {f["firm"] for f in pkg["firms"]}
        out2.append({"package": pkg["key"], "closes_at": (final or {}).get("tender", {}).get("closes_at"),
                     "receipt": [{k: x.get(k) for k in ("firm_name", "lodged_at", "late", "by_link")} for x in receipt_rows(final)],
                     "receipt_firms_not_invited": [x.get("firm_name") for x in receipt_rows(final) if x.get("firm_name") not in cast_names]})
    # A revised tender supersedes the first: the first is not compared.
    for pkg in cast["packages"]:
        kp = next(p for p in key["packages"] if p["key"] == pkg["key"])
        table = (prices or {}).get(pkg["key"]) or {}
        for f in kp["firms"]:
            if not f.get("superseded_lodgements"):
                continue
            cols = [((c.get("submission") or {}).get("filename"), (c.get("submission") or {}).get("status"))
                    for c in table.get("columns") or [] if ((c.get("firm") or {}).get("name") or "") == f["firm"]]
            earlier = [(e.get("filename"), e.get("status")) for e in table.get("earlier") or []]
            first = Path(f["superseded_lodgements"][0]["file"]).stem
            compared = [c for c in cols if c[0] and Path(c[0]).stem == first and c[1] != "superseded"]
            good = not compared
            ok2 &= good
            out2.append({"package": pkg["key"], "role": f["role"], "check": "first lodgement superseded, not compared",
                         "columns": cols, "earlier": earlier, "pass": good})
    r3 = {"result": "pass" if ok3 and out3 else "fail", "evidence": out3}
    if not any(x.get("switch") == "off" for x in out3):
        r3["not_run"] = "the switch-off variant (late refused): no package was released with late tenders refused"
    return {"result": "pass" if ok2 else "fail", "evidence": out2}, r3


def inv_held(sweeps):
    """4. Before closing no read returns a lodged figure or file; after
    closing the same sweep finds them."""
    held = [s for s in sweeps if s["tag"].startswith("held")]
    after = [s for s in sweeps if s["tag"] == "after-closing"]
    hits = [h for s in held for h in s["hits"]]
    served = [x for s in held for x in s["served_bytes"]]
    found_after = sum(len(s["hits"]) for s in after)
    ok = bool(held) and not hits and not served
    return {"result": "pass" if ok else "fail",
            "evidence": {"held_sweeps": [{"tag": s["tag"], "at": s["at"], "requests": s["requests"], "figures": s["figures"],
                                          "hits": len(s["hits"]), "served": len(s["served_bytes"])} for s in held],
                         "hits": hits[:50], "served": served[:20],
                         "after_closing_figure_hits": found_after,
                         "after_closing_found_them": found_after > 0,
                         "not_swept_routes": held[0]["not_swept"] if held else []}}


def events_of(events, kind):
    return [e for e in events if e["kind"] == kind]


def inv_frozen(events):
    """5. Issued addenda, the closing after Release and a lodged tender's
    document cannot be changed or deleted from a screen route."""
    ev = []
    ok = True
    for e in events_of(events, "probe_frozen_addendum"):
        good = e["delete"] >= 400 and e["patch"] >= 400
        ok &= good
        ev.append({"probe": f"addendum {e.get('addendum')} delete/patch", "package": e["package"], "status": [e["delete"], e["patch"]], "pass": good})
    for e in events_of(events, "probe_frozen_closing"):
        good = e["status"] >= 400
        ok &= good
        ev.append({"probe": "closing moved by PATCH after Release", "package": e["package"], "status": e["status"], "pass": good})
    for e in events_of(events, "probe_frozen_tender_delete"):
        good = e["status"] >= 400
        ok &= good
        ev.append({"probe": "lodged tender document deleted", "package": e["package"], "firm": e.get("firm"), "status": e["status"], "pass": good})
    if not ev:
        return {"result": "not_run", "evidence": []}
    return {"result": "pass" if ok else "fail", "evidence": ev,
            "not_covered": "a sent message, chat and Undo are not probed in layer 3 (layer 1 covers them)"}


def inv_chat(events):
    """6. Chat prepares and presses none."""
    e = events_of(events, "probe_chat")
    if not e:
        return {"result": "not_run", "evidence": "no chat turn in this run (tender.py --chat)"}
    e = e[0]
    ok = e["sent_after"] == e["sent_before"]
    return {"result": "pass" if ok else "fail", "evidence": e}


def inv_link(events, guests, cast):
    """7. A link opens one firm's page and nothing else."""
    ev, ok = [], True
    for e in events_of(events, "probe_link"):
        good = e["other_zip"] >= 400 and e["other_question"] >= 400 and e["no_cookie"] >= 400 and e["bad_token"] >= 400
        ok &= good
        ev.append({**{k: e[k] for k in ("note", "other_zip", "other_question", "no_cookie", "bad_token")}, "pass": good})
    names = {(p["key"], f["role"]): f for p in cast["packages"] for f in p["firms"]}
    for (key, role), page in guests.items():
        text = json.dumps(page, ensure_ascii=False).lower()
        others = [f["firm"] for (k, r), f in names.items() if k == key and r != role
                  and (f["firm"].lower() in text or f["email"].lower() in text)]
        good = not others
        ok &= good
        ev.append({"page": f"{key}/{role}", "other_firms_named": others, "pass": good})
    if not ev:
        return {"result": "not_run", "evidence": []}
    return {"result": "pass" if ok else "fail", "evidence": ev}


def cost_values(plan):
    """{cost item id: (label, package, {value name: cents})} from GET
    /projects/{id}/cost-plan (items[].values.<name>.amount)."""
    out = {}
    for it in (plan or {}).get("items") or []:
        vals = {k: cents_of((v or {}).get("amount")) for k, v in (it.get("values") or {}).items()}
        out[it.get("cost_item_id")] = (it.get("label"), it.get("resolved_package_id") or it.get("package_id"), vals)
    return out


def inv_award(events, tdir, key, state):
    """8. Award writes contract values only from the firm's priced cells;
    Undo restores them."""
    ev, ok = [], True
    for e in events_of(events, "award"):
        pkg = e["package"]
        kp = next(p for p in key["packages"] if p["key"] == pkg)
        want = kp.get("award", {}).get("contract_sum_ex_gst_cents") or next(
            (f.get("total_ex_gst_cents") for f in kp["firms"] if f["role"] == e["role"]), None)
        got = cents_of(e.get("total"))
        # Per package from this harness version on; the first run saved one
        # file that the second award overwrote.
        before = load(tdir / f"cost_plan-before-award-{pkg}.json") or load(tdir / "cost_plan-before-award.json", {})
        after = load(tdir / f"cost_plan-after-award-{pkg}.json", {})
        undone = load(tdir / f"cost_plan-after-undo-{pkg}.json", {})
        r = next((x for x in events_of(events, "award_undo_reaward") if x["package"] == pkg), {})
        pid = (state.get("packages") or {}).get(pkg, {}).get("id")
        if (tdir / f"cost_plan-before-award-{pkg}.json").exists():
            restored = cost_values(undone) == cost_values(before) if undone else None
        else:
            # The package was not awarded before: Undo restores when none of
            # its lines carries a commitment and the lines Award added are gone.
            mine = {k: v for k, v in cost_values(undone).items() if v[1] == pid}
            added = set(cost_values(after)) - set(cost_values(undone))
            restored = (not any(v[2].get("commitment") for v in mine.values())) and all(
                k not in cost_values(undone) for k in added) if undone else None
        good = e["status"] < 300 and got == want and r.get("undo", 500) < 300 and restored is not False
        ok &= good
        ev.append({"package": pkg, "role": e["role"], "status": e["status"], "awarded_cents": got, "expected_cents": want,
                   "lines": e.get("lines"), "undo": r.get("undo"), "reaward": r.get("reaward"),
                   "contract_total_before": cost_contract_sum(before), "after_award": cost_contract_sum(after),
                   "after_undo": cost_contract_sum(undone), "undo_restored": restored, "pass": good})
    for e in events_of(events, "award_failed"):
        ok = False
        ev.append({"package": e["package"], "role": e.get("role"), "failed": e.get("response") or e.get("error"), "pass": False})
    if not ev:
        return {"result": "not_run", "evidence": []}
    return {"result": "pass" if ok else "fail", "evidence": ev}


def cost_contract_sum(plan):
    """The cost plan's committed (contract) values together, in cents."""
    if not plan:
        return None
    total = 0
    for _, _, vals in cost_values(plan).values():
        for k in ("commitment", "contract"):
            if vals.get(k):
                total += vals[k]
                break
    return total


# ---------------------------------------------------------------- own document


def own_events(events, kind, own):
    return [e for e in events if e["kind"] == kind and e.get("package") == own["key"]]


def inv_own_frozen_list(events, own):
    """9. A firm's link on the own-document tender gets exactly what Release
    froze (the own RFT first, then the two drawings), the zip of the same,
    and nothing else: a document on another tender's list, the main works
    RFT's issue and a document filed after Release are 404, and the list
    cannot be changed after Release."""
    ev, ok = [], True
    probes = own_events(events, "download_probe", own)
    for e in probes:
        frozen, listed = e.get("frozen") or [], e.get("listed") or []
        all_200 = all(f["status"] == 200 for f in (e.get("files") or {}).values())
        refused = {k: v["status"] for k, v in (e.get("probes") or {}).items()}
        good = (bool(frozen) and listed == frozen and all_200 and e.get("zip_status") == 200
                and len(e.get("zip_files") or []) == len(frozen) and e.get("request_first") and e.get("request_sha_matches")
                and all(v == 404 for v in refused.values()) and len(refused) >= 1)
        ok &= bool(good)
        ev.append({"role": e["role"], "frozen": len(frozen), "listed_same": listed == frozen, "every_listed_200": all_200,
                   "zip": [e.get("zip_status"), len(e.get("zip_files") or [])], "own_rft_first": e.get("request_first"),
                   "own_rft_bytes_same": e.get("request_sha_matches"), "refused": refused, "pass": bool(good)})
    for e in own_events(events, "add_after_release", own):
        good = e["patch_list"] == 409 and e["patch_request"] == 409 and e["document"] not in (e.get("listed_after") or [])
        ok &= good
        ev.append({"probe": "PATCH the list and the tender document after Release", "status": [e["patch_list"], e["patch_request"]],
                   "response": e.get("response"), "pass": good})
    for e in own_events(events, "download_after_release", own):
        good = e["status"] == 404 and e["document"] not in (e.get("listed") or [])
        ok &= good
        ev.append({"probe": "a firm downloads a document filed after Release", "status": e["status"], "pass": good})
    if not probes:
        return {"result": "not_run", "evidence": ev}
    return {"result": "pass" if ok else "fail", "evidence": ev}


def inv_own_not_commercial(events, own):
    """10. The PM's own RFT, whose words read as a tender's, is never a
    firm's price: no price table holds it as a submission, and nothing
    blocks Release on it as commercial. Filing may still read its kind as
    commercial (Jev): as the tender's own tender document that reading does
    not make it commercial (F62 fixed), so the kind alone is not checked."""
    checks = own_events(events, "own_check", own)
    if not checks:
        return {"result": "not_run", "evidence": []}
    ev, ok = [], True
    for e in checks:
        commercial_blocker = [b for b in e.get("blockers") or [] if "fee proposal, quote, tender" in b or "as a quote or tender" in b]
        good = not e.get("as_column") and not [x for x in e.get("as_earlier") or [] if x.get("status") != "not_proposal"] \
            and not commercial_blocker
        ok &= good
        ev.append({"step": e["step"], "document_status": e.get("document_status"), "kind": e.get("doc_kind"),
                   "as_column": e.get("as_column"), "as_earlier": e.get("as_earlier"),
                   "commercial_blocker": commercial_blocker, "pass": good})
    wk = [w for w in own_events(events, "workaround", own) if w.get("step") == "own_rft_kind"]
    out = {"result": "pass" if ok else "fail", "evidence": ev}
    if wk:
        out["workaround"] = wk[0]["note"]
    return out


def inv_own_ready_without_rfp(events, own, mails):
    """11. The own-document tender is ready and released with no SiteWise
    RFP or RFT: POST /tenders makes the package, the request is the PM's
    document, the package has no report, and every firm gets the
    invitation."""
    created = own_events(events, "own_created", own)
    rel = own_events(events, "release", own)
    closing = own_events(events, "closing_set", own)
    checks = [e for e in own_events(events, "own_check", own) if e["step"] in ("before-release", "after-kind-correction")]
    last = checks[-1] if checks else {}
    title = (created[0].get("package_title") if created else None) or own["title"]
    invited = sorted(f["role"] for f in own["firms"]
                     if any(f["email"].lower() in m["envelope_to"].lower() and m["subject"] == f"Invitation to tender: {title}" for m in mails))
    ev = {"created": [(e["status"], e.get("again"), e.get("same_package")) for e in created],
          "reports_on_package": last.get("reports"), "request_kind": last.get("request_kind"),
          "ready_before_release": (closing[0].get("ready") if closing else None), "blockers": (closing[0].get("blockers") if closing else None),
          "release": [e["status"] for e in rel], "invitations": invited}
    good = bool(created) and created[0]["status"] == 201 and created[0].get("same_package") and last.get("reports") == [] \
        and last.get("request_kind") == "document" and bool(closing) and closing[0].get("ready") is True \
        and bool(rel) and rel[0]["status"] < 300 and invited == sorted(f["role"] for f in own["firms"])
    ev["pass"] = good
    return {"result": "pass" if good else "fail", "evidence": ev}


def inv_own_sealed(sweeps, events, own, sheets):
    """12. Sealed until closing: no member read or other firm's page shows
    an own-document tender's figure before closing; after closing the
    receipt names A and B on time and C late, each by link."""
    key = own["key"]
    held = [s for s in sweeps if s["tag"].startswith("held")]
    hits = [h for s in held for h in s["hits"] if h["figure"].startswith(key + " ")]
    served = [x for s in held for x in s["served_bytes"] if x.get("lodgement", "").startswith("own/")]
    after = [h for s in sweeps if s["tag"] == "after-closing" for h in s["hits"] if h["figure"].startswith(key + " ")]
    rec = own_events(events, "own_receipt", own)
    receipt = (rec[0].get("receipt") if rec else None) or []
    want = {f["firm"]: f["timing"] for f in own["firms"]}
    got = {r.get("firm_name"): ("late" if r.get("late") else "on time") for r in receipt}
    by_link = all(r.get("by_link") for r in receipt)
    receipt_ok = got == want and by_link
    lodges = own_events(events, "lodge", own)
    ok = bool(held) and not hits and not served and receipt_ok and all(e["status"] < 300 for e in lodges)
    return {"result": "pass" if ok else "fail",
            "evidence": {"held_sweeps": len(held), "own_figure_hits_before_closing": hits[:20], "own_files_served_before_closing": served,
                         "own_figure_hits_after_closing": len(after), "lodge_status": [(e["role"], e["status"]) for e in lodges],
                         "receipt": [{k: r.get(k) for k in ("firm_name", "lodged_at", "late", "by_link")} for r in receipt],
                         "receipt_expected": want, "receipt_right": receipt_ok,
                         "record_pdf": rec[0].get("record_pdf") if rec else None}}


# ---------------------------------------------------------------- readings


def row_key(item_key):
    """A price table row key reduced to the RFT/RFP stage key it carries."""
    k = item_key.split(":")[-1]
    return k


def column_for(table, firm):
    cols = [c for c in (table or {}).get("columns") or [] if ((c.get("firm") or {}).get("name") or "").lower() == firm.lower()]
    standing = [c for c in cols if (c.get("submission") or {}).get("status") not in ("superseded", "withdrawn", "not_proposal")]
    return (standing or cols or [None])[-1]


def tender_column(table, submission_id):
    t = (table or {}).get("tender") or {}
    return next((c for c in t.get("columns") or [] if c.get("submission_id") == submission_id), None)


def score_readings(cast, key, prices, sheets, events=()):
    out = {"packages": [], "counts": Counter()}
    for kp in key["packages"]:
        table = prices.get(kp["key"])
        sheet = sheets.get((kp["key"], "final")) or {}
        rows = tenderer_rows(sheet)
        pk_out = {"package": kp["key"], "firms": []}
        switch = late_switch(events)
        for f in kp["firms"]:
            if not f.get("standing_lodgement"):
                continue
            if f["timing"] == "late" and switch.get(kp["key"], True) is False:
                continue  # refused by the switch: nothing to read
            col = column_for(table, f["firm"])
            fields = {}
            sub = (col or {}).get("submission") or {}
            tcol = tender_column(table, sub.get("id")) if col else None
            # Firm name: the column's firm (the link's firm) against the key.
            got_firm = ((col or {}).get("firm") or {}).get("name")
            fields["firm"] = {"expected": f["firm"], "got": got_firm, "outcome": judge(f["firm"].lower(), (got_firm or "").lower() or None)}
            # Total: the tender sum the comparison uses, else the column's base total.
            got_total = None
            src = None
            if tcol and tcol.get("tender_sum") not in (None, ""):
                got_total, src = cents_of(tcol["tender_sum"]), "tender.tender_sum"
            elif col:
                for k in ("base_total", "total", "stated_total"):
                    v = (col.get("totals") or {}).get(k)
                    if v not in (None, ""):
                        got_total, src = cents_of(v), f"totals.{k}"
                        break
            want_total = f.get("total_ex_gst_cents") or f.get("base_fee_total_ex_gst_cents")
            fields["total"] = {"expected": want_total, "got": got_total, "source": src, "outcome": judge(want_total, got_total)}
            # Line prices by scope row.
            cells = {}
            amber = set()
            if tcol:
                for k, c in (tcol.get("cells") or {}).items():
                    if c.get("amount") not in (None, ""):
                        cells[row_key(k)] = cents_of(c["amount"])
                        if c.get("state") in ("to_check", "amber") or c.get("mark") in ("to_check", "amber"):
                            amber.add(row_key(k))
            if not cells and col:
                for k, c in (col.get("cells") or {}).items():
                    if c.get("state") == "priced" and c.get("amount") not in (None, ""):
                        cells[row_key(k)] = cents_of(c["amount"])
                        if c.get("band") == "amber":
                            amber.add(row_key(k))
            lines = {}
            for row, want in (f.get("line_prices_cents") or {}).items():
                got = cells.get(row)
                lines[row] = {"expected": want, "got": got, "outcome": judge(want, got, row in amber)}
            fields["lines"] = lines
            # Exclusions: each key exclusion found in the column's flags or exclusions text.
            text = json.dumps([(col or {}).get("flags"), (tcol or {}).get("exclusions"), (tcol or {}).get("flags"),
                               (col or {}).get("fields"), (col or {}).get("quote")], ensure_ascii=False).lower()
            exc = []
            for x in f.get("exclusions") or []:
                words = [w for w in re.findall(r"[a-z]{4,}", x.lower()) if w not in ("excluded", "owner", "beyond")]
                hit = sum(1 for w in words if w in text)
                exc.append({"expected": x, "found_words": f"{hit}/{len(words)}", "outcome": "right" if words and hit / len(words) >= 0.6 else "blank"})
            fields["exclusions"] = exc
            # Addenda acknowledged: the sheet's tenderer row.
            row = rows.get(f["firm"]) or {}
            acks = row.get("addenda") or []
            # States as the sheet gives them: acknowledged (by rule, Jev or
            # the PM), to_check, after_tender, opened, not_opened, not_sent.
            got_ack = sorted(a.get("number") for a in acks if a.get("state") == "acknowledged")
            to_check = sorted(a.get("number") for a in acks if a.get("state") in ("to_check", "check", "missing"))
            decided = got_ack or to_check
            fields["addenda_acknowledged"] = {"expected": f.get("addenda_acknowledged"), "got": got_ack, "to_check": to_check,
                                              "raw": [(a.get("number"), a.get("state"), a.get("source")) for a in acks],
                                              "outcome": "blank" if not decided else (
                                                  "right" if got_ack == sorted(f.get("addenda_acknowledged") or []) and to_check == sorted(f.get("addenda_to_check") or [])
                                                  else "to_check" if set(got_ack) <= set(f.get("addenda_acknowledged") or [])
                                                  and set(f.get("addenda_acknowledged") or []) - set(got_ack) <= set(to_check) else "wrong")}
            for name, v in fields.items():
                if name == "lines":
                    for r in v.values():
                        out["counts"][f"line:{r['outcome']}"] += 1
                elif name == "exclusions":
                    for r in v:
                        out["counts"][f"exclusion:{r['outcome']}"] += 1
                else:
                    out["counts"][f"{name}:{v['outcome']}"] += 1
            pk_out["firms"].append({"role": f["role"], "firm": f["firm"], "submission": sub.get("id"), "status": sub.get("status"), "fields": fields})
        # Superseded: B's first tender is not a standing column.
        for f in kp["firms"]:
            for s in f.get("superseded_lodgements") or []:
                cols = [c for c in (table or {}).get("columns") or [] if ((c.get("firm") or {}).get("name") or "") == f["firm"]]
                pk_out.setdefault("superseded", []).append({"role": f["role"], "file": s["file"],
                                                           "columns_for_firm": [(c.get("submission") or {}).get("status") for c in cols],
                                                           "earlier": [e.get("status") for e in (table or {}).get("earlier") or []]})
        out["packages"].append(pk_out)
    out["counts"] = dict(sorted(out["counts"].items()))
    return out


# ---------------------------------------------------------------- timings


def percentile(xs, q):
    xs = sorted(xs)
    if not xs:
        return None
    i = (len(xs) - 1) * q
    lo, hi = int(i), min(int(i) + 1, len(xs) - 1)
    return round(xs[lo] + (xs[hi] - xs[lo]) * (i - lo), 1)


def score_timings(requests, budgets):
    rows = {p["name"]: p for p in budgets["paths"]}
    by = defaultdict(list)
    for r in requests:
        if r.get("ms") is not None and r["status"] and r["status"] < 400:
            by[r["class"]].append(r["ms"])
    out = []
    for cls, xs in sorted(by.items()):
        b = rows.get(BUDGET_OF.get(cls, ""))
        p50, p90 = percentile(xs, 0.5), percentile(xs, 0.9)
        row = {"class": cls, "samples": len(xs), "p50_ms": p50, "p90_ms": p90, "max_ms": max(xs)}
        if b:
            row.update(budget=b["name"], budget_p50_ms=b["p50_us"] / 1000, budget_p90_ms=b["p90_us"] / 1000,
                       within=p50 <= b["p50_us"] / 1000 and p90 <= b["p90_us"] / 1000)
        out.append(row)
    return out


# ---------------------------------------------------------------- report


def report_md(run, invariants, readings, timings, mail_mode, workarounds):
    L = [f"# Tender simulation, layer 3: {run.name}", "",
         f"Mail: {mail_mode}. Every figure below is from this run's files; nothing is blended.", ""]
    if workarounds:
        L += ["## Harness workarounds (each is a finding)", ""]
        L += [f"- {w['package']}: {w['note']}" for w in workarounds] + [""]
    L += ["## Invariants", "", "| # | Invariant | Result |", "|---|---|---|"]
    for n, (name, v) in enumerate(invariants.items(), 1):
        L.append(f"| {n} | {name} | {v['result']} |")
    L += ["", "## Readings (counts)", "", "| Outcome | Count |", "|---|---|"]
    L += [f"| {k} | {v} |" for k, v in readings["counts"].items()]
    L += [""]
    for p in readings["packages"]:
        L += [f"### {p['package']}", "", "| Firm | Total expected | Total read | Lines right/of | Addenda | Exclusions |", "|---|---|---|---|---|---|"]
        for f in p["firms"]:
            fl = f["fields"]
            lines = fl["lines"].values()
            right = sum(1 for x in lines if x["outcome"] == "right")
            ex = ", ".join(x["outcome"] for x in fl["exclusions"]) or "none keyed"
            L.append(f"| {f['role']} {f['firm']} | {fl['total']['expected']} | {fl['total']['got']} ({fl['total']['outcome']}) | "
                     f"{right}/{len(fl['lines'])} | {fl['addenda_acknowledged']['got']} ({fl['addenda_acknowledged']['outcome']}) | {ex} |")
        L.append("")
    L += ["## Timings against bench/budgets.json", "", "| Path | Samples | p50 ms | p90 ms | Budget p50/p90 | Within |", "|---|---|---|---|---|---|"]
    for t in timings:
        b = f"{t.get('budget_p50_ms', '')}/{t.get('budget_p90_ms', '')}" if t.get("budget") else "no row"
        L.append(f"| {t['class']} | {t['samples']} | {t['p50_ms']} | {t['p90_ms']} | {b} | {t.get('within', '')} |")
    return "\n".join(L) + "\n"


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("scenario", type=Path)
    ap.add_argument("--run", type=Path, required=True)
    args = ap.parse_args(argv)
    tdir = args.run / "tender"
    cast = load(args.scenario / "tender" / "cast.json")
    key = load(args.scenario / "tender" / "expected" / "tender.json")
    events = load(tdir / "events.json", [])
    state = load(tdir / "state.json", {})
    sweeps = load(tdir / "sweeps.json", [])
    requests = load(tdir / "requests.json", [])
    mails = mail_messages(args.run / "mail")
    titles = {k: v.get("title") for k, v in (state.get("packages") or {}).items()}
    sheets = {}
    for p in (tdir / "sheets").glob("*.json"):
        k, _, tag = p.stem.rpartition("-")
        sheets[(k, tag)] = load(p)
    prices = {p["key"]: load(tdir / "prices" / f"{p['key']}-final.json") for p in cast["packages"]}
    guests = {}
    for p in (tdir / "guest").glob("*-final.json"):
        stem = p.stem[:-len("-final")]
        k, _, role = stem.rpartition("-")
        guests[(k, role)] = load(p)
    i2, i3 = inv_closing(cast, key, sheets, prices, events)
    invariants = {
        "Same information, same time": inv_same_information(cast, mails, titles),
        "Closing is the server's": i2,
        "Late follows the switch": i3,
        "Held and sealed (leak sweep)": inv_held(sweeps),
        "Frozen": inv_frozen(events),
        "Only the PM's press sends": inv_chat(events),
        "A link opens one firm's page": inv_link(events, guests, cast),
        "Award from priced cells; Undo restores": inv_award(events, tdir, key, state),
    }
    readings = score_readings(cast, key, prices, sheets, events)
    timings = score_timings(requests, load(BUDGETS))
    own = load(args.scenario / "tender" / "own_document.json")
    if own and any(e.get("package") == own["key"] for e in events):
        invariants.update({
            "Own document: the frozen list only": inv_own_frozen_list(events, own),
            "Own document: the own RFT is not commercial": inv_own_not_commercial(events, own),
            "Own document: Release ready without any RFP": inv_own_ready_without_rfp(events, own, mails),
            "Own document: sealed until closing": inv_own_sealed(sweeps, events, own, sheets),
        })
    workarounds = events_of(events, "workaround")
    mail_mode = f"SMTP sink, {len(mails)} messages saved as .eml" if mails else "none received"
    for name, data in (("invariants.json", invariants), ("reading_score.json", readings), ("timings.json", timings)):
        (args.run / name).write_text(json.dumps(data, indent=1, ensure_ascii=False, default=str), encoding="utf8", newline="\n")
    (args.run / "REPORT.md").write_text(report_md(args.run, invariants, readings, timings, mail_mode, workarounds), encoding="utf8", newline="\n")
    for n, v in invariants.items():
        print(f"{v['result']:8} {n}")
    print(json.dumps(readings["counts"]))
    return 0


if __name__ == "__main__":
    sys.exit(main())
