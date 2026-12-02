package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"sitewise/internal/delivery"
	"sitewise/internal/export"
	"sitewise/internal/invoices"
	"sitewise/internal/store"
)

// One register item as a PDF
// (docs/plans/2026-12-02-correspondence-remaining-slices.md, step C): its
// particulars, its words, its standing result and every response, in the
// house style. It reads saved records only; nothing here calls Jev or the
// model, and every date and figure is the record's own.

// getDeliveryExport is GET /projects/{id}/delivery/{item}/export?format=pdf.
func getDeliveryExport(w http.ResponseWriter, r *http.Request, deps Deps) {
	session, ok := deliverySession(w, r, deps, false)
	if !ok {
		return
	}
	if f := r.URL.Query().Get("format"); f != "" && f != "pdf" {
		http.Error(w, "format must be pdf", http.StatusBadRequest)
		return
	}
	project, err := deps.Store.GetProject(r.Context(), session.OrgID, r.PathValue("id"))
	if err != nil {
		deliveryError(w, err)
		return
	}
	view, err := deps.Store.ReadRegister(r.Context(), session.OrgID, r.PathValue("id"), store.RegisterQuery{}, todaySydney())
	if err != nil {
		deliveryError(w, err)
		return
	}
	for _, it := range view.Items {
		if it.ID == r.PathValue("item") {
			writeItemPDF(w, it, project.Name, view.Today)
			return
		}
	}
	http.Error(w, "not found", http.StatusNotFound)
}

// writeItemPDF prints one item and sends it as a download.
func writeItemPDF(w http.ResponseWriter, it delivery.Item, project, today string) {
	body, err := export.PDF(itemDoc(it, project, today))
	if errors.Is(err, export.ErrContent) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "export_content", "message": err.Error()})
		return
	}
	if err != nil {
		http.Error(w, "export failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="`+safeFileName(itemLabel(it)+" "+it.Title)+`.pdf"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}

// itemLabel is "EOT-4", or the kind's name for a row with no number.
func itemLabel(it delivery.Item) string {
	if it.Number != nil {
		if l := delivery.Label(it.Kind, *it.Number); l != "" {
			return l
		}
	}
	if w := kindWords[it.Kind]; w != "" {
		return w
	}
	return it.Kind
}

// itemDoc lays one item out for print.
func itemDoc(it delivery.Item, project, today string) export.Doc {
	var d struct {
		Direction    string  `json:"direction"`
		Ref          string  `json:"ref"`
		RaisedBy     string  `json:"raised_by"`
		RaisedOn     *string `json:"raised_on"`
		ReceivedOn   *string `json:"received_on"`
		DelayFrom    *string `json:"delay_from"`
		DelayTo      *string `json:"delay_to"`
		DaysClaimed  *int    `json:"days_claimed"`
		ClaimedCents *int64  `json:"claimed_cents"`
		Question     string  `json:"question"`
		Cause        string  `json:"cause"`
		Body         string  `json:"body"`
		Description  string  `json:"description"`
		Answer       string  `json:"answer"`
	}
	d.Direction = delivery.DirectionIn
	_ = json.Unmarshal(it.Details, &d)
	raised := d.Direction == delivery.DirectionOut
	var lines []string
	add := func(label, value string) {
		if strings.TrimSpace(value) != "" {
			lines = append(lines, label+": "+value)
		}
	}
	date := func(p *string) string {
		if p == nil {
			return ""
		}
		return longDate(*p)
	}
	add("Project", project)
	add("Type", kindWords[it.Kind])
	add("Status", statusLine(it))
	if raised {
		add("Raised by", "Us")
		add("To", it.OwnerText)
		add("Lodged", date(d.ReceivedOn))
	} else {
		add("From", d.RaisedBy)
		add("Received", date(d.ReceivedOn))
	}
	add("Raised", date(d.RaisedOn))
	add("Their ref", d.Ref)
	if it.TargetDate != nil {
		basis := map[string]string{"default": " (SiteWise's default period; check your contract)", "project": " (the project's period)", "typed": " (typed)"}[it.DueBasis]
		add("Response due", longDate(*it.TargetDate)+basis)
	}
	if it.LateDays != nil && *it.LateDays > 0 {
		add("Late", fmt.Sprintf("%d days past the response date as at %s", *it.LateDays, longDate(today)))
	}
	add("Delay from", date(d.DelayFrom))
	add("Delay to", date(d.DelayTo))
	if d.DaysClaimed != nil {
		add("Days claimed", fmt.Sprint(*d.DaysClaimed))
	}
	if d.ClaimedCents != nil {
		add("Amount claimed", "$"+invoices.FormatCents(*d.ClaimedCents))
	}
	doc := export.Doc{Title: strings.TrimSpace(itemLabel(it) + " " + it.Title), Subtitle: project, Date: today,
		Sections: []export.Section{{Title: "Particulars", Blocks: []export.Block{{Text: strings.Join(lines, "\n")}}}}}
	section := func(title, text string) {
		if strings.TrimSpace(text) != "" {
			doc.Sections = append(doc.Sections, export.Section{Title: title, Blocks: []export.Block{{Text: text}}})
		}
	}
	section(map[string]string{"rfi": "Question", delivery.KindLetter: "Letter", delivery.KindInstruction: "Instruction", delivery.KindDelayNotice: "Notice"}[it.Kind], d.Question+d.Body)
	section("Claim", d.Cause+d.Description)
	section("Answer", d.Answer)
	if words, reasons := standingWords(it); words != "" {
		section("Result", strings.TrimSpace(words+"\n"+reasons))
	}
	if len(it.Messages) > 0 {
		rows := make([]export.Row, 0, len(it.Messages))
		for _, m := range it.Messages {
			who := m.Author
			if m.RecordedFor != "" {
				who = m.RecordedFor + " (recorded by " + m.Author + ")"
			}
			text := m.Body
			if m.Formal {
				mark := "Result: " + messageResultWords(it, m)
				if m.Superseded {
					mark += " (superseded)"
				}
				text = strings.TrimSpace(mark + "\n" + text)
			}
			if len(m.To) > 0 {
				text = "To " + strings.Join(m.To, ", ") + "\n" + text
			}
			rows = append(rows, export.Row{Cells: []export.Cell{{Runs: []export.Run{{Text: stampSydney(m.At)}}}, {Runs: []export.Run{{Text: who}}}, {Runs: []export.Run{{Text: text}}}}})
		}
		doc.Sections = append(doc.Sections, export.Section{Title: "Responses", Blocks: []export.Block{{Table: &export.Table{
			Columns: []export.Column{{Share: 0.22}, {Share: 0.23}, {Share: 0.55}},
			Head:    []export.Cell{{Runs: []export.Run{{Text: "When", Bold: true}}, Head: true}, {Runs: []export.Run{{Text: "From", Bold: true}}, Head: true}, {Runs: []export.Run{{Text: "Response", Bold: true}}, Head: true}},
			Rows:    rows,
		}}}})
	}
	return doc
}

// statusLine is the status and who holds the item, as the list shows them.
func statusLine(it delivery.Item) string {
	s := strings.ReplaceAll(it.Status, "_", " ")
	if s != "" {
		s = strings.ToUpper(s[:1]) + s[1:]
	}
	if it.With != "" {
		who := it.With
		if who == "You" {
			who = "us"
		}
		s += ", with " + who
	}
	return s
}

// standingWords are the item's standing result in words, and its reasons.
func standingWords(it delivery.Item) (string, string) {
	switch it.Kind {
	case delivery.KindEOTClaim:
		e := delivery.EOT(it.Content)
		if e.Result == nil {
			return "", ""
		}
		return eotWords(e.Result, e.DaysClaimed), e.Result.Reasons
	case delivery.KindVariationClaim:
		v := delivery.VariationClaim(it.Content)
		if v.Result == nil {
			return "", ""
		}
		return variationWords(v.Result), v.Result.Reasons
	}
	return "", ""
}

func eotWords(r *delivery.EOTResult, claimed *int) string {
	switch r.Outcome {
	case delivery.OutcomeRejected:
		return "Rejected"
	case delivery.OutcomeMoreInfo:
		return "More information asked for"
	}
	n := 0
	if r.DaysGranted != nil {
		n = *r.DaysGranted
	}
	if claimed != nil {
		return fmt.Sprintf("%d of %d days granted", n, *claimed)
	}
	if n == 1 {
		return "1 day granted"
	}
	return fmt.Sprintf("%d days granted", n)
}

func variationWords(r *delivery.VariationResult) string {
	switch r.Outcome {
	case delivery.OutcomeRejected:
		return "Rejected"
	case delivery.OutcomeMoreInfo:
		return "More information asked for"
	}
	words := "Approved"
	if r.ApprovedCents != nil {
		words += " at $" + invoices.FormatCents(*r.ApprovedCents)
	}
	switch {
	case r.Held:
		words += ", waiting for the principal's approval"
	case r.ApprovedBy != "":
		words += "; the principal's approval recorded by " + r.ApprovedBy
	}
	return words
}

// messageResultWords are what one formal response decided.
func messageResultWords(it delivery.Item, m delivery.Message) string {
	switch it.Kind {
	case delivery.KindEOTClaim:
		var r delivery.EOTResult
		if json.Unmarshal(m.Result, &r) == nil {
			return eotWords(&r, delivery.EOT(it.Content).DaysClaimed)
		}
	case delivery.KindVariationClaim:
		var r delivery.VariationResult
		if json.Unmarshal(m.Result, &r) == nil {
			return variationWords(&r)
		}
	}
	var r struct {
		Outcome string `json:"outcome"`
	}
	_ = json.Unmarshal(m.Result, &r)
	if r.Outcome == delivery.OutcomeMoreInfo {
		return "More information asked for"
	}
	return "Answered"
}

// longDate is "Monday 21 December 2026" from YYYY-MM-DD; the text as given
// when it is not a date.
func longDate(day string) string {
	t, err := time.Parse("2006-01-02", day)
	if err != nil {
		return day
	}
	return t.Format("Monday 2 January 2006")
}

// stampSydney is an instant as "3:46 pm, Monday 23 November 2026" in Sydney.
func stampSydney(at string) string {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return at
	}
	return t.In(sydneyLocation()).Format("3:04 pm, Monday 2 January 2006")
}
