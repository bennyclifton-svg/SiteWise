package httpapi

import (
	"context"
	"fmt"
	"strings"
	"time"

	"sitewise/internal/procurement"
	"sitewise/internal/reports"
	"sitewise/internal/store"
)

// Operations for write routes that were waiting in pendingOperation. Each
// is a plain forward to the screen's own handler, so it validates and
// writes exactly as the screen does. Undo is true only where every table
// the route writes is in the change log (store/change_undo.go captured):
// a draft addendum is a row of reports, so its edit and discard undo; a
// package stage (package_stages) and a firm's address (firms) are not
// captured, so those wait for the PM's click.
var pendingForwards = []forward{
	{Name: "procurement.edit_stage", About: "Rename one stage of a package, or take it off the package (retire) or put it back. The stages are the package's own, as its Stages list shows them; Program's stages are changed in Program.",
		Fields: `package (id or title); stage (the stage's label as the package shows it, or its id); label (the new label); retired (true takes it off the package, false puts it back)`,
		Route:  "PATCH /projects/{id}/packages/{pkg}/stages/{stage}",
		Send:   sendEditStage, Card: forwardCard(sendEditStage),
		Done: func(f map[string]any) string { return fieldText(f, "_done") }},
	{Name: "procurement.firm_email", About: "Set or correct the address a firm invited to a package's tender is sent its link and mail at, or clear it. Only an address the PM gave; never one guessed from the firm's name.",
		Fields: `package (id or title); firm (its name as the package shows it); email (the address the PM gave; "" clears it)`,
		Route:  "PUT /projects/{id}/procurement/packages/{pkg}/invitations/{firm}/email",
		Send:   sendFirmEmail, Card: forwardCard(sendFirmEmail),
		Done: func(f map[string]any) string { return fieldText(f, "_done") }},
	{Name: "procurement.edit_addendum", Undo: true,
		About:   "Change a package's draft addendum before it is issued: replace its answers, replace its documents, or change or take off the closing it sets. procurement.draft_addendum adds to a draft; this one replaces what it names. An issued addendum is never changed.",
		Fields:  `package (id or title); answers (the whole list the draft should hold, each {question, answer}; an answer whose question is unchanged keeps the tender query it answers; leave out to keep them); documents (the whole list of document ids from documents; leave out to keep them); closes_on (YYYY-MM-DD as the PM said it, or "none" to take the draft's new closing off); closes_time (HH:MM, 24-hour, Sydney; leave it out when the PM gave no time)`,
		Figures: map[string]string{"closes_on": "date", "closes_time": "time"},
		Route:   "PATCH /projects/{id}/packages/{pkg}/tender/addenda/{rep}",
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			p, s, err := addendumDraftOf(ctx, d, who, project, f)
			if err != nil {
				return sent{}, err
			}
			a := s.AddendumDraft
			body := map[string]any{"version": a.Version}
			if list, ok := f["answers"].([]any); ok {
				answers := make([]reports.AddendumAnswer, 0, len(list))
				for _, v := range list {
					m, _ := v.(map[string]any)
					q, ans := fieldText(m, "question"), fieldText(m, "answer")
					if q == "" || ans == "" {
						return sent{}, refuse("answers", "Give each answer its question and its answer.")
					}
					one := reports.AddendumAnswer{Question: q, Answer: ans}
					for _, old := range a.Answers {
						if old.QueryID != "" && strings.EqualFold(strings.TrimSpace(old.Question), q) {
							one.QueryID = old.QueryID
						}
					}
					answers = append(answers, one)
				}
				body["answers"] = answers
			}
			if refs, ok := f["documents"].([]any); ok {
				ids := make([]string, 0, len(refs))
				if len(refs) > 0 {
					views, err := chatDocumentViews(ctx, d, who.OrgID, project)
					if err != nil {
						return sent{}, err
					}
					for _, r := range refs {
						ref, _ := r.(string)
						v, err := byRef(views, func(v store.DocumentView) string { return v.ID }, ref, "document")
						if err != nil {
							return sent{}, err
						}
						ids = append(ids, v.ID)
					}
				}
				body["document_ids"] = ids
			}
			switch on := fieldText(f, "closes_on"); {
			case strings.EqualFold(on, "none"):
				body["closes_on"] = nil
			case on != "":
				at := fieldText(f, "closes_time")
				if at == "" {
					// A new date with no time keeps the time of day the
					// draft or the tender has, not SiteWise's 5:00 pm.
					for _, c := range []*time.Time{a.ClosesAt, s.Tender.ClosesAt} {
						if c != nil {
							at = c.In(store.SydneyLocation()).Format("15:04")
							break
						}
					}
				}
				body["closes_on"], body["closes_time"] = on, at
			}
			if len(body) == 1 {
				return sent{}, refuse("answers", "Name what to change on the draft: its answers, its documents or its closing.")
			}
			f["_title"] = p.Title
			return sent{Path: map[string]string{"pkg": p.ID, "rep": a.ReportID}, Body: body}, nil
		},
		Done: func(f map[string]any) string {
			return "Changed the draft addendum for " + fieldText(f, "_title") + ". It is not issued: press Issue in the Add addendum dialog."
		}},
	{Name: "procurement.discard_addendum", Undo: true, About: "Throw away a package's draft addendum, which was never issued. An issued addendum is never removed.",
		Fields: `package (id or title)`,
		Route:  "DELETE /projects/{id}/packages/{pkg}/tender/addenda/{rep}",
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			p, s, err := addendumDraftOf(ctx, d, who, project, f)
			if err != nil {
				return sent{}, err
			}
			f["_title"] = p.Title
			return sent{Path: map[string]string{"pkg": p.ID, "rep": s.AddendumDraft.ReportID}}, nil
		},
		Done: func(f map[string]any) string {
			return "Discarded the draft addendum for " + fieldText(f, "_title") + "."
		}},
}

// packageStage finds one of a package's stages by its id or its label.
func packageStage(p procurement.Package, ref string) (procurement.Stage, error) {
	ref = strings.TrimSpace(ref)
	var labels []string
	for _, s := range p.Stages {
		if s.ID == ref || strings.EqualFold(s.Label, ref) {
			return s, nil
		}
		labels = append(labels, s.Label)
	}
	if ref == "" {
		return procurement.Stage{}, refuse("stage", "Name the stage of %s: %s.", p.Title, strings.Join(labels, ", "))
	}
	return procurement.Stage{}, refuse("stage", "%s has no stage %q. Its stages: %s.", p.Title, ref, strings.Join(labels, ", "))
}

// addendumDraftOf is the package's open draft addendum. Unlike Issue's
// check it does not refuse wording that names a firm: changing the draft
// is how that wording is fixed.
func addendumDraftOf(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (procurement.Package, store.TenderSheet, error) {
	p, err := pkgOf(ctx, d, who, project, f)
	if err != nil {
		return p, store.TenderSheet{}, err
	}
	s, err := d.Store.ReadTenderSheet(ctx, who.OrgID, project, p.ID, time.Now())
	if err != nil {
		return p, s, err
	}
	if s.AddendumDraft == nil {
		return p, s, refuse("package", "%s has no draft addendum.", p.Title)
	}
	return p, s, nil
}

// forwardCard is a forward's card check from its Send: the card is refused
// for what the click would be refused for (a stage or firm the package
// does not have), and otherwise says what the click will do.
func forwardCard(send func(context.Context, Deps, opActor, string, map[string]any) (sent, error)) func(context.Context, Deps, opActor, string, map[string]any) (string, error) {
	return func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (string, error) {
		if _, err := send(ctx, d, who, project, f); err != nil {
			return "", err
		}
		return fieldText(f, "_card"), nil
	}
}

func sendEditStage(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
	p, err := pkgOf(ctx, d, who, project, f)
	if err != nil {
		return sent{}, err
	}
	s, err := packageStage(p, fieldText(f, "stage"))
	if err != nil {
		return sent{}, err
	}
	body := map[string]any{"version": s.Version}
	if label := fieldText(f, "label"); label != "" {
		body["label"] = label
	}
	if v, ok := f["retired"].(bool); ok {
		body["retired"] = v
	}
	if len(body) == 1 {
		return sent{}, refuse("label", "Name the new label, or say whether the stage comes off (retired true) or goes back (retired false).")
	}
	f["_done"] = fmt.Sprintf("Changed the stage %q on %s.", s.Label, p.Title)
	f["_card"] = stageCard(s.Label, p.Title, body)
	return sent{Path: map[string]string{"pkg": p.ID, "stage": s.ID}, Body: body}, nil
}

func sendFirmEmail(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
	p, err := pkgOf(ctx, d, who, project, f)
	if err != nil {
		return sent{}, err
	}
	id, _, shown, err := firmOn(ctx, d, who, project, p.ID, fieldText(f, "firm"))
	if err != nil {
		return sent{}, err
	}
	email, ok := f["email"].(string)
	if !ok {
		return sent{}, refuse("email", "Give the address the PM named, or \"\" to clear it.")
	}
	email = strings.TrimSpace(email)
	if email == "" {
		f["_done"] = "Cleared " + shown + "'s address on " + p.Title + "."
	} else {
		f["_done"] = "Set " + shown + "'s address on " + p.Title + " to " + email + "."
	}
	f["_card"] = fieldText(f, "_done")
	return sent{Path: map[string]string{"pkg": p.ID, "firm": id}, Body: map[string]any{"email": email}}, nil
}

// stageCard says what the click will do to the stage.
func stageCard(label, pkg string, body map[string]any) string {
	var parts []string
	if to, ok := body["label"].(string); ok {
		parts = append(parts, fmt.Sprintf("rename it %q", to))
	}
	if off, ok := body["retired"].(bool); ok && off {
		parts = append(parts, "take it off the package")
	} else if ok {
		parts = append(parts, "put it back on the package")
	}
	return fmt.Sprintf("Stage %q on %s: %s.", label, pkg, strings.Join(parts, " and "))
}
