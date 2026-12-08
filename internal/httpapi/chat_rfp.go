package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"sitewise/internal/rfp"
	"sitewise/internal/store"
)

// The rfp read area: what the model reads to tailor an RFP or RFT
// (docs/plans/2026-12-08-work-runs.md, section 7). Every line names the
// exact settings key reports.rfp_set takes, the value SiteWise resolves
// now, and whose it is: SiteWise's standard, the PM's, or SiteWise's
// tailored change still to check. It reads the store's own resolution of
// the draft and calls neither Jev nor the model.

func readRFPArea(ctx context.Context, d Deps, who opActor, project, part string, r *reader) error {
	list, err := d.Store.ListRFPs(ctx, who.OrgID, project)
	if err != nil {
		return err
	}
	if strings.TrimSpace(part) == "" {
		return listRFPs(list, r)
	}
	ref := strings.ToLower(strings.TrimSpace(part))
	var match []store.RFPSummary
	for _, x := range list {
		if x.ReportID == ref || x.PackageID == ref || len(ref) >= 6 && (strings.HasPrefix(x.ReportID, ref) || strings.HasPrefix(x.PackageID, ref)) {
			match = append(match, x)
		}
	}
	switch {
	case len(match) == 0:
		return refuse("part", "There is no RFP or RFT with id %q here. Read rfp with no part to list them.", part)
	case len(match) > 1:
		return refuse("part", "The id %q matches more than one RFP or RFT; use its report id.", part)
	}
	read, err := d.Store.ReadRFP(ctx, who.OrgID, match[0].ReportID)
	if err != nil {
		return err
	}
	return printRFP(read, r)
}

func listRFPs(list []store.RFPSummary, r *reader) error {
	if len(list) == 0 {
		r.line("This project has no RFP or RFT yet. One is made on Procurement (create RFP on a package).")
		return nil
	}
	r.line("RFPs and RFTs: report id | title | package id | draft | last issue | tailored.")
	for _, x := range list {
		draft := "no draft"
		if x.Draft > 0 {
			draft = fmt.Sprintf("draft %d", x.Draft)
		}
		issued := "never issued"
		if x.Issued > 0 {
			issued = fmt.Sprintf("issue %d", x.Issued)
		}
		tailored := "not tailored"
		switch {
		case x.Drafted > 0:
			tailored = fmt.Sprintf("tailored, %d to check", x.Drafted)
		case x.Tailored:
			tailored = "tailored, all checked"
		}
		r.line("  %s| %s | %s| %s | %s | %s", r.id(x.ReportID), x.Title, r.id(x.PackageID), draft, issued, tailored)
	}
	r.line("Read one with part set to its report id: every stage, line, term, allowance, field and position under its settings key.")
	return nil
}

// rfpMark says whose a setting is: "" for SiteWise's standard.
func rfpMark(settings rfp.Settings, key string) string {
	s, ok := settings[key]
	if !ok {
		return ""
	}
	if m, drafted := s.Drafted(); drafted {
		out := " [SiteWise's change, to check: " + m.Source
		if m.Doubt != "" {
			out += "; second reader: " + m.Doubt
		}
		return out + "]"
	}
	if s.Tailored() {
		return " [PM kept SiteWise's change]"
	}
	return " [PM]"
}

func quoteText(s string) string {
	raw, _ := json.Marshal(s)
	return string(raw)
}

func printRFP(read store.RFPRead, r *reader) error {
	rep := read.Report
	if read.DraftVersion == 0 {
		r.line("%s (%s) has no draft. It is made or updated on its screen.", rep.Title, strings.TrimSuffix(reportRef(r, rep.ID), ", "))
		return nil
	}
	set := read.Settings
	mark := func(key string) string { return rfpMark(set, key) }
	status := fmt.Sprintf("tailored, %d to check", read.Drafted)
	if !read.Tailored {
		status = "not tailored"
	} else if read.Drafted == 0 {
		status = "tailored, all checked"
	}
	r.line("%s (%sdraft %d): %s.", rep.Title, reportRef(r, rep.ID), read.Draft, status)
	r.line("Marks: [PM] the PM set it, never change it. [SiteWise's change, to check: source] yours, orange until the PM keeps it; you may change it again. [PM kept SiteWise's change] the PM's now. No mark: SiteWise's standard. Change a key with reports.rfp_set; take your change off with reports.rfp_clear.")
	if len(read.Members) > 0 {
		r.line("A combined engagement: each discipline's own stages, lines and services are set on its member's report; read each by its report id. Shared settings (terms, page-one fields) are set on this report.")
		for _, m := range read.Members {
			r.line("  member %s| %s", r.id(m.ReportID), m.Title)
		}
		for key := range set {
			if m := mark(key); m != "" && key != rfp.TransmittalSetting {
				r.line("  %s = %s%s", key, compactJSON(set[key].Value), m)
			}
		}
		r.line("Pages: a combined engagement is checked against its limit at issue.")
		return nil
	}
	res := read.Resolved
	if read.Fit != nil {
		fits := "fits"
		if !read.Fit.Fits {
			fits = "over the limit: issue is refused until it fits"
		}
		r.line("Pages: %d of %d allowed (aim for %g); %s. Never shorten text or drop scope to fit.", read.Fit.Pages, read.Fit.Limit, read.Fit.Target, fits)
	}
	r.line("Rules: %s, version %d, %s.", res.Discipline, res.Version, res.Status)
	r.line("scale = %s (%s)%s", res.Scale, res.ScaleSource, mark("scale"))
	r.line("boundary:range = {\"start\":%q,\"end\":%q} (%s)%s", res.Boundary.Start, res.Boundary.End, res.Boundary.Source, mark("boundary:range"))
	var parts []string
	for _, p := range res.Parts {
		parts = append(parts, p.ID)
	}
	var all []string
	for _, p := range res.AllParts {
		all = append(all, p.ID+" "+p.Label)
	}
	r.line("parts:affected = %s; the project's parts: %s%s", compactJSON(mustJSON(parts)), strings.Join(all, "; "), mark("parts:affected"))

	r.line("Stages: stage:<key> takes include, option, exclude, done or ask.")
	for _, s := range res.Stages {
		locked := ""
		if s.Locked {
			locked = ", locked"
		}
		r.line("  stage:%s | %s | %s (%s%s)%s", s.Key, s.Name, s.State, s.Source, locked, mark("stage:"+s.Key))
		for _, l := range s.Lines {
			if l.Custom {
				continue
			}
			if res.ScopeByStage {
				r.line("    line:%s.%s = %s%s | wording:%s.%s = %s%s", s.Key, l.Key, l.Value, mark("line:"+s.Key+"."+l.Key), s.Key, l.Key, quoteText(l.Text), mark("wording:"+s.Key+"."+l.Key))
			} else {
				r.line("    %s %s", l.Value, quoteText(l.Text))
			}
		}
		if res.ScopeByStage {
			own := []string{}
			for _, l := range s.Lines {
				if l.Custom {
					own = append(own, fmt.Sprintf(`{"id":%q,"text":%s,"value":%q}`, l.Key, quoteText(l.Text), l.Value))
				}
			}
			if len(own) > 0 {
				r.line("    custom:%s = [%s]%s", s.Key, strings.Join(own, ","), mark("custom:"+s.Key))
			}
		}
	}
	if res.ScopeByStage {
		r.line("  Lines: line:<stage>.<line> takes I, X or D (deleted); wording:<stage>.<line> rewords it (one line, at most 300 characters, no braces); custom:<stage> is the whole list of the stage's own lines, each {id, text, value I or X}, at most 40; a new line's id is u then 1 to 15 lower-case letters or digits (u1, ucivil).")
	}
	if len(res.Elements) > 0 {
		r.line("Elements: element:<key> takes include, option, exclude or ask.")
		for _, e := range res.Elements {
			r.line("  element:%s | %s %s | %s (%s)%s", e.Key, e.Code, e.Name, e.State, e.Source, mark("element:"+e.Key))
		}
	}
	if len(res.Allowances) > 0 {
		r.line("Allowances: allowance:<key> takes a count as text.")
		for _, a := range res.Allowances {
			value := a.Value
			if value == "" {
				value = "blank (blocks issue)"
			}
			r.line("  allowance:%s | %s | %s (%s)%s", a.Key, a.Label, value, a.Source, mark("allowance:"+a.Key))
		}
	}
	values := "I, O, X or ask"
	if res.ScopeByStage {
		values += ", or D to delete it from this RFP; wording:position.<key> rewords it"
	}
	r.line("Services: position:<key> takes %s; responsible:<key> names who does it (at most 120 characters).", values)
	for _, p := range res.Scope {
		extra := ""
		if p.Stage != "" {
			extra = ", stage " + p.Stage
		}
		if p.Inactive {
			extra += ", not applicable now"
		}
		if p.Party != "" {
			extra += ", by " + p.Party
		}
		wording := ""
		if res.ScopeByStage {
			wording = mark("wording:position." + p.Key)
		}
		r.line("  position:%s | %s | %s (%s%s)%s%s%s", p.Key, p.Label, p.Value, p.Source, extra, mark("position:"+p.Key), mark("responsible:"+p.Key), wording)
	}
	r.line("Terms: term:<key> = D deletes one; wording:terms.<key> rewords it (one line, at most 600 characters, keeping only its own {field:x} slots); custom:terms is the whole list of the PM's own terms, each {id, text, value I}, at most 20, ids as for a stage's own lines.")
	own := []string{}
	for _, t := range res.Terms {
		if t.Custom {
			own = append(own, fmt.Sprintf(`{"id":%q,"text":%s,"value":"I"}`, t.Key, quoteText(t.Text)))
			continue
		}
		held := ""
		if t.Held {
			held = " (held: a blank to fill)"
		}
		words := t.Template
		if words == "" {
			words = t.Text
		}
		r.line("  term:%s%s | %s%s%s", t.Key, mark("term:"+t.Key), quoteText(words), held, mark("wording:terms."+t.Key))
	}
	if len(own) > 0 {
		r.line("  custom:terms = [%s]%s", strings.Join(own, ","), mark(rfp.CustomTerms))
	}
	if len(read.Fields) > 0 {
		r.line("Fields: field:<key> takes text (a date as YYYY-MM-DD, a number as digits).")
		for _, f := range read.Fields {
			v := res.Fields[f.Key]
			value := v.Value
			if value == "" {
				value = "blank"
			}
			r.line("  field:%s | %s | %s | %s (%s)%s", f.Key, f.Label, f.Kind, quoteText(value), v.Source, mark("field:"+f.Key))
		}
	}
	if len(res.Weights) > 0 {
		r.line("Weights: weight:<key> takes a whole number 0 to 100.")
		for _, w := range res.Weights {
			r.line("  weight:%s | %s | %d (%s)%s", w.Key, w.Label, w.Value, w.Source, mark("weight:"+w.Key))
		}
	}
	if blocking := res.Blocking(); len(blocking) > 0 {
		r.line("Before issue, blocking:")
		for _, c := range blocking {
			r.line("  %s: %s", c.Label, c.Text)
		}
	}
	if len(res.Orphans) > 0 {
		r.line("Settings the rules no longer use: %s.", strings.Join(res.Orphans, ", "))
	}
	return nil
}

// reportRef is "report <short id>, " for the model, nothing in the plain form.
func reportRef(r *reader, id string) string {
	if short := strings.TrimSpace(r.id(id)); short != "" {
		return "report " + short + ", "
	}
	return ""
}

func mustJSON(v any) json.RawMessage {
	raw, _ := json.Marshal(v)
	return raw
}

func compactJSON(raw json.RawMessage) string {
	if len(raw) == 0 {
		return "null"
	}
	return string(raw)
}
