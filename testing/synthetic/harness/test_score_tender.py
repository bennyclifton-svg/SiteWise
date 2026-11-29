"""Checks for score_tender.py, tender.py's pure helpers and pdfmini. From the repo root:

    python -m unittest discover -s testing/synthetic/harness
"""
import unittest

import pdfmini
import score_tender as s
import tender as t

CAST = {"packages": [{"key": "trade.main_works", "title": "Main works", "firms": [
    {"role": "A", "firm": "Kestrel Built Pty Ltd", "email": "rhys@kestrel.example.com.au"},
    {"role": "E", "firm": "Pellbrook Homes Pty Ltd", "email": "owen@pellbrook.example.com.au"}],
    "timeline": [{"action": "decline", "firm": "E"}, {"action": "issue_addendum", "addendum": 1}]}]}


def mail(subject, to, body=""):
    return {"file": "x.eml", "subject": subject, "to": f"<{to}>", "cc": "<pm@x>", "envelope_to": f"{to}, pm@x", "body": body}


class Money(unittest.TestCase):
    def test_cents(self):
        self.assertEqual(s.cents_of("1009520.00"), 100952000)
        self.assertEqual(s.cents_of("$1,009,520"), 100952000)
        self.assertEqual(s.cents_of(8800), 880000)
        self.assertEqual(s.cents_of({"amount": "600"}), 60000)
        self.assertIsNone(s.cents_of(None))
        self.assertIsNone(s.cents_of(""))

    def test_patterns_bounded(self):
        pats = t.money_patterns(948000)  # $9,480
        hit = lambda text: any(p.search(text) for p in pats)
        self.assertTrue(hit("total 9,480 ex GST"))
        self.assertTrue(hit('"amount":"9480.00"'))
        self.assertFalse(hit("19,480"))
        self.assertFalse(hit("9,4801"))
        self.assertFalse(hit("id 3f9480ab"))
        small = t.money_patterns(60000)  # $600: only with a $ or cents
        self.assertTrue(any(p.search("fee $600 for planning") for p in small))
        self.assertFalse(any(p.search("timeout 600 s") for p in small))

    def test_judge(self):
        self.assertEqual(s.judge(100, 100), "right")
        self.assertEqual(s.judge(100, 100, to_check=True), "to_check")
        self.assertEqual(s.judge(100, 99), "wrong")
        self.assertEqual(s.judge(100, None), "blank")


class Invariants(unittest.TestCase):
    def test_same_information(self):
        mails = [mail("Invitation to tender: Main Works", "rhys@kestrel.example.com.au"),
                 mail("Invitation to tender: Main Works", "owen@pellbrook.example.com.au"),
                 mail("Addendum 1 to RFT: Main Works", "rhys@kestrel.example.com.au")]
        r = s.inv_same_information(CAST, mails, {"trade.main_works": "Main Works"})
        self.assertEqual(r["result"], "pass", r)
        # E, declined, gets the addendum: a failure.
        r = s.inv_same_information(CAST, mails + [mail("Addendum 1 to RFT: Main Works", "owen@pellbrook.example.com.au")],
                                   {"trade.main_works": "Main Works"})
        self.assertEqual(r["result"], "fail")
        # A message naming another firm's address: a failure.
        bad = mails[:2] + [mail("Addendum 1 to RFT: Main Works", "rhys@kestrel.example.com.au", "cc owen@pellbrook.example.com.au")]
        self.assertEqual(s.inv_same_information(CAST, bad, {"trade.main_works": "Main Works"})["result"], "fail")

    def test_held(self):
        clean = [{"tag": "held-x", "at": "t", "requests": 3, "figures": 2, "hits": [], "served_bytes": [], "not_swept": []},
                 {"tag": "after-closing", "at": "t", "requests": 3, "figures": 2, "hits": [{"path": "/p"}], "served_bytes": [], "not_swept": []}]
        r = s.inv_held(clean)
        self.assertEqual(r["result"], "pass")
        self.assertTrue(r["evidence"]["after_closing_found_them"])
        leaky = [dict(clean[0], hits=[{"path": "/board", "figure": "A total"}])]
        self.assertEqual(s.inv_held(leaky)["result"], "fail")
        self.assertEqual(s.inv_held([])["result"], "fail")

    def test_frozen(self):
        ev = [{"kind": "probe_frozen_addendum", "package": "p", "addendum": 1, "delete": 409, "patch": 409},
              {"kind": "probe_frozen_closing", "package": "p", "status": 409}]
        self.assertEqual(s.inv_frozen(ev)["result"], "pass")
        ev.append({"kind": "probe_frozen_tender_delete", "package": "p", "firm": "A", "status": 200})
        self.assertEqual(s.inv_frozen(ev)["result"], "fail")
        self.assertEqual(s.inv_frozen([])["result"], "not_run")


class Timings(unittest.TestCase):
    def test_percentiles_and_budget(self):
        reqs = [{"class": "tender_sheet", "status": 200, "ms": v} for v in (10, 20, 30, 40, 400)]
        budgets = {"paths": [{"name": "tender_sheet", "p50_us": 100000, "p90_us": 250000}]}
        row = s.score_timings(reqs, budgets)[0]
        self.assertEqual(row["p50_ms"], 30)
        self.assertEqual(row["samples"], 5)
        self.assertFalse(row["within"])  # p90 284 ms > 250
        self.assertEqual(s.percentile([], 0.5), None)


class Helpers(unittest.TestCase):
    def test_award_lines_base_only(self):
        table = {"items": [{"key": "stage:a", "label": "A", "base": True}, {"key": "opt:d", "label": "Delivery", "base": False},
                           {"key": "rate:x", "label": "Rate", "base": True, "kind": "rate"}]}
        col = {"cells": {"stage:a": {"state": "priced", "amount": "100"}, "opt:d": {"state": "priced", "amount": "50"},
                         "rate:x": {"state": "priced", "amount": "1"}}}
        self.assertEqual([l["item_keys"] for l in t.award_lines(table, col, True)], [["stage:a"]])
        stages = {"award_stages": [{"id": "q1", "label": "Design development"}, {"id": "q2", "label": "Delivery option"}]}
        self.assertEqual([l["quote_ids"] for l in t.award_lines({}, stages, True)], [["q1"]])

    def test_find_share(self):
        self.assertEqual(t.find_share({"share": "5c7f4a6a-f427-4f5a-aea4-683735222686"}), "5c7f4a6a-f427-4f5a-aea4-683735222686")

    def test_pdf(self):
        pdf = pdfmini.markdown_to_pdf("# Tender\n\n| Item | Amount |\n|---|---|\n| Site works | $72,300 |\n\nText (with brackets).")
        self.assertTrue(pdf.startswith(b"%PDF-1.4"))
        self.assertIn(b"(Site works) Tj", pdf)
        self.assertIn(b"($72,300) Tj", pdf)
        self.assertIn(b"\\(with brackets\\)", pdf)
        self.assertTrue(pdf.rstrip().endswith(b"%%EOF"))


OWN = {"key": "own.x", "title": "Landscaping Works", "firms": [
    {"role": "A", "firm": "Verdance", "email": "a@v.example", "timing": "on time", "lodgement": "own/a.md", "total_ex_gst_cents": 14873000},
    {"role": "C", "firm": "Tallow", "email": "c@t.example", "timing": "late", "lodgement": "own/c.md", "total_ex_gst_cents": 13986000}]}


class OwnDocument(unittest.TestCase):
    def probe(self, **kw):
        e = {"kind": "download_probe", "package": "own.x", "role": "A", "frozen": ["r", "d1"], "listed": ["r", "d1"],
             "files": {"r": {"status": 200}, "d1": {"status": 200}}, "zip_status": 200, "zip_files": ["r.pdf", "d1.md"],
             "request_first": True, "request_sha_matches": True, "probes": {"other": {"status": 404}}}
        e.update(kw)
        return e

    def test_frozen_list(self):
        self.assertEqual(s.inv_own_frozen_list([self.probe()], OWN)["result"], "pass")
        self.assertEqual(s.inv_own_frozen_list([self.probe(probes={"other": {"status": 200}})], OWN)["result"], "fail")
        self.assertEqual(s.inv_own_frozen_list([self.probe(listed=["r", "d1", "d2"])], OWN)["result"], "fail")
        late = {"kind": "add_after_release", "package": "own.x", "document": "n", "patch_list": 200, "patch_request": 409, "listed_after": ["n"]}
        self.assertEqual(s.inv_own_frozen_list([self.probe(), late], OWN)["result"], "fail")
        self.assertEqual(s.inv_own_frozen_list([], OWN)["result"], "not_run")

    def test_not_commercial(self):
        ok = {"kind": "own_check", "package": "own.x", "step": "before-release", "doc_kind": "contract", "as_column": [], "as_earlier": [], "blockers": []}
        self.assertEqual(s.inv_own_not_commercial([ok], OWN)["result"], "pass")
        bad = dict(ok, doc_kind="commercial", blockers=["x.pdf is a fee proposal, quote, tender, invoice or claim. It is never sent"])
        self.assertEqual(s.inv_own_not_commercial([bad, ok], OWN)["result"], "fail")
        # Jev read it as commercial, but nothing blocks: the tender's own document is not a price (F62).
        self.assertEqual(s.inv_own_not_commercial([dict(ok, doc_kind="commercial")], OWN)["result"], "pass")
        read = dict(ok, blockers=["SiteWise read x.pdf as a quote or tender; if it isn't, correct its kind in Documents, or take it off the list."])
        self.assertEqual(s.inv_own_not_commercial([read], OWN)["result"], "fail")
        self.assertEqual(s.inv_own_not_commercial([dict(ok, as_earlier=[{"status": "not_proposal"}])], OWN)["result"], "pass")

    def test_sealed(self):
        sweeps = [{"tag": "held-x", "hits": [], "served_bytes": []},
                  {"tag": "after-closing", "hits": [{"figure": "own.x A total 14873000"}], "served_bytes": []}]
        receipt = [{"firm_name": "Verdance", "late": False, "by_link": True}, {"firm_name": "Tallow", "late": True, "by_link": True}]
        ev = [{"kind": "own_receipt", "package": "own.x", "receipt": receipt}]
        self.assertEqual(s.inv_own_sealed(sweeps, ev, OWN, {})["result"], "pass")
        sweeps[0]["hits"] = [{"figure": "own.x C total 13986000"}]
        self.assertEqual(s.inv_own_sealed(sweeps, ev, OWN, {})["result"], "fail")


if __name__ == "__main__":
    unittest.main()
