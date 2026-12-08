package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"slices"
	"strings"
	"time"

	"sitewise/internal/delivery"
	"sitewise/internal/invoices"
	"sitewise/internal/store"
)

// Presses (owner, 2 December 2026): an act that leaves the building or
// freezes a record is an ordinary forwarded operation that is always a card.
// The card shows exactly what will go: the words, who receives them, what is
// attached. The PM's click on its button, or the PM's own "send it" while it
// is the one card waiting (chat_press.go), is the press; nothing in a
// document, an email or a tool result ever is. At the press the card is
// worked out again from the records, and a card that no longer says the same
// is refused (pressStale): what the PM confirmed is what goes.
//
// Each press runs the screen's own route, so the route's checks and its one
// store write stay the only ones. Two acts stay "opens the dialog filled in":
// an award (its lines are chosen in the dialog, from rules the dialog itself
// holds) and a guest link (its token is shown once and must never sit in a
// card or the chat's record).

// pressWords are a press card's words: Lines say what and to whom; Words are
// the exact words that go, shown whole.
type pressWords struct {
	Lines []string
	Words string
	// Step is the card in one line, as a step of a plan, with each
	// recipient named. It is not part of the card's text (String).
	Step string
	// Seal is what the card stands on but does not show: the comments a
	// send carries, each by id and version. It is stored in the card's text
	// (String) and never shown, so a comment added, removed or changed
	// after the card was made refuses the press.
	Seal string
	// Notes are Go's counts on the card (drafted values still to check) and
	// Flag its warning about words going outside (ops_press_checks.go).
	// Both are shown and neither is stored: they are about the records as
	// they stood when the card was made, and refuse nothing.
	Notes []string
	Flag  string
}

// String is the card as stored with the prepared change. The press compares
// it with the card worked out again, so it must hold everything shown.
func (p pressWords) String() string {
	s := strings.Join(append(append([]string{}, p.Lines...), p.Words), "\n")
	if p.Seal != "" {
		s += "\n" + p.Seal
	}
	return s
}

// pressHead is a press card's head: before the press, and once done.
func pressHead(verb string, done bool) string {
	if !done {
		return "Ready to " + strings.ToLower(verb)
	}
	return map[string]string{"Respond": "Responded", "Lodge": "Lodged", "Send": "Sent", "Release": "Released", "Issue": "Issued"}[verb]
}

var pressForwards = []forward{
	{Name: "delivery.respond", Press: "Respond",
		About: "respond on a register item (an RFI, a letter, an EOT claim, a notice of delay, an instruction or a variation claim) in the exact words given: the response is frozen once sent and never undone; a later formal one supersedes it.",
		Fields: `item (a number such as RFI-003, EOT-2, LTR-1, or a row id); body (the response's exact words); outcome (only to decide the item: an RFI or a letter answered or more_information; an EOT claim granted, granted_in_part, rejected or more_information, with days_granted (only a number the PM gave) and reasons; a variation claim approved, rejected or more_information, with approved (dollars, only an amount the PM gave) and reasons); documents (document ids attached to the response); ` +
			`to, cc (addresses the PM gave, or firms the PM named; leave them out and it goes to whoever raised the item)`,
		Figures: map[string]string{"days_granted": "number", "approved": "money"},
		Route:   "POST /projects/{id}/delivery/{item}/messages",
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			r, err := readResponse(ctx, d, who, project, f)
			if err != nil {
				return sent{}, err
			}
			body := map[string]any{"body": r.body, "to": r.to, "cc": r.cc, "document_ids": r.docIDs()}
			if r.result != nil {
				body["result"], body["version"] = r.result, r.item.Version
			}
			if r.approved != "" {
				body["approved"] = r.approved
			}
			f["_done"] = "Responded on " + itemWords(r.item) + ". The response is frozen."
			return sent{Path: map[string]string{"item": r.item.ID}, Body: body}, nil
		},
		PressCard: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (pressWords, error) {
			r, err := readResponse(ctx, d, who, project, f)
			if err != nil {
				return pressWords{}, err
			}
			if err := noGaps("body", r.body+"\n"+fieldText(f, "reasons")); err != nil {
				return pressWords{}, err
			}
			w := r.card(d.Parties)
			return pressChecks(ctx, d, who, project, w, r.recipients(), r.body+"\n"+fieldText(f, "reasons"), r.item), nil
		},
		Done: func(f map[string]any) string { return fieldText(f, "_done") }},
	{Name: "delivery.lodge", Press: "Lodge",
		About:  "lodge a register item with people outside the organisation: each outside address is mailed one link to read it, and the item's words are frozen.",
		Fields: `item (a number such as EOT-2, or a row id); to, cc (addresses the PM gave, or firms the PM named; the whole list, replacing who it is addressed to); responder (one address whose reply decides an item the PM raised)`,
		Route:  "PUT /projects/{id}/delivery/{item}/addressees",
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			it, a, err := readLodging(ctx, d, who, project, f)
			if err != nil {
				return sent{}, err
			}
			f["_done"] = "Lodged " + itemWords(it) + "; each outside address is sent its link."
			return sent{Path: map[string]string{"item": it.ID}, Body: map[string]any{"to": a.To, "cc": a.Cc, "responder": a.Responder, "notify": true}}, nil
		},
		PressCard: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (pressWords, error) {
			it, a, err := readLodging(ctx, d, who, project, f)
			if err != nil {
				return pressWords{}, err
			}
			// The item's own words are what is frozen and read: fill them
			// with delivery.edit first.
			if err := noGaps("item", itemText(it)); err != nil {
				return pressWords{}, err
			}
			lines := []string{itemWords(it) + " (" + it.Status + ")"}
			lines = append(lines, addressLines(a.To, a.Cc)...)
			if a.Responder != "" {
				lines = append(lines, "Responder: "+a.Responder)
			}
			lines = append(lines, "Each address outside your organisation is mailed one link to read the item. Once lodged, its words are frozen.")
			step := "Lodge " + itemWords(it) + " with " + recipientWords(a.To, a.Cc)
			if len(a.To)+len(a.Cc) == 0 {
				step = "Lodge " + itemWords(it) + " with " + a.Responder
			}
			to := append(append([]string{}, a.To...), a.Cc...)
			if a.Responder != "" {
				to = append(to, a.Responder)
			}
			return pressChecks(ctx, d, who, project, pressWords{Lines: lines, Step: step}, to, itemText(it), it), nil
		},
		Done: func(f map[string]any) string { return fieldText(f, "_done") }},
	{Name: "mail.send", Press: "Send",
		About: "send a message from the project's address: documents (each as filed), a reply to a message, an issued report, a claim's issued payment schedule, or an RFI from its sheet. It leaves the building and cannot be taken back.",
		Fields: `to, cc (addresses the PM gave, or firms the PM named); subject (yours to write, short and plain, when the PM gave none); note (the message's exact words: the PM's when given, else yours, written as the PM would sign them); documents (document ids: on a reply that answers from documents, the ones the answer quotes; never the message replied to); reply_to (a message id from read messages: To and the subject follow it when left out); issue (an issued version of the project report, or latest for its latest issue, including one an earlier step of the same request issues);claim (a claim whose payment schedule is issued: To is its parties when left out); ` +
			`rfi (an RFI's number: it goes to the To, Cc and subject saved on it, with its question and transmittal; set those with delivery.edit first); ` +
			`comments (only when the PM asks to send their comments on documents: marked sends each listed document that has unsent comments as a copy of its commented sheets with the comments drawn on, leaving the others out; pack sends every listed document whole, marked up where commented; To is where the documents came from when left out; the comments freeze once sent); ` +
			`track (true only when the PM asks to track a reply: a letter is raised in the Register, linked to the message)`,
		Route: "POST /projects/{id}/transmittals",
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			m, err := readSend(ctx, d, who, project, f)
			if err != nil {
				return sent{}, err
			}
			f["_done"] = "Sent " + quoted(m.subject) + " to " + strings.Join(m.to, ", ") + ". It is in Messages."
			return sent{Body: m.body()}, nil
		},
		PressCard: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (pressWords, error) {
			m, err := readSend(ctx, d, who, project, f)
			if err != nil {
				return pressWords{}, err
			}
			// What it stands on: the RFI it sends, or the items registered
			// from the message it answers.
			if err := noGaps("note", m.subject+"\n"+m.note); err != nil {
				return pressWords{}, err
			}
			var on []delivery.Item
			if m.rfi != "" {
				if it, err := registerItem(ctx, d, who, project, m.rfi); err == nil {
					// An RFI goes with its own words.
					if err := noGaps("rfi", itemText(it)); err != nil {
						return pressWords{}, err
					}
					on = append(on, it)
				}
			}
			on = append(on, itemsOnMessage(ctx, d, who, project, m.replyTo)...)
			return pressChecks(ctx, d, who, project, m.card(), append(append([]string{}, m.to...), m.cc...), m.subject+"\n"+m.note, on...), nil
		},
		Done: func(f map[string]any) string { return fieldText(f, "_done") }},
	{Name: "procurement.release", Press: "Release",
		About:  "release a package's tender: every invited firm not declined is sent the tender and its own link, with the closing and late switch set on the tender (procurement.set_tender sets them first). Release goes once.",
		Fields: `package (id or title)`,
		Route:  "POST /projects/{id}/packages/{pkg}/tender/release",
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			s, _, err := readRelease(ctx, d, who, project, f)
			if err != nil {
				return sent{}, err
			}
			on, at := releaseClosing(s)
			body := map[string]any{"closes_on": nil, "closes_time": at, "accept_late": s.Tender.AcceptLate}
			if on != "" {
				body["closes_on"] = on
			}
			f["_done"] = "Released the tender for " + s.PackageTitle + "; each firm is sent its link."
			return sent{Path: map[string]string{"pkg": s.PackageID}, Body: body}, nil
		},
		PressCard: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (pressWords, error) {
			s, targets, err := readRelease(ctx, d, who, project, f)
			if err != nil {
				return pressWords{}, err
			}
			lines := []string{"Tender: " + s.PackageTitle}
			var firms []string
			for _, t := range targets {
				lines = append(lines, "To: "+addressWords(mail.Address{Name: t.FirmName, Address: t.Email}))
				firms = append(firms, t.FirmName)
			}
			on, at := releaseClosing(s)
			closes := "Closes: no closing date"
			if t, err := store.SydneyClosing(on, at); on != "" && err == nil {
				closes = "Closes: " + store.ClosingWords(t)
			}
			late := "Late tenders: refused after closing"
			if s.Tender.AcceptLate {
				late = "Late tenders: accepted, marked late"
			}
			lines = append(lines, closes, late)
			docs, err := documentLines(ctx, d, who, project, s.Particulars.DocumentIDs)
			if err != nil {
				return pressWords{}, err
			}
			return pressWords{Lines: append(lines, docs...), Step: "Release the tender for " + s.PackageTitle + " to " + strings.Join(firms, ", ")}, nil
		},
		Done: func(f map[string]any) string { return fieldText(f, "_done") }},
	{Name: "procurement.issue_addendum", Press: "Issue",
		About:  "issue a package's draft addendum while it is out to tender: it is frozen and sent to every invited firm not declined. Draft it first with procurement.draft_addendum.",
		Fields: `package (id or title)`,
		Route:  "POST /projects/{id}/packages/{pkg}/tender/addenda/{rep}/issue",
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			s, _, err := readAddendumDraft(ctx, d, who, project, f)
			if err != nil {
				return sent{}, err
			}
			f["_done"] = "Issued the addendum for " + s.PackageTitle + " to every firm not declined."
			// names_checked stays false: the PM's tick that wording naming a
			// firm is safe is given in the dialog, never by chat.
			return sent{Path: map[string]string{"pkg": s.PackageID, "rep": s.AddendumDraft.ReportID}, Body: map[string]any{}}, nil
		},
		PressCard: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (pressWords, error) {
			s, targets, err := readAddendumDraft(ctx, d, who, project, f)
			if err != nil {
				return pressWords{}, err
			}
			a := s.AddendumDraft
			lines := []string{fmt.Sprintf("Addendum %d to %s: %s", len(s.Addenda)+1, s.PackageTitle, a.Contents)}
			var firms []string
			for _, t := range targets {
				lines = append(lines, "To: "+addressWords(mail.Address{Name: t.FirmName, Address: t.Email}))
				firms = append(firms, t.FirmName)
			}
			if a.ClosesAt != nil {
				lines = append(lines, "New closing: "+store.ClosingWords(*a.ClosesAt))
			}
			for _, doc := range a.Documents {
				lines = append(lines, "Document: "+strings.TrimSpace(doc.Number+" "+doc.Title)+revisionWords(doc.Revision))
			}
			var words []string
			for _, q := range a.Answers {
				words = append(words, "Q: "+q.Question+"\nA: "+q.Answer)
			}
			step := fmt.Sprintf("Issue addendum %d for %s to %s", len(s.Addenda)+1, s.PackageTitle, strings.Join(firms, ", "))
			return pressWords{Lines: lines, Words: strings.Join(words, "\n\n"), Step: step}, nil
		},
		Done: func(f map[string]any) string { return fieldText(f, "_done") }},
	{Name: "procurement.close_out", Press: "Send",
		About:  "send a package's close-out letters after award, in SiteWise's wording: the award letter first, then each unsuccessful notice. A letter goes once.",
		Fields: `package (id or title)`,
		Route:  "POST /projects/{id}/packages/{pkg}/tender/close-out",
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			s, letters, err := readCloseOut(ctx, d, who, project, f)
			if err != nil {
				return sent{}, err
			}
			write := make([]store.CloseOutWrite, len(letters))
			for i, l := range letters {
				write[i] = store.CloseOutWrite{FirmID: l.FirmID, Body: l.Body}
			}
			f["_done"] = fmt.Sprintf("Sent %s for %s.", countOf(len(letters), "close-out letter"), s.PackageTitle)
			return sent{Path: map[string]string{"pkg": s.PackageID}, Body: map[string]any{"letters": write}}, nil
		},
		PressCard: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (pressWords, error) {
			s, letters, err := readCloseOut(ctx, d, who, project, f)
			if err != nil {
				return pressWords{}, err
			}
			lines := []string{"Close-out letters for " + s.PackageTitle}
			var words, firms []string
			for _, l := range letters {
				firms = append(firms, l.FirmName)
				what := map[string]string{store.LetterAward: "Award letter", store.LetterUnsuccessful: "Unsuccessful notice"}[l.Kind]
				to := addressWords(mail.Address{Name: l.FirmName, Address: l.Email})
				lines = append(lines, what+" to "+to)
				words = append(words, "To "+to+" · "+l.Subject+"\n"+l.Body)
			}
			step := fmt.Sprintf("Send %s for %s to %s", countOf(len(letters), "close-out letter"), s.PackageTitle, strings.Join(firms, ", "))
			return pressWords{Lines: lines, Words: strings.Join(words, "\n\n"), Step: step}, nil
		},
		Done: func(f map[string]any) string { return fieldText(f, "_done") }},
	{Name: "claims.issue_schedule", Press: "Issue",
		About:  "issue a progress claim's payment schedule: it is frozen as a PDF in the owner's format, every figure SiteWise's. Sending it is mail.send with the claim.",
		Fields: `claim (its number, as PC-3, or its id)`,
		Route:  "POST /projects/{id}/invoices/{inv}/schedule",
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			c, _, err := readSchedule(ctx, d, who, project, f)
			if err != nil {
				return sent{}, err
			}
			f["_done"] = "Issued the payment schedule for claim " + orNone(c.Number) + ". It has not been sent."
			return sent{Path: map[string]string{"inv": c.InvoiceID}}, nil
		},
		PressCard: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (pressWords, error) {
			c, contract, err := readSchedule(ctx, d, who, project, f)
			if err != nil {
				return pressWords{}, err
			}
			fg := c.Figures
			due := dayInWords(c.Schedule.Date)
			if due == "" {
				due = "unknown"
			}
			if c.Schedule.ToCheck {
				due += " (to check)"
			}
			lines := []string{"Payment schedule for claim " + orNone(c.Number) + " · " + contract,
				"Claimed: " + centsOr(fg.ClaimedGross), "Scheduled: " + centsOr(fg.Gross), "Retention: " + centsOr(fg.Retention),
				"Payable: " + centsOr(fg.Payable), "Schedule due: " + due}
			if len(c.Issued) > 0 {
				lines = append(lines, "It was issued before; this issues it again.")
			}
			return pressWords{Lines: lines, Step: "Issue the payment schedule for claim " + orNone(c.Number) + " (payable " + centsOr(fg.Payable) + ")"}, nil
		},
		Done: func(f map[string]any) string { return fieldText(f, "_done") }},
	{Name: "reports.issue", Press: "Issue",
		About:   "issue the project report: its draft is frozen as a PDF. Sending it is mail.send with the issue.",
		Fields:  `reporting_date (only a date the PM gave; today otherwise)`,
		Figures: map[string]string{"reporting_date": "date"},
		Route:   "POST /reports/{r}/issue",
		Send: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (sent, error) {
			r, draft, date, err := readReportIssue(ctx, d, who, project, f)
			if err != nil {
				return sent{}, err
			}
			f["_done"] = "Issued the project report for " + dayInWords(date) + ". It has not been sent."
			return sent{Path: map[string]string{"r": r.ID}, Body: map[string]any{"version": draft.Version, "reporting_date": date, "budget_disclosed": false}}, nil
		},
		PressCard: func(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (pressWords, error) {
			_, draft, date, err := readReportIssue(ctx, d, who, project, f)
			if err != nil {
				return pressWords{}, err
			}
			return pressWords{Lines: []string{fmt.Sprintf("The project report, draft %d (version %d)", draft.Number, draft.Version), "Reporting date: " + dayInWords(date),
				"Frozen as a PDF as it stands; sending it is a separate Send."},
				Step: fmt.Sprintf("Issue the project report, draft %d, dated %s", draft.Number, dayInWords(date))}, nil
		},
		Done: func(f map[string]any) string { return fieldText(f, "_done") }},
}

// itemWords is "RFI-003 Tree protection zone".
func itemWords(it delivery.Item) string {
	if it.Number != nil {
		if l := delivery.Label(it.Kind, *it.Number); l != "" {
			return l + " " + it.Title
		}
	}
	return it.Title
}

// response is one response as it will be sent, read from the records.
type response struct {
	item     delivery.Item
	body     string
	outcome  string
	result   map[string]any // nil for a reply that decides nothing
	approved string
	to, cc   []string
	docs     []store.DocumentView
}

func (r response) docIDs() []string {
	ids := make([]string, len(r.docs))
	for i, v := range r.docs {
		ids[i] = v.ID
	}
	return ids
}

// respondable are the kinds that take responses (store.respondable).
var respondable = []string{"rfi", delivery.KindLetter, delivery.KindEOTClaim, delivery.KindDelayNotice, delivery.KindInstruction, delivery.KindVariationClaim}

func readResponse(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (response, error) {
	var r response
	if err := need(f, "item"); err != nil {
		return r, err
	}
	it, err := registerItem(ctx, d, who, project, fieldText(f, "item"))
	if err != nil {
		return r, err
	}
	if !slices.Contains(respondable, it.Kind) {
		return r, refuse("item", "%s takes no response.", itemWords(it))
	}
	if it.Status == "withdrawn" {
		return r, refuse("item", "%s is withdrawn; it takes no response.", itemWords(it))
	}
	r.item, r.body, r.outcome = it, fieldText(f, "body"), fieldText(f, "outcome")
	if r.body == "" && r.outcome == "" {
		return r, refuse("body", "Give the response's words.")
	}
	if r.outcome != "" {
		r.result = map[string]any{"outcome": r.outcome}
		switch it.Kind {
		case delivery.KindEOTClaim:
			if n, ok := f["days_granted"].(float64); ok {
				r.result["days_granted"] = int(n)
			} else if n, ok := wholeNumber(f["days_granted"]).(int); ok {
				// "3" as text is still three days, not none.
				r.result["days_granted"] = n
			}
			r.result["reasons"] = fieldText(f, "reasons")
		case delivery.KindVariationClaim:
			r.result["reasons"] = fieldText(f, "reasons")
			r.approved = strings.TrimSpace(fmt.Sprint(f["approved"]))
			if f["approved"] == nil {
				r.approved = ""
			}
		}
	}
	for _, key := range []string{"to", "cc"} {
		list, err := bareAddresses(ctx, d, who, key, f[key])
		if err != nil {
			return r, err
		}
		if key == "to" {
			r.to = list
		} else {
			r.cc = list
		}
	}
	if r.docs, err = filedDocuments(ctx, d, who, project, refList(f["documents"])); err != nil {
		return r, err
	}
	return r, nil
}

// recipients are who a response is for: those named, or whoever raised
// the item when nobody is.
func (r response) recipients() []string {
	out := append(append([]string{}, r.to...), r.cc...)
	if len(out) == 0 {
		for _, a := range r.item.Addressees {
			if a.Role == "raiser" {
				out = append(out, a.Email)
			}
		}
	}
	return out
}

// card is the response as the PM confirms it.
func (r response) card(parties bool) pressWords {
	lines := []string{itemWords(r.item) + " (" + r.item.Status + ")"}
	if r.outcome != "" {
		lines = append(lines, "Result: "+outcomeWords(r))
	}
	to, cc := r.to, r.cc
	raisers := false
	if len(to)+len(cc) == 0 {
		for _, a := range r.item.Addressees {
			if a.Role == "raiser" {
				to, raisers = append(to, a.Email), true
			}
		}
	}
	lines = append(lines, addressLines(to, cc)...)
	if raisers {
		lines[len(lines)-1] += " (who raised it)"
	}
	for _, v := range r.docs {
		lines = append(lines, "Document: "+documentName(v)+revisionWords(v.Revision))
	}
	switch {
	case len(to)+len(cc) == 0:
		lines = append(lines, "Recorded on the item; nobody is mailed.")
	case parties:
		lines = append(lines, "Recorded on the item; each address outside your organisation is mailed a link to read it.")
	default:
		lines = append(lines, "Recorded on the item with who it is for; nothing is mailed from here.")
	}
	step := "Respond on " + itemWords(r.item)
	if len(to)+len(cc) > 0 {
		step += " to " + recipientWords(to, cc)
	}
	return pressWords{Lines: lines, Words: r.body, Step: step}
}

// outcomeWords say what a formal response decides.
func outcomeWords(r response) string {
	switch {
	case r.outcome == delivery.OutcomeMoreInfo:
		return "more information asked for; the item stays open"
	case r.outcome == "answered":
		return "answered; the item is marked answered"
	case r.item.Kind == delivery.KindEOTClaim && r.result["days_granted"] != nil:
		return fmt.Sprintf("%s, %d days", strings.ReplaceAll(r.outcome, "_", " "), r.result["days_granted"])
	case r.approved != "":
		if c, ok, err := invoices.ParseCents(r.approved); err == nil && ok {
			return r.outcome + " at $" + invoices.DisplayCents(c)
		}
	}
	return strings.ReplaceAll(r.outcome, "_", " ")
}

func readLodging(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (delivery.Item, store.Addressing, error) {
	var a store.Addressing
	if !d.Parties {
		return delivery.Item{}, a, refuse("", "Lodging with people outside the organisation is off on this server.")
	}
	if err := need(f, "item"); err != nil {
		return delivery.Item{}, a, err
	}
	it, err := registerItem(ctx, d, who, project, fieldText(f, "item"))
	if err != nil {
		return it, a, err
	}
	if a.To, err = bareAddresses(ctx, d, who, "to", f["to"]); err != nil {
		return it, a, err
	}
	if a.Cc, err = bareAddresses(ctx, d, who, "cc", f["cc"]); err != nil {
		return it, a, err
	}
	responder, err := bareAddresses(ctx, d, who, "responder", f["responder"])
	if err != nil {
		return it, a, err
	}
	if len(responder) > 1 {
		return it, a, refuse("responder", "The responder is one address.")
	}
	if len(responder) == 1 {
		a.Responder = responder[0]
	}
	if len(a.To)+len(a.Cc) == 0 && a.Responder == "" {
		return it, a, refuse("to", "Name who it is lodged with.")
	}
	return it, a, nil
}

// outgoing is one message as Send will send it.
type outgoing struct {
	to, cc            []string
	subject, note     string
	docs              []store.DocumentView
	replyTo, replyWas string
	issue, issueWas   string
	claim, claimWas   string
	rfi, rfiWas       string
	// comments is "", marked or pack; marks are each listed document's
	// unsent marks, read when it is set.
	comments string
	marks    map[string][]store.DocumentMark
	track    bool
}

func (m outgoing) body() map[string]any {
	ids := make([]string, len(m.docs))
	for i, v := range m.docs {
		ids[i] = v.ID
	}
	return map[string]any{"to": m.to, "cc": m.cc, "subject": m.subject, "note": m.note, "document_ids": ids,
		"in_reply_to": m.replyTo, "issue": m.issue, "claim": m.claim, "rfi": m.rfi, "comments": m.comments, "track": m.track}
}

func (m outgoing) card() pressWords {
	lines := addressLines(m.to, m.cc)
	lines = append(lines, "Subject: "+m.subject)
	for _, was := range []string{m.rfiWas, m.replyWas, m.issueWas, m.claimWas} {
		if was != "" {
			lines = append(lines, was)
		}
	}
	var seal []string
	for _, v := range m.docs {
		ms := m.marks[v.ID]
		switch {
		case m.comments != "" && len(ms) > 0:
			lines = append(lines, sentCommentsLine(v, ms))
			for _, mk := range ms {
				seal = append(seal, fmt.Sprintf("%s@%d", mk.ID, mk.Version))
			}
		case m.comments == commentsMarked:
			lines = append(lines, "Left out, no comments: "+documentName(v)+revisionWords(v.Revision))
		default:
			lines = append(lines, "Document: "+documentName(v)+revisionWords(v.Revision))
		}
	}
	switch m.comments {
	case commentsMarked:
		lines = append(lines, "Commented sheets only, with your comments drawn on them. The comments are frozen once sent.")
	case commentsPack:
		lines = append(lines, "Entire pack, with your comments drawn where you made them. The comments are frozen once sent.")
	}
	if m.track {
		lines = append(lines, "A reply is tracked in the Register as a letter.")
	}
	w := pressWords{Lines: lines, Words: m.note, Step: "Send " + quoted(m.subject) + " to " + recipientWords(m.to, m.cc)}
	if len(seal) > 0 {
		w.Seal = "Comments: " + strings.Join(seal, " ")
	}
	return w
}

// sentCommentsLine is one marked document on a card: "CC-A-144 Rev A: 3
// comments", with the marks drawn without words counted after.
func sentCommentsLine(v store.DocumentView, ms []store.DocumentMark) string {
	name := strings.TrimSpace(v.Number)
	if name == "" {
		name = documentName(v)
	}
	if rev := strings.TrimSpace(v.Revision); rev != "" {
		if strings.HasPrefix(strings.ToLower(rev), "rev") {
			name += " " + rev
		} else {
			name += " Rev " + rev
		}
	}
	words, drawn := 0, 0
	for _, mk := range ms {
		if strings.TrimSpace(mk.Body) != "" {
			words++
		} else {
			drawn++
		}
	}
	line := name + ": " + countOf(words, "comment")
	if drawn > 0 {
		line += ", " + countOf(drawn, "drawn mark")
	}
	return line
}

// readSend works out the message through Send's own checks (checkSendDialog):
// every document filed and this project's, every firm with an email, a
// reply a message of this project, an issue or a claim's schedule issued.
func readSend(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (outgoing, error) {
	var m outgoing
	in := map[string]string{"documents": strings.Join(refList(f["documents"]), ",")}
	for _, k := range []string{"subject", "note", "reply_to", "issue", "claim", "rfi", "comments", "track"} {
		if s, ok := f[k].(string); ok {
			in[k] = s
		}
	}
	if b, ok := f["track"].(bool); ok && b {
		in["track"] = "yes"
	}
	if in["rfi"] != "" && in["comments"] != "" {
		return m, refuse("comments", "An RFI goes with its own transmittal; send comments on documents in a message of their own.")
	}
	for _, k := range []string{"to", "cc"} {
		parts, bad := addressParts(f[k])
		if bad != "" {
			return m, refuse(k, "%s", bad)
		}
		in[k] = strings.Join(parts, ", ")
	}
	latest := strings.EqualFold(strings.TrimSpace(in["issue"]), "latest")
	if latest {
		id, err := latestReportIssue(ctx, d, who, project)
		if err != nil {
			return m, err
		}
		// A report issued by a step before this one counts while a plan is
		// prepared (chat_plan.go); at the press the latest issue is found.
		switch {
		case relyOn(ctx, "reports.issue", nil, "the report issued in step %d"):
			delete(in, "issue")
		case id == "":
			return m, refuse("issue", "The project report has not been issued yet. Issue it first with reports.issue.")
		default:
			in["issue"] = id
		}
	}
	if in["rfi"] != "" && (in["to"] != "" || in["cc"] != "" || strings.TrimSpace(in["subject"]) != "" || strings.TrimSpace(in["note"]) != "" || in["documents"] != "") {
		return m, refuse("rfi", "An RFI goes as its sheet holds it: its To, Cc, subject, question and transmittal. Change them with delivery.edit first, then send.")
	}
	out, _, bad := checkSendDialog(ctx, d, who, project, in)
	if bad != "" {
		return m, refuse("", "%s", strings.TrimSuffix(bad, " Nothing on screen was changed."))
	}
	m.to, m.cc = splitAddresses(out["to"]), splitAddresses(out["cc"])
	m.subject, m.note = strings.TrimSpace(out["subject"]), out["note"]
	var docs []string
	if out["documents"] != "" {
		docs = strings.Split(out["documents"], ",")
	}
	replyBody := ""
	if ref := out["reply_to"]; ref != "" {
		msg, err := messageRef(ctx, d, who, project, ref)
		if err != nil {
			return m, err
		}
		m.replyTo, m.replyWas = msg.ID, fmt.Sprintf("In reply to: the message %s %s of %s", direction(msg), msg.With, msg.ReceivedAt.In(store.SydneyLocation()).Format("2 Jan 2006"))
		replyBody = msg.BodyDocument()
	}
	if ref := out["issue"]; ref != "" {
		v, err := d.Store.IssuedVersionOf(ctx, who.OrgID, project, ref)
		if err != nil {
			return m, err
		}
		m.issue, m.issueWas = v.ID, fmt.Sprintf("Attached: %s, issue %d, as issued", v.Title, v.Number)
	}
	if latest {
		// The same words before and after the issue it waits for, so the
		// card the PM confirmed is the card that goes.
		m.issueWas = "Attached: the project report's latest issue, as issued"
	}
	if ref := out["claim"]; ref != "" {
		m.claim, m.claimWas = ref, "Attached: the claim's payment schedule, as issued"
	}
	if ref := out["rfi"]; ref != "" {
		it, err := registerItem(ctx, d, who, project, ref)
		if err != nil {
			return m, err
		}
		rfi := delivery.RFI(it.Content)
		m.rfi, m.rfiWas = it.ID, "Sends "+itemWords(it)+" from its sheet"
		m.to, m.cc, m.note = rfi.To, rfi.Cc, rfi.Question
		m.subject = strings.TrimSpace(rfi.Subject)
		if m.subject == "" {
			m.subject = itemWords(it)
		}
		docs = itemSources(it)
	}
	if len(m.to) == 0 {
		return m, refuse("to", "Name who it goes to.")
	}
	if m.subject == "" {
		return m, refuse("subject", "Give the subject.")
	}
	var err error
	if m.docs, err = filedDocuments(ctx, d, who, project, docs); err != nil {
		return m, err
	}
	// A reply never carries the message it answers back as a file: the
	// sender has it. Chat attached the question's own email instead of the
	// report its answer quoted (5 December 2026).
	for _, v := range m.docs {
		if replyBody != "" && v.ID == replyBody {
			return m, refuse("documents", "%s is the text of the message this replies to, so it is not attached. Attach the documents the answer quotes, or none.", documentName(v))
		}
	}
	m.comments, m.track = out["comments"], out["track"] == "yes"
	if m.comments != "" {
		// The PM's own comments: read from the record, never outside text.
		// Only those drawn on a page go, so the card's counts and its seal
		// are exactly the marks the send will freeze.
		if m.marks, err = d.Store.MarksToSend(ctx, who.OrgID, project, docs); err != nil {
			return m, err
		}
	}
	return m, nil
}

// latestReportIssue is the project report's latest issued version, or ""
// when it has none.
func latestReportIssue(ctx context.Context, d Deps, who opActor, project string) (string, error) {
	r, err := d.Store.MonthlyReport(ctx, who.OrgID, project)
	if errors.Is(err, store.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	view, err := d.Store.ReadReport(ctx, who.OrgID, r.ID, d.ReportBuild)
	if err != nil || len(view.Issues) == 0 {
		return "", err
	}
	return view.Issues[0].ID, nil
}

// itemSources are an RFI's transmittal: the documents of its provenance, as
// the sheet's Send attaches them.
func itemSources(it delivery.Item) []string {
	var p struct {
		Sources []struct {
			DocumentID string `json:"document_id"`
		} `json:"sources"`
	}
	_ = json.Unmarshal(it.Provenance, &p)
	var out []string
	for _, s := range p.Sources {
		if s.DocumentID != "" && !slices.Contains(out, s.DocumentID) {
			out = append(out, s.DocumentID)
		}
	}
	return out
}

func readRelease(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (store.TenderSheet, []store.ReleaseTarget, error) {
	p, err := pkgOf(ctx, d, who, project, f)
	if err != nil {
		return store.TenderSheet{}, nil, err
	}
	s, targets, err := d.Store.ReleaseTargets(ctx, who.OrgID, project, p.ID, time.Now())
	if err != nil {
		return s, nil, err
	}
	if s.Tender.ReleasedAt != nil {
		return s, nil, refuse("package", "%s was released already; Release goes once.", s.PackageTitle)
	}
	if !s.Release.Ready {
		return s, nil, refuse("package", "%s cannot be released yet: %s", s.PackageTitle, strings.Join(s.Release.Blockers, " "))
	}
	return s, targets, nil
}

// releaseClosing is the closing Release fills in, as the dialog does
// (startingClosing in web/src/tenderPeriodApi.ts): the closing set on the
// tender, else the issued request's proposed date, else none; 5:00 pm when
// no time is named.
func releaseClosing(s store.TenderSheet) (on, at string) {
	if c := s.Tender.ClosesAt; c != nil {
		t := c.In(store.SydneyLocation())
		return t.Format("2006-01-02"), t.Format("15:04")
	}
	at = s.Particulars.ProposedClosesTime
	if at == "" {
		at = "17:00"
	}
	if s.Tender.ClosesState == "proposed" {
		on = s.Particulars.ProposedClosesOn
	}
	return on, at
}

func readAddendumDraft(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (store.TenderSheet, []store.ReleaseTarget, error) {
	p, err := pkgOf(ctx, d, who, project, f)
	if err != nil {
		return store.TenderSheet{}, nil, err
	}
	s, targets, err := d.Store.ReleaseTargets(ctx, who.OrgID, project, p.ID, time.Now())
	if err != nil {
		return s, nil, err
	}
	switch {
	case s.Tender.Status != "out_to_tender":
		return s, nil, refuse("package", "%s is not out to tender (%s): an addendum goes after Release and before closing.", s.PackageTitle, s.Tender.Words)
	case s.AddendumDraft == nil:
		return s, nil, refuse("package", "%s has no draft addendum. Draft it first with procurement.draft_addendum.", s.PackageTitle)
	case len(s.AddendumDraft.NameWarnings) > 0:
		// Only the PM's tick in the dialog says such wording identifies no
		// one who asked.
		return s, nil, refuse("package", "The addendum's wording names %s, a firm on the package. Check it in the Add addendum dialog, where you tick it and press Issue.", strings.Join(s.AddendumDraft.NameWarnings, ", "))
	}
	return s, targets, nil
}

func readCloseOut(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (store.TenderSheet, []store.CloseOutLetter, error) {
	p, err := pkgOf(ctx, d, who, project, f)
	if err != nil {
		return store.TenderSheet{}, nil, err
	}
	s, err := d.Store.ReadTenderSheet(ctx, who.OrgID, project, p.ID, time.Now())
	if err != nil {
		return s, nil, err
	}
	if s.Tender.Status != store.TenderAwarded || s.CloseOut == nil {
		return s, nil, refuse("package", "%s is not awarded (%s): close-out letters go after award.", s.PackageTitle, s.Tender.Words)
	}
	var letters []store.CloseOutLetter
	for _, l := range s.CloseOut.Letters {
		if l.Sent == nil && !l.Other {
			letters = append(letters, l)
		}
	}
	if len(letters) == 0 {
		return s, nil, refuse("package", "Every close-out letter for %s has been sent; none goes twice.", s.PackageTitle)
	}
	return s, letters, nil
}

func readSchedule(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (store.ClaimView, string, error) {
	if err := need(f, "claim"); err != nil {
		return store.ClaimView{}, "", err
	}
	v, err := d.Store.InvoiceLedger(ctx, who.OrgID, project, todaySydney())
	if err != nil {
		return store.ClaimView{}, "", err
	}
	c, err := claimRef(v, fieldText(f, "claim"))
	if err != nil {
		return c, "", err
	}
	if c.Figures.Unassessed > 0 || c.Figures.MissingReasons > 0 {
		return c, "", refuse("claim", "Claim %s cannot be issued yet: %d rows are not assessed and %d need a reason.", orNone(c.Number), c.Figures.Unassessed, c.Figures.MissingReasons)
	}
	contract := ""
	for _, ct := range v.Contracts {
		if ct.PackageID == c.PackageID {
			contract = ct.Title
		}
	}
	return c, contract, nil
}

func readReportIssue(ctx context.Context, d Deps, who opActor, project string, f map[string]any) (store.Report, store.ReportDraft, string, error) {
	r, err := d.Store.MonthlyReport(ctx, who.OrgID, project)
	if err != nil {
		return r, store.ReportDraft{}, "", refuse("", "There is no project report yet. Prepare it first with reports.update.")
	}
	view, err := d.Store.ReadReport(ctx, who.OrgID, r.ID, d.ReportBuild)
	if err != nil {
		return r, store.ReportDraft{}, "", err
	}
	if view.Draft == nil {
		return r, store.ReportDraft{}, "", refuse("", "The project report has no draft yet. Update it first with reports.update.")
	}
	if len(view.Stale) > 0 {
		return r, store.ReportDraft{}, "", refuse("", "The project report cannot be issued from chat as it stands. %s To issue the saved state anyway, the PM gives a reason in the issue form.", reportBehind(view.Stale))
	}
	if held := heldCells(*view.Draft); held > 0 {
		return r, store.ReportDraft{}, "", refuse("", "%s of the project report hold issue: SiteWise's value moved under the PM's words, or the record is gone. The PM keeps theirs or takes SiteWise's on the report first.", countOf(held, "row"))
	}
	date := fieldText(f, "reporting_date")
	if date == "" {
		date = todaySydney()
	}
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return r, store.ReportDraft{}, "", refuse("reporting_date", "reporting_date is a date, as 2026-11-30.")
	}
	return r, *view.Draft, date, nil
}

// heldCells counts the report's rows that hold issue (chat_more.go reads
// them the same way).
func heldCells(d store.ReportDraft) int {
	n := 0
	for _, s := range d.Sections {
		for _, b := range s.Blocks {
			if b.Table == nil {
				continue
			}
			for _, f := range b.Table.Meta {
				if f.Flag == "moved" || f.Flag == "missing" {
					n++
				}
			}
		}
	}
	return n
}

// bareAddresses reads to, cc or responder as chat sends them (addresses or
// firm names, a list or comma separated) as bare, lower-case addresses.
func bareAddresses(ctx context.Context, d Deps, who opActor, key string, v any) ([]string, error) {
	parts, bad := addressParts(v)
	if bad != "" {
		return nil, refuse(key, "%s", bad)
	}
	var out []string
	for _, p := range parts {
		list, bad := resolveAddresses(ctx, d, who, p)
		if bad != "" {
			return nil, refuse(key, "%s", bad)
		}
		for _, a := range list {
			if pa, err := mail.ParseAddress(a); err == nil {
				a = pa.Address
			}
			if a = strings.ToLower(a); !slices.Contains(out, a) {
				out = append(out, a)
			}
		}
	}
	return out, nil
}

// filedDocuments are this project's filed documents named by id or short id.
func filedDocuments(ctx context.Context, d Deps, who opActor, project string, refs []string) ([]store.DocumentView, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	views, err := chatDocumentViews(ctx, d, who.OrgID, project)
	if err != nil {
		return nil, err
	}
	var out []store.DocumentView
	for _, ref := range refs {
		v, err := byRef(views, func(v store.DocumentView) string { return v.ID }, strings.TrimSpace(ref), "document")
		if err != nil {
			return nil, err
		}
		if v.Status != store.StatusFiled {
			return nil, refuse("documents", "%s is not filed yet, so it cannot go.", documentName(v))
		}
		if !slices.ContainsFunc(out, func(x store.DocumentView) bool { return x.ID == v.ID }) {
			out = append(out, v)
		}
	}
	return out, nil
}

// documentLines name documents by id, one line each.
func documentLines(ctx context.Context, d Deps, who opActor, project string, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return []string{"Documents: none"}, nil
	}
	views, err := chatDocumentViews(ctx, d, who.OrgID, project)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, id := range ids {
		name := "a document no longer filed"
		for _, v := range views {
			if v.ID == id {
				name = documentName(v) + revisionWords(v.Revision)
			}
		}
		out = append(out, "Document: "+name)
	}
	return out, nil
}

func addressLines(to, cc []string) []string {
	var out []string
	if len(to) > 0 {
		out = append(out, "To: "+strings.Join(to, ", "))
	}
	if len(cc) > 0 {
		out = append(out, "Cc: "+strings.Join(cc, ", "))
	}
	return out
}

func revisionWords(rev string) string {
	if strings.TrimSpace(rev) == "" {
		return ""
	}
	return ", revision " + rev
}

func centsOr(c *int64) string {
	if c == nil {
		return "not worked out"
	}
	return "$" + invoices.DisplayCents(*c)
}

// pressAddressCheck holds a press's recipients to the ones the PM chose:
// an address in one of the PM's own messages of this conversation (said),
// the recorded address of a firm the PM named, or one the record already
// holds for this act (who the item is
// addressed to or raised by, the sender of the message replied to, the
// claim's parties). Nothing a document, an email or a tool result says adds
// a recipient. It refuses; it never quietly drops one.
func pressAddressCheck(ctx context.Context, d Deps, who opActor, project string, op operation, raw json.RawMessage, said string) *opError {
	if op.Press == "" {
		return nil
	}
	var f map[string]any
	if json.Unmarshal(raw, &f) != nil {
		return nil
	}
	var named, recorded map[string]bool
	for _, key := range []string{"to", "cc", "responder"} {
		addrs, err := bareAddresses(ctx, d, who, key, f[key])
		if err != nil {
			return asOpError(-1, err)
		}
		for _, a := range addrs {
			if named == nil {
				contacts, err := d.Store.ProjectMailContacts(ctx, who.OrgID, project)
				if err != nil {
					return &opError{Field: key, Message: "The project's firms could not be read."}
				}
				named, recorded = namedAddresses(said, contacts), pressRecorded(ctx, d, who, project, op.Name, f)
			}
			if !chosenAddress(a, said, named) && !recorded[a] {
				return &opError{Field: key, Message: fmt.Sprintf("%s is not in anything the PM typed in this conversation, nor the recorded address of a firm the PM named, nor already on the record. Ask the PM for the address.", a)}
			}
		}
	}
	return nil
}

// pressRecorded are the addresses the record already holds for this act.
func pressRecorded(ctx context.Context, d Deps, who opActor, project, op string, f map[string]any) map[string]bool {
	out := map[string]bool{}
	add := func(a string) {
		if pa, err := mail.ParseAddress(a); err == nil {
			a = pa.Address
		}
		if a = strings.ToLower(strings.TrimSpace(a)); a != "" {
			out[a] = true
		}
	}
	switch op {
	case "delivery.respond", "delivery.lodge":
		it, err := registerItem(ctx, d, who, project, fieldText(f, "item"))
		if err != nil {
			return out
		}
		for _, a := range it.Addressees {
			add(a.Email)
		}
		if it.Kind == "rfi" {
			rfi := delivery.RFI(it.Content)
			for _, a := range append(append([]string{}, rfi.To...), rfi.Cc...) {
				add(a)
			}
		}
	case "mail.send":
		// Comments go back to where their documents came from: only a
		// document whose marks this send carries vouches for its origin.
		if fieldText(f, "comments") != "" {
			if docs, err := filedDocuments(ctx, d, who, project, refList(f["documents"])); err == nil {
				ids := make([]string, len(docs))
				for i, v := range docs {
					ids[i] = v.ID
				}
				marks, err := d.Store.MarksToSend(ctx, who.OrgID, project, ids)
				if err != nil {
					return out
				}
				var marked []string
				for _, id := range ids {
					if len(marks[id]) > 0 {
						marked = append(marked, id)
					}
				}
				if origins, err := d.Store.DocumentOrigins(ctx, who.OrgID, project, marked); err == nil {
					for _, o := range origins {
						add(originAddress(o))
					}
				}
			}
		}
		if ref := fieldText(f, "reply_to"); ref != "" {
			if m, err := messageRef(ctx, d, who, project, ref); err == nil && m.Direction == "in" {
				add(m.Sender)
			}
		}
		if ref := fieldText(f, "claim"); ref != "" {
			v, err := d.Store.InvoiceLedger(ctx, who.OrgID, project, todaySydney())
			if err != nil {
				return out
			}
			c, err := claimRef(v, ref)
			if err != nil {
				return out
			}
			if h, err := d.Store.ScheduleHeader(ctx, who.OrgID, project, who.UserID, v, c.InvoiceID); err == nil {
				add(h.ContractorEmail)
				add(h.PrincipalEmail)
			}
		}
	}
	return out
}

// pressStale says why a press card no longer says what the records now
// say, or "" when it still does. It works the card out again, from the same
// fields, and compares it with the card the PM was shown.
func pressStale(ctx context.Context, d Deps, who opActor, project string, op operation, raw json.RawMessage, shown string) (string, error) {
	now, err := op.PressCard(ctx, d, who, project, raw)
	if err != nil {
		// A refusal in words (released already, sent already) is the
		// answer; a fault is the caller's to report.
		if e := asOpError(-1, err); e.status != http.StatusInternalServerError {
			return e.Message + " Nothing went.", nil
		}
		return "", err
	}
	if now.String() != shown {
		return "This changed since the card was made, so nothing went. Ask again for a card as things stand now.", nil
	}
	return "", nil
}
