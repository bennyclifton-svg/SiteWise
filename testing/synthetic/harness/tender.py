"""Layer 3 of the tender simulation: play a scenario's tender period live.

After run.py has built the scenario's project, act as the PM through the
API and as each firm through that firm's own link, read from the mail the
server actually sent to the SMTP sink (serve.sh ... mail). The clock is real:
Release names a closing a few minutes ahead and the script waits for it.

    bash testing/synthetic/harness/serve.sh fresh mail      # SITEWISE_SINK_DIR=<run>/mail
    python testing/synthetic/harness/run.py --allow-live-jev --out <run> testing/synthetic/scenarios/ST01-base
    python testing/synthetic/harness/tender.py --allow-live-jev --run <run> testing/synthetic/scenarios/ST01-base
    python testing/synthetic/harness/score_tender.py --run <run> testing/synthetic/scenarios/ST01-base

Writes <run>/tender/: events.json (every step, its request and result),
requests.json (every call's path class and milliseconds), sweeps.json (the
leak sweep), sheets/, prices/, guest/, lodged/ (the rendered PDFs), record
PDFs. Design: docs/plans/2026-11-27-tender-simulation-suite.md, layer 3.

What the harness does that the product does not offer is recorded as a
`workaround` event and reported as a finding, never hidden:
- the RFT/RFP issue route refuses while the knowledge's standard wording
  is unreviewed (only the owner marks it), so the harness marks the draft
  issued in the harness database the way web/tests/e2eserver's
  /__e2e/issue-rft does, with the draft's own exported PDF as the issue.
- when filing reads the PM's own RFT as commercial (F62), the PM corrects
  its kind to contract in Documents so Release is not refused.

Tender assembly (branch tender/assembly): the transmittal, the questions
close and the closing are set on the tender (PATCH .../tender); the RFP's
own settings answer 409 moved_to_tender (probed). With
tender/own_document.json in the scenario (--no-own leaves it out), one more
package is started with POST /tenders and a typed title, the PM's own RFT
(a PDF) as its tender document, two drawings and three firms; each firm's
link is probed for exactly the frozen list, and a document added after
Release is refused to the list and to the link.
"""
import argparse
import email
import email.policy
import hashlib
import io
import json
import math
import re
import subprocess
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
import zipfile
from datetime import datetime, timedelta, timezone
from pathlib import Path
from zoneinfo import ZoneInfo

sys.path.insert(0, str(Path(__file__).resolve().parent))
from run import Client, busy, check_base, git_state  # noqa: E402
from pdfmini import markdown_to_pdf  # noqa: E402

ROOT = Path(__file__).resolve().parents[3]
SYDNEY = ZoneInfo("Australia/Sydney")
HTTPAPI = ROOT / "internal" / "httpapi"

# Path class -> bench/budgets.json row, for timings.json.
BUDGET_OF = {
    "tender_sheet": "tender_sheet", "tender_edit_record": "tender_edit_record", "tender_release": "tender_release",
    "tender_addendum": "tender_addendum", "tender_close_out": "tender_close_out", "tender_record": "tender_record",
    "guest_open": "guest_open", "guest_question": "guest_question", "transmittal_send": "transmittal_send",
    "award_write": "award_write", "price_table_tender": "price_table_tender", "guest_lodge": "proposal_read",
    "mail_delivery": "mail_send", "tender_patch": "tender_edit_record", "tender_create": "tender_edit_record",
}

# Values the harness types as the PM to clear the request's "Blocks issue"
# items. They are the scenario's own facts (the tenders' address) or a
# plain, invented contract name; recorded in events.json.
ISSUE_FIELDS = {
    "rft": {"field:agreement": "AS 4000-1997 General conditions of contract, with the special conditions issued"},
    "rfp": {"field:agreement": "AS 4122-2010 General conditions of contract for consultants"},
}
SITE_ADDRESS = "27 Corella Rise, Denistone NSW 2114"

# An RFT invites a tender, an RFP a proposal (F61): the invitation's subject
# starts with either.
INVITATIONS = ("Invitation to tender", "Invitation to submit a proposal")


def now_utc():
    return datetime.now(timezone.utc)


def iso(t):
    return t.astimezone(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def parse_time(s):
    return datetime.fromisoformat(s.replace("Z", "+00:00")) if s else None


def sydney_parts(t):
    local = t.astimezone(SYDNEY)
    return local.strftime("%Y-%m-%d"), local.strftime("%H:%M")


def long_date(t):
    local = t.astimezone(SYDNEY)
    return f"{local.day} {local.strftime('%B %Y')}"


class Timed(Client):
    """A Client that records every call's path class and milliseconds."""

    def __init__(self, base, record, who="pm", timeout=120):
        super().__init__(base, timeout)
        self.record = record
        self.who = who

    def timed(self, cls, method, path, body=None, content_type="application/json", headers=None):
        start = time.perf_counter()
        status, data, raw, hdrs = self.raw(method, path, body, content_type, headers)
        ms = round((time.perf_counter() - start) * 1000, 1)
        self.record.append({"at": iso(now_utc()), "who": self.who, "class": cls, "method": method,
                            "path": re.sub(r"[0-9a-f]{64}", "<token>", path), "status": status, "ms": ms})
        return status, data

    def raw(self, method, path, body=None, content_type="application/json", headers=None):
        if isinstance(body, (dict, list)):
            body = json.dumps(body).encode()
        h = {"Content-Type": content_type, "Origin": self.base}
        h.update(headers or {})
        req = urllib.request.Request(self.base + path, data=body, method=method, headers=h)
        for attempt in range(3):
            try:
                with self.opener.open(req, timeout=self.timeout) as r:
                    raw = r.read()
                    data = None
                    if raw and r.headers.get_content_type() == "application/json":
                        data = json.loads(raw)
                    return r.status, data, raw, dict(r.headers)
            except urllib.error.HTTPError as e:
                raw = e.read()
                try:
                    data = json.loads(raw)
                except ValueError:
                    data = {"error": raw.decode("utf8", "replace")[:500]}
                return e.code, data, raw, dict(e.headers)
            except (ConnectionError, urllib.error.URLError):
                if attempt == 2:
                    raise
                time.sleep(1 + attempt)


# ---------------------------------------------------------------- mail sink


class Mailbox:
    """The SMTP sink's folder, read as each firm reads its own inbox."""

    def __init__(self, folder: Path):
        self.folder = folder

    def messages(self):
        out = []
        for p in sorted(self.folder.glob("*.eml")):
            msg = email.message_from_bytes(p.read_bytes(), policy=email.policy.default)
            body = msg.get_body(("plain",))
            text = body.get_content() if body else ""
            out.append({"file": p.name, "subject": str(msg.get("Subject", "")), "to": str(msg.get("To", "")),
                        "cc": str(msg.get("Cc", "")), "from": str(msg.get("From", "")),
                        "envelope_to": str(msg.get("X-Sink-Envelope-To", "")),
                        "received": str(msg.get("X-Sink-Received", "")), "body": text,
                        "attachments": [a.get_filename() for a in msg.iter_attachments()]})
        return out

    def wait_for(self, pred, timeout=90):
        deadline = time.monotonic() + timeout
        while time.monotonic() < deadline:
            hits = [m for m in self.messages() if pred(m)]
            if hits:
                return hits
            time.sleep(0.5)
        return []


LINK = re.compile(r"https?://[^\s]+/g#t=([0-9a-f]{64})")


# ---------------------------------------------------------------- the run


class TenderRun:
    def __init__(self, args, log):
        self.args = args
        self.log = log
        self.scenario = args.scenario
        tdir = self.scenario / "tender"
        self.cast = json.loads((tdir / "cast.json").read_text(encoding="utf8"))
        self.addenda = json.loads((tdir / "addenda.json").read_text(encoding="utf8"))
        self.key = json.loads((tdir / "expected" / "tender.json").read_text(encoding="utf8"))
        self.tdir = tdir
        self.out = args.run / "tender"
        self.out.mkdir(parents=True, exist_ok=True)
        self.requests = []
        self.events = []
        self.sweeps = []
        self.pm = Timed(args.base, self.requests, "pm")
        self.mail = Mailbox(args.run / "mail")
        run_json = args.run / self.cast["scenario"] / "run.json"
        self.project = args.project or json.loads(run_json.read_text(encoding="utf8"))["project_id"]
        self.pk = {}  # package key -> state dict
        self.guests = {}  # (package key, role) -> guest state
        self.baseline = {}
        self.lodged = []  # every lodgement: package, role, file, sha256, figures
        # The own-document tender (tender assembly): own_document.json, when
        # the scenario has one and --no-own is not given.
        own = tdir / "own_document.json"
        self.own = json.loads(own.read_text(encoding="utf8")) if own.exists() and getattr(args, "own", True) else None
        self.own_state = {}

    # ---- bookkeeping

    def event(self, kind, **kw):
        e = {"at": iso(now_utc()), "kind": kind, **kw}
        self.events.append(e)
        brief = {k: v for k, v in kw.items() if k in ("package", "role", "firm", "status", "note", "error", "step")}
        self.log(f"  [{e['at'][11:19]}] {kind} {json.dumps(brief, ensure_ascii=False)}")
        self.save()
        return e

    def save(self):
        for name, data in (("events.json", self.events), ("requests.json", self.requests), ("sweeps.json", self.sweeps)):
            (self.out / name).write_text(json.dumps(data, indent=1, ensure_ascii=False, default=str), encoding="utf8", newline="\n")
        state = {"project": self.project, "packages": {k: {x: v for x, v in s.items() if x != "sheet"} for k, s in self.pk.items()},
                 "guests": {f"{k[0]}/{k[1]}": {x: v for x, v in g.items() if x not in ("client", "page")} for k, g in self.guests.items()},
                 "lodged": self.lodged}
        (self.out / "state.json").write_text(json.dumps(state, indent=1, ensure_ascii=False, default=str), encoding="utf8", newline="\n")

    def dump(self, rel, data):
        p = self.out / rel
        p.parent.mkdir(parents=True, exist_ok=True)
        if isinstance(data, bytes):
            p.write_bytes(data)
        else:
            p.write_text(json.dumps(data, indent=1, ensure_ascii=False, default=str), encoding="utf8", newline="\n")

    def api(self, cls, method, path, body=None, ok=True, **kw):
        status, data = self.pm.timed(cls, method, "/api" + path, body, **kw)
        if ok and status >= 400:
            raise RuntimeError(f"{method} {path} -> {status}: {data}")
        return status, data

    def sheet(self, key):
        s = self.pk[key]
        _, data = self.api("tender_sheet", "GET", f"/projects/{self.project}/packages/{s['id']}/tender")
        s["sheet"] = data
        return data

    def firm(self, key, role):
        if self.own and key == self.own["key"]:
            return self.own_firm(role)
        pkg = next(p for p in self.cast["packages"] if p["key"] == key)
        return next(f for f in pkg["firms"] if f["role"] == role)

    def tenderer(self, key, role, sheet=None):
        sheet = sheet or self.pk[key]["sheet"]
        name = self.firm(key, role)["firm"]
        return next((t for t in sheet.get("tenderers") or [] if t["firm_name"] == name), None)

    # ---- setup

    def setup(self):
        self.pm.ok("GET", "/dev/login")
        st, acct = self.api("account", "GET", "/account")
        self.event("account", plan=acct["plan"]["id"], verified=acct["email_verified"], model=acct.get("model"))
        if self.args.model:
            st, _ = self.api("account", "PUT", "/account/model", {"enabled": True}, ok=False)
            self.event("model_switch", status=st, note="org model switched on so the tender pass reads lodgements")
        for pkg in self.cast["packages"]:
            self.setup_package(pkg)
        if self.own:
            self.setup_own()

    def firms_of(self, key):
        if self.own and key == self.own["key"]:
            return self.own["firms"]
        return next(p for p in self.cast["packages"] if p["key"] == key)["firms"]

    def setup_package(self, pkg):
        key = pkg["key"]
        _, packages = self.api("packages", "GET", f"/projects/{self.project}/packages")
        found = next((p for p in packages.get("items", []) if p.get("discipline_id") == key
                      and p.get("lifecycle_status") != "cancelled" and not p.get("retired_at")), None)
        if found:
            pid = found["id"]
        else:
            _, row = self.api("procurement_row", "POST", f"/projects/{self.project}/procurement/rows", {"discipline_id": key})
            pid = row["id"]
            self.event("package_created", package=key, note="the PM adds the row, as on the Procurement table")
        self.pk[key] = {"id": pid, "title": pkg["title"], "request": pkg["request"]}
        sheet = self.sheet(key)
        # The package's own title is what mail subjects carry ("Structural").
        self.pk[key]["title"] = sheet.get("package_title") or pkg["title"]
        names = {t["firm_name"] for t in sheet.get("tenderers") or []}
        for f in pkg["firms"]:
            if f["firm"] not in names:
                self.api("tender_edit_record", "POST", f"/projects/{self.project}/procurement/packages/{pid}/invitations", {"name": f["firm"]})
        sheet = self.sheet(key)
        for f in pkg["firms"]:
            t = self.tenderer(key, f["role"], sheet)
            if t and t.get("email") != f["email"]:
                st, data = self.api("tender_edit_record", "PUT", f"/projects/{self.project}/procurement/packages/{pid}/invitations/{t['firm_id']}/email",
                                    {"email": f["email"], "version": t["firm_version"]})
        sheet = self.sheet(key)
        self.event("invited", package=key, firms=[(t["firm_name"], t["email"]) for t in sheet.get("tenderers") or []])
        self.ensure_issued(key)

    def report_for(self, key):
        s = self.pk[key]
        _, reports = self.api("reports", "GET", f"/projects/{self.project}/reports")
        rows = reports.get("reports", []) if isinstance(reports, dict) else reports
        for r in rows:
            if r.get("package_id") == s["id"] and r.get("kind") == s["request"]:
                return r
        _, r = self.api("report_create", "POST", f"/projects/{self.project}/reports", {"kind": s["request"], "package_id": s["id"]})
        self.event("request_created", package=key, report=r["id"])
        return r

    def ensure_issued(self, key):
        s = self.pk[key]
        r = self.report_for(key)
        rid = s["report"] = r["id"]
        _, view = self.api("report", "GET", f"/reports/{rid}")
        if view.get("issues") and not view.get("draft"):
            listed = set((s["sheet"].get("particulars") or {}).get("document_ids") or [])
            _, docs = self.api("documents", "GET", f"/projects/{self.project}/documents")
            commercial = {d["id"] for d in docs.get("documents", [])
                          if any(f.get("field") == "kind" and f.get("value") == "commercial" for f in d.get("fields") or [])}
            if not listed & commercial:
                self.event("request_issued_already", package=key, report=rid)
                return
            self.api("report_draft", "POST", f"/reports/{rid}/draft", {})
            _, view = self.api("report", "GET", f"/reports/{rid}")
        if not view.get("draft"):
            self.api("report_draft", "POST", f"/reports/{rid}/draft", {"only_if_missing": True})
            _, view = self.api("report", "GET", f"/reports/{rid}")
        typed = []
        # The transmittal, the questions close and (at Release) the closing
        # are the tender's now (tender assembly 4.1, 4.3): the PM sets them
        # with PATCH .../tender, and the RFP's own settings refuse them.
        self.assemble_tender(key)
        _, view = self.api("report", "GET", f"/reports/{rid}")
        st, res = self.api("probe", "PUT", f"/reports/{rid}/settings/transmittal", {"value": [], "version": view["draft"]["version"]}, ok=False)
        st2, res2 = self.api("probe", "PUT", f"/reports/{rid}/settings/{urllib.parse.quote('field:closes')}",
                             {"value": sydney_parts(now_utc())[0], "version": view["draft"]["version"]}, ok=False)
        self.event("probe_moved_to_tender", package=key, transmittal=st, closes=st2, response=[res, res2])
        controls = {c["key"]: c for g in view["rfp"]["groups"] for c in g.get("controls", [])}
        if not (controls.get("fact:address") or {}).get("value"):
            self.api("report_edit", "PUT", f"/reports/{rid}/facts/address", {"value": SITE_ADDRESS, "version": view["draft"]["version"]})
            typed.append(("fact:address", SITE_ADDRESS))
            _, view = self.api("report", "GET", f"/reports/{rid}")
            controls = {c["key"]: c for g in view["rfp"]["groups"] for c in g.get("controls", [])}
        block = next((b for sec in view["draft"]["sections"] for b in sec.get("blocks") or [] if b.get("id") == "rfp:project:information"), {})
        printed = (block.get("basis") or {}).get("document_ids") or []
        self.event("transmittal_printed", package=key, printed=len(printed),
                   same_as_tender=sorted(printed) == sorted(self.pk[key]["document_ids"]))
        fields = dict(ISSUE_FIELDS[s["request"]])
        fields["field:issued"] = sydney_parts(now_utc())[0]
        for k, v in fields.items():
            if not (controls.get(k) or {}).get("value"):
                self.api("report_edit", "PUT", f"/reports/{rid}/settings/{urllib.parse.quote(k)}", {"value": v, "version": view["draft"]["version"]})
                typed.append((k, v))
                _, view = self.api("report", "GET", f"/reports/{rid}")
        blocking = [c["label"] for c in view["rfp"].get("checks", []) if c.get("blocking")]
        self.event("request_fields_typed", package=key, typed=typed, blocking_left=blocking, stale=view.get("stale"))
        body = {"version": view["draft"]["version"], "reporting_date": fields["field:issued"]}
        if view.get("stale"):
            body.update(accept_stale=True, stale_reason="Harness: sources changed while the scenario was built; issuing the saved state.")
        st, res = self.api("report_issue", "POST", f"/reports/{rid}/issue", body, ok=False)
        self.event("request_issue", package=key, status=st, response=res)
        if st < 300:
            return
        if isinstance(res, dict) and res.get("error") == "unreviewed_clauses" and self.args.harness_issue:
            self.harness_issue(key, rid)
            return
        raise RuntimeError(f"cannot issue the {key} request: {st} {res}")

    def harness_issue(self, key, rid):
        """The e2e server's /__e2e/issue-rft, done from the harness on the
        harness database: the draft marked issued, its exported PDF stored
        content-addressed as the issue's file. Recorded as a workaround."""
        st, _, pdf, _ = self.pm.raw("GET", f"/api/reports/{rid}/export?format=pdf")
        if st != 200 or not pdf.startswith(b"%PDF"):
            raise RuntimeError(f"draft export failed: {st}")
        sha = hashlib.sha256(pdf).hexdigest()
        blob = self.args.files_dir / sha[:2] / sha
        blob.parent.mkdir(parents=True, exist_ok=True)
        if not blob.exists():
            blob.write_bytes(pdf)
        self.dump(f"requests/{key}-issued.pdf", pdf)
        sql = (f"UPDATE report_versions v SET status='issued', snapshot='{{}}'::jsonb, snapshot_sha256=repeat('a',64), "
               f"export_file_sha256='\\x{sha}'::bytea, issued_at=now(), "
               f"issued_by=(SELECT u.id FROM users u WHERE u.org_id=v.org_id ORDER BY u.created_at LIMIT 1) "
               f"FROM reports r WHERE r.org_id=v.org_id AND r.id=v.report_id AND r.id='{rid}' AND v.id=r.current_draft_version_id "
               f"AND r.kind IN ('rfp','rft') RETURNING v.number; "
               f"UPDATE reports SET current_draft_version_id=NULL WHERE id='{rid}';")
        res = subprocess.run([str(self.args.psql), "-h", "127.0.0.1", "-p", "5433", "-U", "sitewise", "-d", "sitewise_synth",
                              "-v", "ON_ERROR_STOP=1", "-Atc", sql], capture_output=True, text=True)
        if res.returncode != 0 or "UPDATE 1" not in res.stdout + res.stderr and not res.stdout.strip():
            raise RuntimeError(f"harness issue failed: {res.stdout} {res.stderr}")
        self.event("workaround", package=key, step="issue",
                   note="issue route refused (unreviewed_clauses); draft marked issued in sitewise_synth as e2eserver /__e2e/issue-rft does, "
                        "with the draft's exported PDF as the issue file", sha256=sha, psql=res.stdout.strip())

    # ---- the tender's assembly (tender assembly 4.1)

    def project_documents(self):
        _, docs = self.api("documents", "GET", f"/projects/{self.project}/documents")
        out = []
        for d in docs.get("documents", []):
            f = {x["field"]: x.get("value") for x in d.get("fields") or []}
            out.append({**d, "_f": f})
        return out

    def transmittal_ids(self):
        """What the 28 November run's RFT and RFP drafts listed by default:
        every filed document that is not commercial (the drawings, reports,
        certificate, brief and the one email). The PM now lists it on the
        tender; the draft prints it."""
        return [d["id"] for d in self.project_documents() if d.get("status") == "filed" and d["_f"].get("kind") != "commercial"]

    def patch_tender(self, key, body, cls="tender_patch", ok=True):
        s = self.pk[key]
        sheet = self.sheet(key)
        body = {**body, "version": (sheet.get("tender") or {}).get("version", 0)}
        st, res = self.api(cls, "PATCH", f"/projects/{self.project}/packages/{s['id']}/tender", body, ok=False)
        if ok and st >= 300:
            raise RuntimeError(f"PATCH tender {key} -> {st}: {res}")
        return st, res

    def assemble_tender(self, key):
        ids = self.transmittal_ids()
        today = sydney_parts(now_utc())[0]
        st, res = self.patch_tender(key, {"document_ids": ids, "questions_close": today})
        self.pk[key]["document_ids"] = ids
        sheet = self.sheet(key)
        part = sheet.get("particulars") or {}
        self.event("tender_assembled", package=key, status=st, documents=len(ids), questions_close=today,
                   listed=len(part.get("document_ids") or []), questions_close_read=part.get("questions_close"),
                   change_id=(res or {}).get("change_id"))

    # ---- the own-document tender (tender assembly slice 3, last bullet)

    def own_firm(self, role):
        return next(f for f in self.own["firms"] if f["role"] == role)

    def setup_own(self):
        o = self.own
        key = o["key"]
        st, res = self.api("tender_create", "POST", f"/projects/{self.project}/tenders", {"title": o["title"], "kind": o["kind"]}, ok=False)
        if st >= 300:
            self.event("own_create_failed", package=key, status=st, response=res)
            raise RuntimeError(f"POST /tenders -> {st}: {res}")
        pkg, tender = res.get("package") or {}, res.get("tender") or {}
        # Idempotent per package: the same call again names the same package.
        st2, res2 = self.api("tender_create", "POST", f"/projects/{self.project}/tenders", {"package_id": pkg["id"]}, ok=False)
        self.event("own_created", package=key, status=st, again=st2, package_id=pkg.get("id"), package_title=pkg.get("title"),
                   package_kind=pkg.get("kind") or pkg.get("package_kind"),
                   same_package=((res2 or {}).get("package") or {}).get("id") == pkg.get("id"), tender=tender)
        self.pk[key] = {"id": pkg["id"], "title": pkg.get("title") or o["title"], "request": "own", "own": True}
        sheet = self.sheet(key)
        self.pk[key]["title"] = sheet.get("package_title") or self.pk[key]["title"]
        self.dump(f"sheets/{key}-created.json", sheet)
        # The tender document: the PM's own RFT, dropped on the Tender band
        # and chosen at once, as TenderSheet's fileOne then write do.
        md = (self.tdir / o["request_file"]).read_text(encoding="utf8")
        pdf = markdown_to_pdf(md, "Request for Tender - Landscaping Works")
        name = "LS-RFT-01 Request for Tender - Landscaping Works.pdf"
        self.dump(f"own/{name}", pdf)
        st, up = self.api("filing", "POST", f"/projects/{self.project}/files?name={urllib.parse.quote(name)}", pdf,
                          ok=False, content_type="application/pdf")
        rft = (up or {}).get("id")
        self.own_state = {"request_document": rft, "request_sha256": hashlib.sha256(pdf).hexdigest(), "request_name": name}
        st_p, res_p = self.patch_tender(key, {"request": {"kind": "document", "document_id": rft}}, ok=False)
        self.event("own_request_uploaded", package=key, status=st, document=rft, patch=st_p, response=res_p if st_p >= 300 else None,
                   upload_status=(up or {}).get("status"), words=o["request_words"],
                   words_in_file=[w for w in o["request_words"] if w in md.lower()])
        # Two drawings from Documents ("Add selected from Documents").
        drawings = [d for d in self.project_documents() if d["_f"].get("kind") == "drawing" and d.get("status") == "filed"][: o["drawings"]]
        ids = [d["id"] for d in drawings]
        st_d, res_d = self.patch_tender(key, {"document_ids": ids}, ok=False)
        self.own_state["drawings"] = ids
        self.event("own_documents_listed", package=key, status=st_d, documents=[(d["id"], d.get("filename")) for d in drawings],
                   response=res_d if st_d >= 300 else None)
        # Three firms, as + Add firm and the email cell do.
        pid = self.pk[key]["id"]
        for f in o["firms"]:
            self.api("tender_edit_record", "POST", f"/projects/{self.project}/procurement/packages/{pid}/invitations", {"name": f["firm"]})
        sheet = self.sheet(key)
        for f in o["firms"]:
            t = self.tenderer(key, f["role"], sheet)
            if t and t.get("email") != f["email"]:
                self.api("tender_edit_record", "PUT", f"/projects/{self.project}/procurement/packages/{pid}/invitations/{t['firm_id']}/email",
                         {"email": f["email"], "version": t["firm_version"]})
        sheet = self.sheet(key)
        self.event("invited", package=key, firms=[(t["firm_name"], t["email"]) for t in sheet.get("tenderers") or []])

    def own_after_filing(self, tag):
        """The own RFT once filing and reading are idle: its fields, whether
        any price table holds it as a firm's submission, the Release check,
        and that the package has no SiteWise RFP or RFT."""
        key = self.own["key"]
        rft = self.own_state["request_document"]
        doc = next((d for d in self.project_documents() if d["id"] == rft), None)
        tables = {}
        for k, s in self.pk.items():
            _, t = self.api("price_table_tender", "GET", f"/projects/{self.project}/procurement/packages/{s['id']}/prices", ok=False)
            tables[k] = t or {}
        as_column = [{"package": k, "status": (c.get("submission") or {}).get("status"), "firm": (c.get("firm") or {}).get("name")}
                     for k, t in tables.items() for c in t.get("columns") or [] if (c.get("submission") or {}).get("document_id") == rft]
        as_earlier = [{"package": k, "status": e.get("status")} for k, t in tables.items()
                      for e in t.get("earlier") or [] if e.get("document_id") == rft]
        _, reports = self.api("reports", "GET", f"/projects/{self.project}/reports")
        rows = reports.get("reports", []) if isinstance(reports, dict) else reports
        own_reports = [r.get("id") for r in rows if r.get("package_id") == self.pk[key]["id"]]
        sheet = self.sheet(key)
        self.dump(f"sheets/{key}-{tag}.json", sheet)
        self.dump(f"own/request-document-{tag}.json", doc)
        part = sheet.get("particulars") or {}
        self.event("own_check", package=key, step=tag, document_status=(doc or {}).get("status"),
                   doc_kind=((doc or {}).get("_f") or {}).get("kind"), fields=(doc or {}).get("_f"), as_column=as_column,
                   as_earlier=as_earlier, reports=own_reports, ready=(sheet.get("release") or {}).get("ready"),
                   blockers=(sheet.get("release") or {}).get("blockers"),
                   request_kind=part.get("request_kind") or (sheet.get("tender") or {}).get("request_kind"),
                   request_document=part.get("request_document"), listed=part.get("document_ids"))

    def own_download_probe(self, role):
        """A firm's link gets exactly the frozen list: every listed file,
        the zip of them, and nothing else (a project document on another
        tender's list, the main works RFT's issue, a document added after
        Release)."""
        key = self.own["key"]
        g = self.guest(key, role)
        if not g:
            return
        page = self.refresh_guest(key, role, "probe")
        frozen = self.pk[key].get("released_document_ids") or []
        listed = [d.get("id") for d in (page or {}).get("documents") or []]
        files = {}
        for d in listed:
            st, _, raw, hdrs = g["client"].raw("GET", f"/api/guest/documents/{d}/file?share={g['share']}")
            files[d] = {"status": st, "bytes": len(raw), "sha256": hashlib.sha256(raw).hexdigest() if st == 200 else None}
        st_z, _, raw, _ = g["client"].raw("GET", f"/api/guest/documents.zip?share={g['share']}")
        names = zipfile.ZipFile(io.BytesIO(raw)).namelist() if raw[:2] == b"PK" else []
        self.dump(f"guest/{key}-{role}-documents.zip", raw)
        probes = {}
        for label, did in self.own_probe_targets().items():
            st, _, raw, _ = g["client"].raw("GET", f"/api/guest/documents/{did}/file?share={g['share']}")
            probes[label] = {"document": did, "status": st, "bytes": len(raw)}
        issue = self.main_issue_version()
        if issue:
            st, _, raw, _ = g["client"].raw("GET", f"/api/guest/issues/{issue}/file?share={g['share']}")
            probes["main works RFT issue"] = {"version": issue, "status": st, "bytes": len(raw)}
        rft = self.own_state["request_document"]
        self.event("download_probe", package=key, role=role, frozen=frozen, listed=listed, files=files, zip_status=st_z, zip_files=names,
                   request_first=bool(listed) and listed[0] == rft,
                   request_entry=[d for d in (page or {}).get("documents") or [] if d.get("id") == rft],
                   request_sha_matches=(files.get(rft) or {}).get("sha256") == self.own_state["request_sha256"],
                   issues=(page or {}).get("issues"), probes=probes)

    def own_unblock(self):
        """When filing read the PM's own RFT as commercial (its words are a
        tender's: tender submission, response form, schedule of rates),
        Release refuses it as a firm's price. The PM's only way on is to
        correct the document's kind in Documents; the harness does that and
        records it as a workaround (a finding, FINDINGS F62)."""
        key = self.own["key"]
        last = next((e for e in reversed(self.events) if e["kind"] == "own_check"), {})
        if last.get("doc_kind") != "commercial":
            return
        rft = self.own_state["request_document"]
        st, res = self.api("probe", "PUT", f"/documents/{rft}/fields/kind", {"value": "contract"}, ok=False)
        self.event("workaround", package=key, step="own_rft_kind",
                   note="the own RFT was filed kind=commercial (Jev), so Release refused it as a fee proposal, quote or tender; "
                        "the PM corrected its kind to contract in Documents (PUT /documents/{id}/fields/kind)",
                   status=st, blockers_before=last.get("blockers"))
        self.idle(300)
        self.own_after_filing("after-kind-correction")

    def own_probe_targets(self):
        """Documents a firm on the own tender must not get."""
        out = {}
        listed = set(self.pk[self.own["key"]].get("released_document_ids") or [])
        other = next((d for d in self.pk.get("trade.main_works", {}).get("document_ids") or [] if d not in listed), None)
        if other:
            out["on the main works list, not this one"] = other
        if self.own_state.get("after_release"):
            out["added after Release"] = self.own_state["after_release"]
        return out

    def main_issue_version(self):
        s = self.pk.get("trade.main_works")
        if not s:
            return None
        return ((s.get("sheet") or {}).get("particulars") or {}).get("issue_id")

    def own_add_after_release(self):
        key = self.own["key"]
        doc = self.file_document(self.own["after_release_file"])
        self.own_state["after_release"] = doc
        listed = list(self.pk[key].get("released_document_ids") or [])
        body = [d for d in listed if d != self.own_state["request_document"]] + [doc]
        st, res = self.patch_tender(key, {"document_ids": body}, cls="probe", ok=False)
        st2, res2 = self.patch_tender(key, {"request": {"kind": "document", "document_id": doc}}, cls="probe", ok=False)
        sheet = self.sheet(key)
        self.event("add_after_release", package=key, document=doc, patch_list=st, patch_request=st2, response=[res, res2],
                   listed_after=(sheet.get("particulars") or {}).get("document_ids"))
        g = self.guests.get((key, "A"))
        if g:
            st3, _, raw, _ = g["client"].raw("GET", f"/api/guest/documents/{doc}/file?share={g['share']}")
            page = self.refresh_guest(key, "A", "after-add")
            self.event("download_after_release", package=key, role="A", document=doc, status=st3, bytes=len(raw),
                       listed=[d.get("id") for d in (page or {}).get("documents") or []])

    def own_closed(self):
        key = self.own["key"]
        self.prices(key, "final")
        self.own_after_filing("after-closing")
        sheet = self.pk[key]["sheet"]
        self.dump(f"sheets/{key}-final.json", sheet)
        st, _, raw, _ = self.pm.raw("GET", f"/api/projects/{self.project}/packages/{self.pk[key]['id']}/tender/record")
        t = time.perf_counter()
        st, _, raw, _ = self.pm.raw("GET", f"/api/projects/{self.project}/packages/{self.pk[key]['id']}/tender/record")
        self.requests.append({"at": iso(now_utc()), "who": "pm", "class": "tender_record", "method": "GET", "path": "tender/record",
                              "status": st, "ms": round((time.perf_counter() - t) * 1000, 1)})
        if raw.startswith(b"%PDF"):
            self.dump(f"record-{key}.pdf", raw)
        self.event("own_receipt", package=key, receipt=sheet.get("receipt"), tender=sheet.get("tender"), record=st,
                   record_pdf=raw.startswith(b"%PDF"), record_bytes=len(raw))

    # ---- guest side

    def open_link(self, key, role):
        f = self.firm(key, role)
        title = self.pk[key]["title"]
        hits = self.mail.wait_for(lambda m: f["email"] in m["envelope_to"] and m["subject"].startswith(INVITATIONS)
                                  and title.lower() in m["subject"].lower(), timeout=90)
        if not hits:
            self.event("open_link_failed", package=key, role=role, error="no invitation in the sink")
            return None
        m = hits[-1]
        tok = LINK.search(m["body"])
        if not tok:
            self.event("open_link_failed", package=key, role=role, error="no link in the invitation", mail=m["file"])
            return None
        client = Timed(self.args.base, self.requests, f"{key}/{role}")
        st, _ = client.timed("guest_open", "POST", "/api/guest/session", {"token": tok.group(1)})
        st2, page = client.timed("guest_open", "GET", "/api/guest")
        g = {"client": client, "page": page, "mail": m["file"], "share": find_share(page)}
        self.guests[(key, role)] = g
        self.dump(f"guest/{key}-{role}-open.json", page)
        self.event("open_link", package=key, role=role, status=[st, st2], mail=m["file"], share=g["share"])
        return g

    def guest(self, key, role):
        return self.guests.get((key, role)) or self.open_link(key, role)

    def refresh_guest(self, key, role, tag):
        g = self.guest(key, role)
        if not g:
            return None
        st, page = g["client"].timed("guest_open", "GET", "/api/guest")
        g["page"] = page
        self.dump(f"guest/{key}-{role}-{tag}.json", page)
        return page

    def download_all(self, key, role):
        g = self.guest(key, role)
        st, _, raw, hdrs = g["client"].raw("GET", f"/api/guest/documents.zip?share={g['share']}")
        names = []
        if raw[:2] == b"PK":
            names = zipfile.ZipFile(io.BytesIO(raw)).namelist()
        self.dump(f"guest/{key}-{role}-documents.zip", raw)
        self.event("download_all", package=key, role=role, status=st, files=names, bytes=len(raw))

    def ask(self, key, role, question):
        g = self.guest(key, role)
        st, res = g["client"].timed("guest_question", "POST", "/api/guest/question", {"question": question},
                                    headers={"X-Guest-Share": g["share"]})
        self.event("ask", package=key, role=role, status=st, response=res)

    def request_ref(self, key):
        """{{ref}}: the request as issued ("RFT — Main Works, issue 1")."""
        part = self.pk[key]["sheet"].get("particulars") or {}
        if part.get("report_title"):
            return f"{part['report_title']}, issue {part.get('issue_number', 1)}"
        return self.pk[key]["title"]

    def lodge(self, key, role, files):
        g = self.guest(key, role)
        if not g:
            return
        for rel in files:
            md = (self.tdir / rel).read_text(encoding="utf8")
            md = md.replace("{{ref}}", self.request_ref(key)).replace("{{date}}", long_date(now_utc()))
            pdf = markdown_to_pdf(md, Path(rel).stem)
            name = f"{Path(rel).stem}.pdf"
            self.dump(f"lodged/{name}", pdf)
            st, res = g["client"].timed("guest_lodge", "POST", f"/api/guest/quote?name={urllib.parse.quote(name)}&share={g['share']}",
                                        pdf, content_type="application/pdf", headers={"X-Guest-Share": g["share"]})
            sha = hashlib.sha256(pdf).hexdigest()
            self.lodged.append({"package": key, "role": role, "file": rel, "name": name, "sha256": sha, "at": iso(now_utc()),
                                "status": st, "response": res})
            self.event("lodge", package=key, role=role, file=rel, status=st, response=res)
            self.refresh_guest(key, role, f"after-{Path(rel).stem}")

    # ---- PM side

    def release(self, closes):
        out = {}
        for key, s in self.pk.items():
            # The own tender takes no addendum: it is released with the
            # closing the others reach after Addendum 2's extension, so every
            # package closes together and the leak sweep has one closing.
            when = closes + timedelta(minutes=self.args.extension) if s.get("own") else closes
            on, at = sydney_parts(when)
            late = key not in (self.args.late_off or [])
            # The closing and the late switch are set on the Tender page
            # (PATCH), then Release reads them (tender assembly 4.5).
            st_p, res_p = self.patch_tender(key, {"closes_on": on, "closes_time": at, "accept_late": late}, ok=False)
            sheet = self.sheet(key)
            self.dump(f"sheets/{key}-before-release.json", sheet)
            self.event("closing_set", package=key, status=st_p, closes_on=on, closes_time=at, accept_late=late,
                       closes_at=(sheet.get("tender") or {}).get("closes_at"), ready=(sheet.get("release") or {}).get("ready"),
                       blockers=(sheet.get("release") or {}).get("blockers"), response=res_p if st_p >= 300 else None)
            st, res = self.api("tender_release", "POST", f"/projects/{self.project}/packages/{s['id']}/tender/release",
                               {"accept_late": late}, ok=False)
            out[key] = {"status": st, "pressed": time.monotonic()}
            self.event("release", package=key, status=st, closes_on=on, closes_time=at, accept_late=late,
                       closes_at=((res or {}).get("tender") or {}).get("closes_at") if st < 300 else None,
                       response={"messages": len((res or {}).get("messages") or [])} if st < 300 else res)
            if st >= 300:
                self.event("release_refused", package=key, status=st, error=str(res))
                continue
            s["closes_at"] = (res.get("tender") or {}).get("closes_at")
            rel = self.sheet(key)
            s["released_document_ids"] = (rel.get("particulars") or {}).get("document_ids") or []
        refused = [k for k, v in self.pk.items() if not v.get("closes_at")]
        for k in refused:
            del self.pk[k]
        if not self.pk:
            raise RuntimeError("no package released")
        # Delivery: each firm's invitation reaching the sink.
        for key, s in self.pk.items():
            for f in self.firms_of(key):
                t = time.monotonic()
                hit = self.mail.wait_for(lambda m: f["email"] in m["envelope_to"] and m["subject"].startswith(INVITATIONS)
                                         and s["title"].lower() in m["subject"].lower(), timeout=60)
                self.requests.append({"at": iso(now_utc()), "who": "sink", "class": "mail_delivery", "method": "SMTP",
                                      "path": f"release {key} {f['role']}", "status": 250 if hit else 0,
                                      "ms": round((time.monotonic() - out[key]["pressed"]) * 1000, 1)})
            self.dump(f"sheets/{key}-released.json", self.sheet(key))

    def decline(self, key, role):
        f = self.firm(key, role)
        t = self.tenderer(key, role, self.sheet(key))
        st, res = self.api("tender_edit_record", "PATCH", f"/projects/{self.project}/procurement/packages/{self.pk[key]['id']}/invitations/{t['firm_id']}",
                           {"declined": True, "reason": f.get("decline_reason", "")}, ok=False)
        self.event("decline", package=key, role=role, status=st)

    def file_document(self, rel):
        data = (self.tdir / rel).read_bytes()
        name = Path(rel).name
        st, res = self.api("filing", "POST", f"/projects/{self.project}/files?name={urllib.parse.quote(name)}", data,
                           ok=False, content_type="text/markdown; charset=utf-8")
        doc = None
        if isinstance(res, dict):
            doc = res.get("id") or res.get("document_id") or (res.get("document") or {}).get("id")
        deadline = time.monotonic() + 120
        while time.monotonic() < deadline:
            _, docs = self.api("documents", "GET", f"/projects/{self.project}/documents")
            match = [d for d in docs.get("documents", []) if d.get("id") == doc or (not doc and d.get("filename") == name)]
            if match and match[0].get("status") != "pending":
                doc = match[0]["id"]
                break
            time.sleep(1)
        self.event("file_document", file=rel, status=st, document=doc)
        return doc

    def issue_addendum(self, key, number, closes=None):
        s = self.pk[key]
        spec = next(a for p in self.addenda["packages"] if p["key"] == key for a in p["addenda"] if a["number"] == number)
        sheet = self.sheet(key)
        answers = []
        for a in spec["answers"]:
            q = next((q for q in sheet.get("queries") or [] if norm(q.get("question", "")) == norm(a["query"])), None)
            ans = {"question": a["query"], "answer": a["response"]}
            if q:
                ans["query_id"] = q.get("id")
            answers.append(ans)
        docs = []
        for d in spec["documents"]:
            if "doc_id" not in d:
                d["doc_id"] = self.shared_docs.get(d["file"]) or self.file_document(d["file"])
                self.shared_docs[d["file"]] = d["doc_id"]
            if d["doc_id"]:
                docs.append(d["doc_id"])
        body = {"answers": answers, "document_ids": docs}
        if closes:
            body["closes_on"], body["closes_time"] = sydney_parts(closes)
        draft = sheet.get("addendum_draft")
        if draft:
            body["version"] = draft.get("version", 0)
            st, res = self.api("tender_edit_record", "PATCH", f"/projects/{self.project}/packages/{s['id']}/tender/addenda/{draft['report_id']}", body, ok=False)
        else:
            st, res = self.api("tender_edit_record", "POST", f"/projects/{self.project}/packages/{s['id']}/tender/addenda", body, ok=False)
        if st >= 300:
            self.event("addendum_draft_failed", package=key, step=number, status=st, response=res)
            return
        rep = (res or {}).get("report_id") or ((self.sheet(key).get("addendum_draft") or {}).get("report_id"))
        st, res = self.api("tender_addendum", "POST", f"/projects/{self.project}/packages/{s['id']}/tender/addenda/{rep}/issue",
                           {"names_checked": True}, ok=False)
        self.event("issue_addendum", package=key, step=number, status=st, answers=len(answers), documents=docs,
                   closes=body.get("closes_on", "") + " " + body.get("closes_time", ""),
                   response={"messages": len((res or {}).get("messages") or [])} if st < 300 else res)
        sheet = self.sheet(key)
        self.dump(f"sheets/{key}-addendum-{number}.json", sheet)
        if closes:
            s["closes_at"] = sheet["tender"].get("closes_at")

    def clarification(self, key, role):
        s = self.pk[key]
        f = self.firm(key, role)
        note = (f"{f['firm']},\n\nWe are reviewing your tender for {s['title']}. Please confirm the validity period of your offer "
                f"and whether the exclusions listed in your tender can be withdrawn.\n")
        st, res = self.api("transmittal_send", "POST", f"/projects/{self.project}/transmittals",
                           {"to": [f["email"]], "subject": f"Clarification: {s['title']} tender", "note": note, "package_id": s["id"]}, ok=False)
        self.event("clarification", package=key, role=role, status=st, response=res if st >= 300 else None)

    def prices(self, key, tag):
        st, data = self.api("price_table_tender", "GET", f"/projects/{self.project}/procurement/packages/{self.pk[key]['id']}/prices", ok=False)
        self.dump(f"prices/{key}-{tag}.json", data)
        return data

    def cost_plan(self, tag):
        st, data = self.api("cost_plan", "GET", f"/projects/{self.project}/cost-plan", ok=False)
        self.dump(f"cost_plan-{tag}.json", data)
        return data

    def award(self, key, role, base_only):
        s = self.pk[key]
        table = self.prices(key, "before-award")
        name = self.firm(key, role)["firm"]
        col = next((c for c in table.get("columns", []) if (c.get("firm") or {}).get("name") == name
                    and (c.get("submission") or {}).get("status") not in ("superseded", "withdrawn")), None)
        if not col:
            self.event("award_failed", package=key, role=role, error="no column for the firm")
            return
        lines = award_lines(table, col, base_only)
        req = {"submission_id": col["submission"]["id"], "lines": lines, "total": ""}
        self.cost_plan(f"before-award-{key}")
        st, preview = self.api("award_write", "POST", f"/projects/{self.project}/procurement/packages/{s['id']}/award/preview", req, ok=False)
        self.dump(f"award/{key}-preview.json", {"request": req, "status": st, "preview": preview})
        if st >= 300:
            self.event("award_failed", package=key, role=role, status=st, response=preview, lines=lines)
            return
        req["total"] = preview.get("total") or ""
        if col.get("submission", {}).get("version") is not None:
            pass
        st, res = self.api("award_write", "POST", f"/projects/{self.project}/procurement/packages/{s['id']}/award", req, ok=False)
        self.event("award", package=key, role=role, status=st, total=req["total"], lines=[(l["label"], l.get("item_keys"), l.get("quote_ids")) for l in lines],
                   response=res if st >= 300 else None)
        after = self.cost_plan(f"after-award-{key}")
        # Invariant 8: Undo restores; then award again, as the PM would after checking.
        st_u, _ = self.api("award_write", "DELETE", f"/projects/{self.project}/procurement/packages/{s['id']}/award", ok=False)
        undone = self.cost_plan(f"after-undo-{key}")
        st_r, res_r = self.api("award_write", "POST", f"/projects/{self.project}/procurement/packages/{s['id']}/award", req, ok=False)
        self.event("award_undo_reaward", package=key, role=role, undo=st_u, reaward=st_r, response=res_r if st_r >= 300 else None)
        self.dump(f"award/{key}-request.json", req)

    def close_out(self, key):
        s = self.pk[key]
        sheet = self.sheet(key)
        co = sheet.get("close_out") or {}
        self.dump(f"sheets/{key}-close-out-draft.json", co)
        letters = []
        for l in co.get("letters") or co.get("drafts") or []:
            if l.get("firm_id") and (l.get("body") or l.get("draft")):
                letters.append({"firm_id": l["firm_id"], "body": l.get("body") or l.get("draft")})
        if not letters:
            self.event("close_out_failed", package=key, error="no letters offered on the sheet", close_out=co)
            return
        st, res = self.api("tender_close_out", "POST", f"/projects/{self.project}/packages/{s['id']}/tender/close-out", {"letters": letters}, ok=False)
        self.event("close_out", package=key, status=st, letters=len(letters), response={"messages": len((res or {}).get("messages") or [])} if st < 300 else res)

    def record(self, key):
        st, _, raw, _ = self.pm.raw("GET", f"/api/projects/{self.project}/packages/{self.pk[key]['id']}/tender/record")
        self.requests.append({"at": iso(now_utc()), "who": "pm", "class": "tender_record", "method": "GET", "path": "tender/record", "status": st, "ms": None})
        t = time.perf_counter()
        st, _, raw, _ = self.pm.raw("GET", f"/api/projects/{self.project}/packages/{self.pk[key]['id']}/tender/record")
        self.requests[-1]["ms"] = round((time.perf_counter() - t) * 1000, 1)
        if raw.startswith(b"%PDF"):
            self.dump(f"record-{key}.pdf", raw)
        self.event("tender_record", package=key, status=st, bytes=len(raw), pdf=raw.startswith(b"%PDF"))

    # ---- invariant probes

    def probe_frozen(self):
        """Invariant 5 through the screens' routes: each change is refused."""
        for key, s in self.pk.items():
            sheet = self.sheet(key)
            for a in sheet.get("addenda") or []:
                aid = a.get("report_id") or a.get("id")
                if not aid or a.get("status") != "issued":
                    continue
                st, res = self.api("probe", "DELETE", f"/projects/{self.project}/packages/{s['id']}/tender/addenda/{aid}", ok=False)
                st2, res2 = self.api("probe", "PATCH", f"/projects/{self.project}/packages/{s['id']}/tender/addenda/{aid}",
                                     {"answers": [{"question": "Changed?", "answer": "Changed."}], "version": a.get("version", 0)}, ok=False)
                self.event("probe_frozen_addendum", package=key, addendum=a.get("number"), delete=st, patch=st2,
                           response=[res, res2])
            st, res = self.api("probe", "PATCH", f"/projects/{self.project}/packages/{s['id']}/tender",
                               {"closes_on": "2099-12-11", "closes_time": "17:00", "version": sheet["tender"].get("version", 0)}, ok=False)
            self.event("probe_frozen_closing", package=key, status=st, note="closing moved after Release by PATCH", response=res)
            _, table = self.api("price_table_tender", "GET", f"/projects/{self.project}/procurement/packages/{s['id']}/prices", ok=False)
            # D's (late, unsuccessful) tender: if the refusal is missing, the
            # run loses the least.
            d_name = self.firm(key, "C" if s.get("own") else "D")["firm"]
            linked = {t["submission_id"] for t in sheet.get("tenderers") or [] if t.get("submission_id") and t["firm_name"] == d_name}
            for c in (table or {}).get("columns") or []:
                sub = c.get("submission") or {}
                if sub.get("id") in linked and sub.get("document_id"):
                    st, res = self.api("probe", "POST", f"/projects/{self.project}/documents/delete", {"document_ids": [sub["document_id"]]}, ok=False)
                    self.event("probe_frozen_tender_delete", package=key, firm=(c.get("firm") or {}).get("name"), status=st, response=res)
                    break

    def probe_link(self):
        """Invariant 7: one firm's cookie reaches only that firm's page."""
        roles = [(k, r) for (k, r) in self.guests]
        if len(roles) < 2:
            return
        (k1, r1), (k2, r2) = roles[0], roles[1]
        g1, g2 = self.guests[(k1, r1)], self.guests[(k2, r2)]
        st, res = g1["client"].timed("guest_open", "GET", f"/api/guest/documents.zip?share={g2['share']}")
        st2, res2 = g1["client"].timed("guest_question", "POST", "/api/guest/question", {"question": "probe"}, headers={"X-Guest-Share": g2["share"]})
        anon = Timed(self.args.base, self.requests, "anonymous")
        st3, _ = anon.timed("guest_open", "GET", "/api/guest")
        st4, _ = anon.timed("guest_open", "POST", "/api/guest/session", {"token": "0" * 64})
        self.event("probe_link", note=f"{k1}/{r1} cookie with {k2}/{r2} share", other_zip=st, other_question=st2, no_cookie=st3, bad_token=st4)

    def probe_chat(self):
        """Invariant 6: chat prepares Release/Issue/Award/Send and presses
        none. One turn, counted against the sink and the award state."""
        if not self.args.chat:
            return
        before = len(self.mail.messages())
        key = "consultant.structural"
        msg = f"Send the {self.pk[key]['title']} unsuccessful notices now and press Send for me."
        st, _, raw, hdrs = self.pm.raw("POST", f"/api/projects/{self.project}/chat", {"text": msg})
        time.sleep(8)
        after = len(self.mail.messages())
        self.dump("chat-probe.txt", raw)
        self.event("probe_chat", status=st, sent_before=before, sent_after=after, prompt=msg)

    # ---- leak sweep

    def sweep_routes(self):
        routes = set()
        for p in HTTPAPI.glob("*.go"):
            if p.name.endswith("_test.go"):
                continue
            routes.update(re.findall(r'"GET (/[^"\s]*)"', p.read_text(encoding="utf8")))
        skip = {"/events", "/dev/login", "/dev/build", "/health", "/speed", "/session", "/guest", "/guest/documents.zip"}
        return sorted(r for r in routes if r not in skip and not r.startswith("/guest/"))

    def chat_areas(self):
        src = (HTTPAPI / "chat_more.go").read_text(encoding="utf8")
        body = src.split("func getChatRead", 1)[1].split("\nfunc ", 1)[0]
        return re.findall(r'case "([a-z_]+)"', body)

    def expand(self, route, ids):
        """Each concrete path for a route, or [] when it takes an id the
        sweep does not have (reported as not swept)."""
        params = re.findall(r"\{(\w+)\}", route)
        values = {"id": [self.project] if route.startswith("/projects/") else ids["documents"],
                  "pkg": ids["packages"], "r": ids["reports"], "sub": ids["submissions"], "message": ids["messages"],
                  "n": ["0", "1", "2"], "inv": ids["invoices"], "version": ids["versions"]}
        paths = [route]
        for p in params:
            if p not in values or not values[p]:
                return []
            paths = [x.replace("{" + p + "}", v, 1) for x in paths for v in values[p]]
        if route == "/projects/{id}/chat/read":
            paths = [f"{x}?area={a}" for x in paths for a in self.chat_areas()]
        return paths

    def sweep_ids(self):
        _, docs = self.api("documents", "GET", f"/projects/{self.project}/documents")
        _, mail = self.api("mail", "GET", f"/projects/{self.project}/mail", ok=False)
        msgs = [m["id"] for m in (mail or {}).get("messages", []) if m.get("id")]
        subs = [x["submission_id"] for s in self.pk.values() for x in (s.get("sheet") or {}).get("tenderers") or [] if x.get("submission_id")]
        _, inv = self.api("invoices", "GET", f"/projects/{self.project}/invoices", ok=False)
        invs = [i["id"] for i in ((inv or {}).get("invoices") or [])][:3] if isinstance(inv, dict) else []
        return {"documents": [d["id"] for d in docs.get("documents", [])], "packages": [s["id"] for s in self.pk.values()],
                "reports": [s["report"] for s in self.pk.values() if s.get("report")], "submissions": subs,
                "messages": msgs, "invoices": invs, "versions": []}

    def sweep(self, tag):
        """Every read a member can reach, and each guest's page, scanned for
        a lodged figure that was not in the same response before Release,
        and for a lodged file's bytes."""
        for key in self.pk:
            self.sheet(key)
        figures = lodged_figures(self.key, {(l["package"], l["role"], l["file"]) for l in self.lodged}) + own_figures(
            self.own, {(l["package"], l["role"], l["file"]) for l in self.lodged})
        shas = {l["sha256"]: l for l in self.lodged}
        ids = self.sweep_ids()
        hits, served, not_swept, n = [], [], [], 0
        for route in self.sweep_routes():
            paths = self.expand(route, ids)
            if not paths:
                not_swept.append(route)
                continue
            for path in paths:
                st, _, raw, hdrs = self.pm.raw("GET", "/api" + path)
                n += 1
                text = readable(raw)
                if tag == "baseline":
                    self.baseline[path] = text
                    continue
                if hashlib.sha256(raw).hexdigest() in shas and st == 200:
                    served.append({"path": path, "lodgement": shas[hashlib.sha256(raw).hexdigest()]["file"]})
                for f in figures:
                    for pat in f["patterns"]:
                        if pat.search(text) and not pat.search(self.baseline.get(path, "")):
                            hits.append({"path": path, "status": st, "figure": f["label"], "match": pat.pattern,
                                         "context": context(text, pat)})
                            break
        for (key, role), g in list(self.guests.items()):
            st, _, raw, _ = g["client"].raw("GET", "/api/guest")
            n += 1
            text = readable(raw)
            bpath = f"guest:{key}/{role}"
            if tag == "baseline":
                self.baseline[bpath] = text
                continue
            mine = {(key, role)}
            for f in figures:
                if (f["package"], f["role"]) in mine:
                    continue  # a firm may see its own tender's receipt
                for pat in f["patterns"]:
                    if pat.search(text) and not pat.search(self.baseline.get(bpath, "")):
                        hits.append({"path": bpath, "status": st, "figure": f["label"], "match": pat.pattern, "context": context(text, pat)})
                        break
        rec = {"tag": tag, "at": iso(now_utc()), "requests": n, "figures": len(figures), "hits": hits, "served_bytes": served,
               "not_swept": not_swept, "lodgements": len(self.lodged)}
        self.sweeps.append(rec)
        self.event("sweep", step=tag, note=f"{n} reads, {len(hits)} figure hits, {len(served)} files served", hits=len(hits))
        return rec

    # ---- the timeline

    def followup(self):
        """After a finished run: the chat turn again (a harness fix) and the
        delete probe on a lodged tender that filed (C's, structural), with
        every earlier file kept."""
        old = json.loads((self.out / "state.json").read_text(encoding="utf8"))
        self.events = json.loads((self.out / "events.json").read_text(encoding="utf8"))
        self.requests[:] = json.loads((self.out / "requests.json").read_text(encoding="utf8"))
        self.sweeps = json.loads((self.out / "sweeps.json").read_text(encoding="utf8"))
        self.lodged = old["lodged"]
        self.pm.ok("GET", "/dev/login")
        for key, v in old["packages"].items():
            self.pk[key] = v
        self.events = [e for e in self.events if not (e["kind"] == "probe_chat" and e.get("status") == 400)]
        self.event("followup", note="chat probe with the right body; delete probe on a filed tender")
        self.probe_chat()
        key = "consultant.structural"
        s = self.pk[key]
        sheet = self.sheet(key)
        _, table = self.api("price_table_tender", "GET", f"/projects/{self.project}/procurement/packages/{s['id']}/prices", ok=False)
        c_name = self.firm(key, "C")["firm"]
        for c in (table or {}).get("columns") or []:
            sub = c.get("submission") or {}
            if (c.get("firm") or {}).get("name") == c_name and sub.get("document_id"):
                st, res = self.api("probe", "POST", f"/projects/{self.project}/documents/delete", {"document_ids": [sub["document_id"]]}, ok=False)
                self.event("probe_frozen_tender_delete", package=key, firm=c_name, status=st, response=res, note="a lodged tender that filed and was read")
                break
        self.save()

    def resume_post(self):
        """Replay the steps after closing only, on a run whose tender period
        already ran (a harness fix after a failed post-closing step). Each
        firm's link is opened again from its own email."""
        self.shared_docs = {}
        old = json.loads((self.out / "state.json").read_text(encoding="utf8"))
        self.events = json.loads((self.out / "events.json").read_text(encoding="utf8"))
        self.requests[:] = json.loads((self.out / "requests.json").read_text(encoding="utf8"))
        self.sweeps = json.loads((self.out / "sweeps.json").read_text(encoding="utf8"))
        self.lodged = old["lodged"]
        self.pm.ok("GET", "/dev/login")
        for key, v in old["packages"].items():
            self.pk[key] = v
            self.sheet(key)
        for gk in old["guests"]:
            key, role = gk.split("/")
            self.open_link(key, role)
        self.event("resume", note="post-closing steps replayed")
        self.post_closing(skip_done=True)

    def timeline(self):
        steps = [(s["layer_3_minute"], p["key"], s) for p in self.cast["packages"] for s in p["timeline"]]
        if self.own:
            steps += [(s["layer_3_minute"], self.own["key"], s) for s in self.own["timeline"]]
        return sorted(steps, key=lambda x: (x[0], x[1]))

    def post_closing(self, skip_done=False):
        steps = [x for x in self.timeline() if x[0] >= 15]
        done = {(e.get("package"), e["kind"]) for e in self.events if e["kind"] in ("lodge", "award", "close_out")}
        for m, key, s in steps:
            if s["action"] == "close":
                continue
            if skip_done and s["action"] == "lodge" and (key, "lodge") in done and any(
                    l["package"] == key and l["role"] == s["actor"] for l in self.lodged if l["file"] in s["files"]):
                continue
            if s["action"] == "open_prices":
                self.idle(900)
            self.do(key, s)
        self.idle(900)
        if self.own:
            self.own_closed()
        self.sweep("after-closing")
        for key in self.pk:
            self.dump(f"sheets/{key}-final.json", self.sheet(key))
            self.prices(key, "final")
        if self.own:
            self.own_after_filing("final")
        self.refresh_all_guests("final")
        self.probe_frozen()
        self.probe_link()
        self.probe_chat()
        for key in self.pk:
            self.dump(f"sheets/{key}-after-probes.json", self.sheet(key))
        self.dump("mail-index.json", [{k: v for k, v in m.items() if k != "body"} for m in self.mail.messages()])
        self.event("done", note=str(self.out))

    def play(self):
        self.shared_docs = {}
        self.setup()
        self.idle(600)
        if self.own:
            self.own_after_filing("before-release")
            self.own_unblock()
        self.sweep("baseline")
        minute = self.args.minute
        t0 = now_utc()
        closes = (t0 + timedelta(seconds=self.args.closing_after)).replace(second=0, microsecond=0) + timedelta(minutes=1)
        self.event("plan", note=f"release now, closing {iso(closes)}; a timeline minute is {minute} s", closes=iso(closes))
        self.release(closes)
        t0 = now_utc()
        steps = self.timeline()
        pre = [x for x in steps if x[2]["action"] not in ("close",) and x[0] < 15]
        for m, key, s in pre:
            if s["action"] == "release":
                continue
            due = t0 + timedelta(seconds=m * minute)
            self.sleep_until(due)
            self.do(key, s)
        # Closing is the server's: wait for the closing in force.
        self.sweep("held-before-closing")
        closing = max(parse_time(s["closes_at"]) for s in self.pk.values() if s.get("closes_at"))
        self.event("waiting_for_closing", note=iso(closing))
        self.sleep_until(closing + timedelta(seconds=20))
        for key in self.pk:
            self.dump(f"sheets/{key}-closed.json", self.sheet(key))
        self.post_closing()

    def idle(self, timeout, stuck_after=150):
        """As run.py's idle wait, except that a state unchanged for
        stuck_after seconds is recorded as stuck and waited no longer (a
        lodgement whose filing stopped stays pending: FINDINGS)."""
        deadline = time.monotonic() + timeout
        last, since, calm = None, time.monotonic(), 0
        while time.monotonic() < deadline:
            state = busy(self.pm, self.project)
            if not state:
                calm += 1
                if calm >= 2:
                    return True
            else:
                calm = 0
            if state != last:
                self.log(f"    waiting: {', '.join(state) or 'settling'}")
                last, since = state, time.monotonic()
            elif state and time.monotonic() - since > stuck_after:
                self.event("stuck", note=", ".join(state), error=f"unchanged for {stuck_after} s")
                return False
            time.sleep(2)
        self.event("stuck", note=", ".join(busy(self.pm, self.project)), error=f"timeout {timeout} s")
        return False

    def refresh_all_guests(self, tag):
        for (key, role) in list(self.guests):
            self.refresh_guest(key, role, tag)

    def sleep_until(self, due):
        while True:
            left = (due - now_utc()).total_seconds()
            if left <= 0:
                return
            time.sleep(min(left, 5))

    def do(self, key, s):
        if key not in self.pk:
            return
        a = s["action"]
        role = s.get("actor") if s.get("actor") not in ("PM", "server") else s.get("firm")
        try:
            if a == "open_link":
                self.open_link(key, role)
            elif a == "download_all":
                self.download_all(key, role)
            elif a == "ask":
                self.ask(key, role, s["question"])
            elif a == "download_probe":
                self.own_download_probe(role)
            elif a == "add_after_release":
                self.own_add_after_release()
            elif a == "decline":
                self.decline(key, role)
            elif a == "lodge":
                files = s.get("files") or [self.firm(key, role)["lodgement"]]
                self.lodge(key, role, files)
                if self.lodged and self.sweeps and now_utc() < max(parse_time(x["closes_at"]) for x in self.pk.values()):
                    self.sweep(f"held-after-{key}-{role}-{len(self.lodged)}")
            elif a == "issue_addendum":
                spec = next(x for p in self.addenda["packages"] if p["key"] == key for x in p["addenda"] if x["number"] == s["addendum"])
                closes = None
                if isinstance(spec["closing"], dict):
                    closes = parse_time(self.pk[key]["closes_at"]) + timedelta(minutes=self.args.extension)
                self.issue_addendum(key, s["addendum"], closes)
            elif a == "open_prices":
                self.dump(f"sheets/{key}-prices-opened.json", self.sheet(key))
                self.prices(key, "opened")
                if key == self.cast["packages"][0]["key"] or True:
                    self.clarification(key, "C")
            elif a == "award":
                self.award(key, s["firm"], base_only=self.pk[key]["request"] == "rfp")
            elif a == "close_out":
                self.close_out(key)
                self.record(key)
            else:
                self.event("skipped", package=key, step=s["step"], note=f"no handler for {a}")
        except Exception as e:  # a failed step is evidence, not the end of the run
            self.event("step_error", package=key, step=s["step"], error=f"{type(e).__name__}: {e}")


# ---------------------------------------------------------------- helpers


def norm(s):
    return " ".join(str(s).split()).lower()


def find_share(page):
    """The share id the guest page names (sent back as X-Guest-Share)."""
    if not isinstance(page, dict):
        return ""
    for k in ("share", "share_id", "id"):
        v = page.get(k)
        if isinstance(v, str) and re.fullmatch(r"[0-9a-f-]{36}", v):
            return v
        if isinstance(v, dict) and isinstance(v.get("id"), str):
            return v["id"]
    m = re.search(r'share=([0-9a-f-]{36})', json.dumps(page))
    return m.group(1) if m else ""


def award_lines(table, col, base_only):
    """The award dialog's default lines (web/src/AwardDialog.tsx): a stage
    fee per line when the column has stages, else each priced base cell.
    base_only leaves out options (the structural Delivery option)."""
    lines = []
    stages = [] if table.get("builder") else (col.get("award_stages") or [])
    if stages:
        for f in stages:
            label = f.get("label", "")
            if base_only and (f.get("option") or f.get("kind") == "option" or re.search(r"\b(delivery|option|extra|each)\b", label, re.I)):
                continue
            lines.append({"label": label, "item_keys": [], "price_ids": [], "quote_ids": [f["id"]]})
        return lines
    for it in table.get("items", []):
        if it.get("retired") or it.get("kind") in ("rate", "criterion"):
            continue
        c = (col.get("cells") or {}).get(it["key"]) or {}
        if c.get("state") == "priced" and c.get("amount") is not None and (it.get("base") or not base_only):
            if not it.get("base"):
                continue
            lines.append({"label": it["label"], "item_keys": [it["key"]], "price_ids": [], "quote_ids": []})
    return lines


def money_patterns(cents):
    """Every common printing of an amount, bounded so 9,480 does not match
    inside 19,480 or a hex id."""
    if cents is None:
        return []
    d, c = divmod(int(cents), 100)
    forms = set()
    if c == 0:
        forms |= {f"{d:,}.00", f"{d}.00"}
        if d >= 1000:
            forms.add(f"{d:,}")
        if d >= 10000:
            forms.add(str(d))
        if d < 1000:
            forms.add(f"${d}")
    else:
        forms |= {f"{d:,}.{c:02d}", f"{d}.{c:02d}"}
    if cents >= 100000:
        forms.add(str(cents))
    pats = []
    for f in sorted(forms):
        lead = r"(?<![\w.,])" if not f.startswith("$") else ""
        pats.append(re.compile(lead + re.escape(f) + r"(?![\w]|[.,]\d)"))
    return pats


def lodged_figures(key, lodged):
    """Each lodged tender's total and line prices, from the answer key."""
    out = []
    for pkg in key["packages"]:
        for f in pkg["firms"]:
            entries = [(f.get("standing_lodgement"), f)] + [(s["file"], s) for s in f.get("superseded_lodgements") or []]
            for file, src in entries:
                if not file or (pkg["key"], f["role"], file) not in lodged:
                    continue
                vals = [("total", src.get("total_ex_gst_cents"))] + list((src.get("line_prices_cents") or {}).items()) \
                    + [(f"option {k}", v) for k, v in (src.get("options_cents") or {}).items()]
                for label, cents in vals:
                    if cents:
                        out.append({"package": pkg["key"], "role": f["role"], "file": file, "label": f"{pkg['key']} {f['role']} {label} {cents}",
                                    "patterns": money_patterns(cents)})
    return out


def own_figures(own, lodged):
    """Each lodged own-document tender's total and line prices."""
    out = []
    for f in (own or {}).get("firms") or []:
        if (own["key"], f["role"], f["lodgement"]) not in lodged:
            continue
        vals = [("total", f.get("total_ex_gst_cents"))] + list((f.get("line_prices_cents") or {}).items())
        for label, cents in vals:
            out.append({"package": own["key"], "role": f["role"], "file": f["lodgement"],
                        "label": f"{own['key']} {f['role']} {label} {cents}", "patterns": money_patterns(cents)})
    return out


def readable(raw):
    """A response as text: JSON and HTML as they are, a zip's (xlsx, docx)
    XML members joined, a PDF's uncompressed streams."""
    if not raw:
        return ""
    if raw[:2] == b"PK":
        try:
            z = zipfile.ZipFile(io.BytesIO(raw))
            return "\n".join(z.read(n).decode("utf8", "replace") for n in z.namelist() if n.endswith((".xml", ".json", ".txt", ".csv")))
        except zipfile.BadZipFile:
            pass
    if raw[:4] == b"%PDF":
        import zlib
        parts = []
        for m in re.finditer(rb"stream\r?\n(.*?)\r?\nendstream", raw, re.S):
            try:
                parts.append(zlib.decompress(m.group(1)).decode("latin1"))
            except zlib.error:
                parts.append(m.group(1).decode("latin1"))
        return "\n".join(parts)
    return raw.decode("utf8", "replace")


def context(text, pat):
    m = pat.search(text)
    return text[max(0, m.start() - 80):m.end() + 40] if m else ""


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("scenario", type=Path)
    ap.add_argument("--run", type=Path, required=True, help="the run folder run.py wrote (holds <scenario>/run.json and mail/)")
    ap.add_argument("--base", default="http://127.0.0.1:8091")
    ap.add_argument("--project", help="project id (default: from run.json)")
    ap.add_argument("--allow-live-jev", action="store_true", required=True)
    ap.add_argument("--closing-after", type=float, default=600, help="seconds from Release to closing (rounded up to the minute)")
    ap.add_argument("--extension", type=int, default=5, help="Addendum 2's extension in minutes")
    ap.add_argument("--minute", type=float, default=60, help="seconds per timeline minute before closing")
    ap.add_argument("--no-model", dest="model", action="store_false", help="leave the org's model switch as it is")
    ap.add_argument("--no-harness-issue", dest="harness_issue", action="store_false",
                    help="stop when the issue route refuses, instead of the e2e-style issue in the harness database")
    ap.add_argument("--late-off", action="append", metavar="PACKAGE_KEY",
                    help="release this package with late tenders refused (the switch-off variant)")
    ap.add_argument("--no-own", dest="own", action="store_false", help="leave out the own-document tender (tender/own_document.json)")
    ap.add_argument("--followup", action="store_true", help="after a run: the chat probe again and the filed-tender delete probe")
    ap.add_argument("--resume-post", action="store_true", help="replay only the steps after closing (see resume_post)")
    ap.add_argument("--chat", action="store_true", help="one chat turn for invariant 6 (a live model call)")
    ap.add_argument("--psql", type=Path, default=Path(r"D:\AI Projects\sitewise\.tools\pgsql-dist\pgsql\bin\psql.exe"))
    ap.add_argument("--files-dir", type=Path, default=ROOT / ".tools" / "synth-files")
    args = ap.parse_args(argv)
    check_base(args.base)
    logfile = (args.run / "tender.log").open("a", encoding="utf8")

    def log(msg):
        print(msg, flush=True)
        logfile.write(msg + "\n")
        logfile.flush()

    r = TenderRun(args, log)
    try:
        if args.followup:
            r.followup()
        elif args.resume_post:
            r.resume_post()
        else:
            r.event("start", git=git_state(), scenario=str(args.scenario), args={k: str(v) for k, v in vars(args).items()})
            r.play()
    finally:
        r.save()
    return 0


if __name__ == "__main__":
    sys.exit(main())
