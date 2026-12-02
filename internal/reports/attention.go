package reports

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"sitewise/internal/costs"
	"sitewise/internal/delivery"
	"sitewise/internal/figures"
	"sitewise/internal/invoices"
	"sitewise/internal/program"
)

// Attention is the one Go answer to "what needs attention". Chat's attention read, the
// named filters, the monthly report and the left nav's marks all read it, so
// they cannot disagree. Every rule is an explicit state in a record, never a
// judgement of risk, and a figure that is unknown is never "over".
//
// It is pure: the caller loads the rollups and passes them in. A nil or
// empty part of the input means that part was not loaded or has no rows,
// and its rules say nothing.

// Rule ids. They are stable: a named filter, a nav mark or a report section
// keys on them. Three different things are called "over budget" on the
// screens; each has its own id and its own words so none reads as another.
const (
	RuleImplicationOpen       = "implications.open_critical"
	RuleSectionContractOver   = "cost.section_contract_over_budget"
	RuleForecastOver          = "cost.forecast_over_budget"
	RuleLineClaimedOver       = "cost.line_claimed_over_budget"
	RuleCostNoBudget          = "cost.no_budget"
	RulePackageInvitedNoQuote = "procurement.invited_no_quote"
	RulePackageQuotesToCheck  = "procurement.quotes_to_check"
	// The tender period: a tender closing within two business days, a firm sent the RFT three
	// business days ago that has not opened its link, and tenders whose
	// validity ends within two business days with no award.
	RuleTenderClosesSoon   = "procurement.tender_closes_soon"
	RuleTenderLinkUnopened = "procurement.tender_link_unopened"
	RuleTenderValidityEnds = "procurement.tender_validity_ends"
	// A late tender received, a line and not
	// a block (it is already compared), and a tender closed with fewer
	// than two tenders.
	RuleTenderLate         = "procurement.tender_late"
	RuleTenderFewerThanTwo = "procurement.tender_fewer_than_two"
	// A tender that does not acknowledge an addendum
	// issued before it came. A line to check, never a hold on comparison.
	RuleTenderAddendaToCheck = "procurement.tender_addenda_to_check"
	// Close-out letters not sent five business days after the
	// award. A warning only; the PM presses Send in the close-out dialog.
	RuleTenderLettersUnsent = "procurement.tender_letters_unsent"
	RuleInvoiceNeedsReview  = "invoices.needs_review"
	RuleInvoiceUnallocated  = "invoices.unallocated"
	RuleDocumentNotFiled    = "documents.not_filed"
	RuleProgramNoDuration   = "program.no_duration"
	RuleApprovalPastTarget  = "approvals.submitted_past_target"
	RuleCompletionLater     = "program.completion_later_than_report"
	RuleRFIOverdue          = "register.rfi_overdue"
	RuleRegisterToCheck     = "register.to_check"
	// Correspondence between parties, first slice: an EOT claim or a letter
	// past its response date, and an EOT claim due within two business
	// days. Silence warns only: no rule here changes a figure.
	RuleEOTOverdue    = "register.eot_overdue"
	RuleEOTDue        = "register.eot_due"
	RuleLetterOverdue = "register.letter_overdue"
	// A variation claim past the response date the PM typed, and a result
	// above the project's approval limit waiting for the principal.
	RuleVariationClaimOverdue = "register.variation_claim_overdue"
	RuleApprovalHeld          = "register.approval_held"
	// An open tender query past its due date (the
	// RFI period, or the package's questions-close date if earlier).
	RuleTenderQueryOverdue = "register.tender_query_overdue"
	// Consent conditions still open when their Program gate is
	// within the window, or already reached.
	RuleConditionsDue    = "register.conditions_due"
	RuleConditionsAtGate = "register.conditions_open_at_gate"
	// A payment schedule past its due date and not served (the
	// claimed amount counts), one due within two business days or with a
	// date to check, and variations waiting for a decision.
	RuleScheduleOverdue     = "claims.schedule_overdue"
	RuleScheduleDue         = "claims.schedule_due"
	RuleVariationsUndecided = "variations.undecided"
)

// ConditionWindowDays is the window "conditions due" looks ahead: four
// weeks of calendar days from today to the gate's Program date.
const ConditionWindowDays = 28

// MaxAttentionShown is how many items a list shows before "and N more".
const MaxAttentionShown = 10

// AttentionInput is what Attention reads, already loaded. A new surface adds
// a field and a rule, and nothing else:
//   - correspondence: messages awaiting a reply;
//   - variations and claims: payment schedules due or past due;
//   - register: open RFIs past their due date;
//   - monthly report: completion later than the last issued report;
//   - consent conditions: conditions due in the window, and
//     conditions still open at a gate already reached.
type AttentionInput struct {
	// Today is the Sydney date, YYYY-MM-DD, for rules with a due date.
	Today        string
	Implications []AttentionImplication
	// Costs is costs.Summarize(plan, "overall"); nil when there is no plan.
	Costs    *costs.Totals
	Packages []AttentionPackage
	// Ledger is the invoice ledger as the Cost Plan grid reads it; nil when
	// it was not loaded.
	Ledger    *AttentionLedger
	Documents []AttentionDocument
	Program   []AttentionActivity
	// Delivery is the live delivery records (retired ones left out).
	Delivery []AttentionRecord
	// Completion is the Program's planned completion now; LastReport is the
	// one the last issued project report printed. Nil when there is none.
	Completion *AttentionCompletion
	LastReport *AttentionCompletion
}

// AttentionCompletion is a planned completion as a report or the Program
// states it.
type AttentionCompletion struct {
	// Number is the issued report's number; 0 for the Program now.
	Number   int
	Relative bool
	// Date is the ISO date on a dated Program, "" on a relative one.
	Date string
	// Index is the typical finish in working days from the start.
	Index *int
	Label string
}

// AttentionImplication is one implication proposal and whether it is decided.
type AttentionImplication struct {
	Key      string
	Label    string
	Rank     int
	Severity string
	Critical bool
	Decided  bool
}

// AttentionPackage is one live procurement package and its firm cells.
type AttentionPackage struct {
	ID    string
	Title string
	Firms []AttentionFirm
	// Tender is the package's tender state; nil when it was not loaded.
	Tender *AttentionTender
}

// AttentionTender is a package's tender as the store works it out.
type AttentionTender struct {
	// Status is the store's: draft, issued, out_to_tender, closed, awarded.
	Status string
	// ClosesOn is the Sydney closing date, "" when there is none.
	ClosesOn string
	// ValidUntil is the last day tenders stand (closing plus validity),
	// "" when either is unknown.
	ValidUntil string
	// Firms is the invited firms not declined; Tenders those that tendered.
	Firms, Tenders int
	// Late is how many firms have a late tender standing.
	Late int
	// AddendaToCheck is how many firms' tenders miss an addendum issued
	// before they came.
	AddendaToCheck int
	// AwardedOn is the live award's Sydney date ("" when none);
	// LettersUnsent the close-out letters still to send under it.
	AwardedOn     string
	LettersUnsent int
}

// AttentionFirm is one firm cell on the procurement board: a quote when
// Quoted, else a firm invited and not yet quoting.
type AttentionFirm struct {
	Quoted      bool
	NeedsReview bool
	// SentOn is the Sydney date its Release message went, "" if none;
	// Opened says it opened its link; Declined that it declined.
	SentOn   string
	Opened   bool
	Declined bool
}

// AttentionLedger is the parts of the invoice ledger the rules read.
type AttentionLedger struct {
	Invoices []invoices.Invoice
	// Status is each invoice's shown status (invoices.Status).
	Status  map[string]string
	Summary invoices.Summary
	// Lines are the budget lines in Summary.Lines' order.
	Lines  []invoices.BudgetLine
	Groups map[string]invoices.GroupSummary
	// Claims are the live progress claims and their schedule alerts;
	// Variations the variation register.
	Claims     []AttentionClaim
	Variations []invoices.Variation
}

// AttentionClaim is one progress claim's payment schedule alert
// (invoices.ScheduleAlert, worked out with the ledger).
type AttentionClaim struct {
	ID, Number, Alert, Due string
	// Waiting: no payment schedule has been issued or served for it yet.
	// The brief reads it; no rule here does.
	Waiting bool
}

// ScheduleDue is the one definition of a claim with its schedule due, shared
// by this rule, the banner and the claims named filter: not yet served and
// due within two business days, or with a date to check or unknown.
func ScheduleDue(c AttentionClaim) bool {
	return c.Alert == invoices.AlertSoon || c.Alert == invoices.AlertCheck
}

// AttentionDocument is one document on the register.
type AttentionDocument struct {
	ID     string
	Status string
}

// AttentionActivity is one Program row.
type AttentionActivity struct {
	ID           string
	Kind         string
	DurationDays *int
}

// AttentionRecord is one live delivery record (risk, approval, action…).
type AttentionRecord struct {
	ID         string
	Kind       string
	Status     string
	TargetDate string
	// LateDays is working days past the due date on the project's calendar,
	// as the register read computes it; 0 when not late.
	LateDays int
	// ToCheck is a row with a possible answer shown for the PM to check.
	ToCheck bool
	// Gate is a consent condition's gate (before_cc …), and GateDate the
	// Program's date for that gate's hold point; "" when the Program has
	// none. Dates are Go's; the register shows the gate, not a due date.
	Gate     string
	GateDate string
	// Held is a variation claim whose approved amount is above the
	// project's approval limit and waits for the principal.
	Held bool
}

// ConditionOpenBefore is the one definition of "open before a gate",
// shared by the register's named filters (open before the construction
// certificate, open before occupation) and the rules below: a consent
// condition at that gate that is open or has evidence filed but is not yet
// satisfied or not applicable.
func ConditionOpenBefore(r AttentionRecord, gate string) bool {
	return r.Kind == "condition" && gate != "" && r.Gate == gate && (r.Status == "open" || r.Status == "evidence_filed")
}

// conditionDue is an open condition whose gate's Program date falls within
// the window; conditionAtGate one whose gate date is today or past. A gate
// with no Program date is never due: unknown stays unknown.
func conditionDue(r AttentionRecord, today string) bool {
	if !ConditionOpenBefore(r, r.Gate) || r.GateDate == "" || today == "" || r.GateDate <= today {
		return false
	}
	t, err := time.Parse("2006-01-02", today)
	return err == nil && r.GateDate <= t.AddDate(0, 0, ConditionWindowDays).Format("2006-01-02")
}

func conditionAtGate(r AttentionRecord, today string) bool {
	return ConditionOpenBefore(r, r.Gate) && r.GateDate != "" && today != "" && r.GateDate <= today
}

// RFIOverdue is the one definition of an overdue register row, shared by
// this rule and the register's "overdue" filter: a Draft or Open RFI at
// least one working day past its due date. An Answered RFI is with the PM,
// not late.
func RFIOverdue(r AttentionRecord) bool {
	return r.Kind == "rfi" && (r.Status == "draft" || r.Status == "open") && r.LateDays > 0
}

// ResponseOverdue is an Open EOT claim or letter past its response date,
// shared by these rules and the register's "overdue" filter.
func ResponseOverdue(r AttentionRecord, kind string) bool {
	return r.Kind == kind && r.Status == "open" && r.LateDays > 0
}

// Overdue is any register row past its response date: an RFI, an EOT
// claim, a letter or a tender query.
func Overdue(r AttentionRecord) bool {
	return RFIOverdue(r) || ResponseOverdue(r, delivery.KindEOTClaim) || ResponseOverdue(r, delivery.KindLetter) || ResponseOverdue(r, delivery.KindTenderQuery) || ResponseOverdue(r, delivery.KindVariationClaim)
}

// EOTDueSoon is an Open EOT claim whose response date is today or within
// the next two business days: warn before, not after.
func EOTDueSoon(r AttentionRecord, today string) bool {
	if r.Kind != delivery.KindEOTClaim || r.Status != "open" || r.TargetDate == "" || today == "" || r.TargetDate < today {
		return false
	}
	soon, ok := program.BusinessDayAfter(program.Calendar{}, today, 2)
	return ok && r.TargetDate <= soon
}

// AttentionFigure is one money figure in a sentence, ex GST as its screen
// holds it. Chat tags it; the report prints it.
type AttentionFigure struct {
	Label  string
	Amount costs.Money
}

// AttentionItem is one thing that needs attention.
type AttentionItem struct {
	Rule   string
	Source string
	// Count is the number the sentence states: lines, documents, invoices,
	// firms or quotes; 1 for an item about one thing (a section, an
	// implication).
	Count int
	// IDs are the rows the item is about, in the screen's order: cost line,
	// document, Program row, invoice, package or delivery record ids, an
	// implication's key, or a cost section's key. Empty for the whole plan.
	IDs []string
	// Words is the sentence with a %s for each figure, in order. Use
	// Sentence or Text, not Words, to show it.
	Words   string
	Figures []AttentionFigure
}

// Sentence fills the item's figures with show's form of each.
func (it AttentionItem) Sentence(show func(AttentionFigure) string) string {
	args := make([]any, len(it.Figures))
	for i, f := range it.Figures {
		args[i] = show(f)
	}
	return fmt.Sprintf(it.Words, args...)
}

// Text is the sentence with plain figures (no $, no tags).
func (it AttentionItem) Text() string {
	return it.Sentence(func(f AttentionFigure) string {
		if p, ok := figures.Plain(string(f.Amount)); ok {
			return p
		}
		return string(f.Amount)
	})
}

// AttentionShown is the first MaxAttentionShown items and how many more
// there are, for a list that ends "and N more".
func AttentionShown(items []AttentionItem) ([]AttentionItem, int) {
	if len(items) <= MaxAttentionShown {
		return items, 0
	}
	return items[:MaxAttentionShown], len(items) - MaxAttentionShown
}

// AttentionFor returns the item for a rule that has one item (every rule but the
// per-section, per-package and per-implication ones), or false.
func AttentionFor(items []AttentionItem, rule string) (AttentionItem, bool) {
	for _, it := range items {
		if it.Rule == rule {
			return it, true
		}
	}
	return AttentionItem{}, false
}

// CostSectionOrder and CostSectionNames are the Cost Plan's sections in the
// grid's order and their names.
var (
	CostSectionOrder = []string{"construction", "consultants", "contingency", "authority"}
	CostSectionNames = map[string]string{"authority": "Authority fees", "consultants": "Consultants", "construction": "Construction", "contingency": "Contingency and project-wide"}
)

// Attention returns every item, in a fixed order: implications, cost,
// procurement, invoices, documents, Program, delivery records. It ranks
// nothing beyond that order. Callers cap what they show with AttentionShown.
func Attention(in AttentionInput) []AttentionItem {
	var out []AttentionItem
	out = append(out, implicationItems(in.Implications)...)
	out = append(out, costItems(in.Costs)...)
	if in.Ledger != nil {
		out = appendIf(out, lineClaimedOverItem(*in.Ledger))
	}
	out = append(out, packageItems(in.Packages)...)
	out = append(out, tenderItems(in.Packages, in.Today)...)
	if in.Ledger != nil {
		out = appendIf(out, invoiceReviewItem(*in.Ledger))
		out = appendIf(out, invoiceUnallocatedItem(*in.Ledger))
		out = appendIf(out, scheduleItem(in.Ledger.Claims, RuleScheduleOverdue, func(c AttentionClaim) bool { return c.Alert == invoices.AlertOverdue },
			" past its due date and not served: the claimed amount counts", " past their due dates and not served: the claimed amounts count"))
		out = appendIf(out, scheduleItem(in.Ledger.Claims, RuleScheduleDue, ScheduleDue,
			" due within two business days, or with a date to check", " due within two business days, or with dates to check"))
		out = appendIf(out, variationsItem(in.Ledger.Variations))
	}
	out = appendIf(out, documentItem(in.Documents))
	out = appendIf(out, programItem(in.Program))
	out = appendIf(out, completionItem(in.Completion, in.LastReport))
	out = appendIf(out, approvalItem(in.Delivery, in.Today))
	out = appendIf(out, rfiOverdueItem(in.Delivery))
	out = appendIf(out, registerItem(in.Delivery, RuleEOTOverdue, func(r AttentionRecord) bool { return ResponseOverdue(r, delivery.KindEOTClaim) },
		"EOT claim is", "EOT claims are", " past the response date"))
	out = appendIf(out, registerItem(in.Delivery, RuleEOTDue, func(r AttentionRecord) bool { return EOTDueSoon(r, in.Today) },
		"EOT claim is", "EOT claims are", " due for a response within two business days"))
	out = appendIf(out, registerItem(in.Delivery, RuleLetterOverdue, func(r AttentionRecord) bool { return ResponseOverdue(r, delivery.KindLetter) },
		"letter is", "letters are", " past the response date"))
	out = appendIf(out, registerItem(in.Delivery, RuleVariationClaimOverdue, func(r AttentionRecord) bool { return ResponseOverdue(r, delivery.KindVariationClaim) && !r.Held },
		"variation claim is", "variation claims are", " past the response date"))
	out = appendIf(out, registerItem(in.Delivery, RuleApprovalHeld, func(r AttentionRecord) bool { return r.Held },
		"variation claim is", "variation claims are", " approved above the approval limit and waiting for the principal"))
	out = appendIf(out, registerItem(in.Delivery, RuleTenderQueryOverdue, func(r AttentionRecord) bool { return ResponseOverdue(r, delivery.KindTenderQuery) },
		"tender query is", "tender queries are", " past its due date and not answered"))
	out = appendIf(out, registerToCheckItem(in.Delivery))
	out = appendIf(out, conditionItem(in.Delivery, in.Today, RuleConditionsAtGate, conditionAtGate, "consent condition is", "consent conditions are", " still open at a gate the Program has reached"))
	out = appendIf(out, conditionItem(in.Delivery, in.Today, RuleConditionsDue, conditionDue, "consent condition is", "consent conditions are", fmt.Sprintf(" open before a gate in the next %d days", ConditionWindowDays)))
	return out
}

func scheduleItem(claims []AttentionClaim, rule string, match func(AttentionClaim) bool, one, many string) AttentionItem {
	var ids []string
	for _, c := range claims {
		if match(c) {
			ids = append(ids, c.ID)
		}
	}
	words := "1 payment schedule is" + one
	if len(ids) != 1 {
		words = fmt.Sprintf("%d payment schedules are", len(ids)) + many
	}
	return AttentionItem{Rule: rule, Source: "Cost Plan, variations and claims", Count: len(ids), IDs: ids, Words: words}
}

func variationsItem(vs []invoices.Variation) AttentionItem {
	var ids []string
	for _, v := range vs {
		if v.Open() {
			ids = append(ids, v.ID)
		}
	}
	return AttentionItem{Rule: RuleVariationsUndecided, Source: "Cost Plan, variations and claims", Count: len(ids), IDs: ids,
		Words: plural(len(ids), "variation is", "variations are") + " waiting for a decision"}
}

func appendIf(out []AttentionItem, it AttentionItem) []AttentionItem {
	if it.Count > 0 {
		out = append(out, it)
	}
	return out
}

// maxImplications keeps a long draft checklist from filling the list: the
// eight highest ranked open critical or high implications.
const maxImplications = 8

func implicationItems(items []AttentionImplication) []AttentionItem {
	open := append([]AttentionImplication(nil), items...)
	sort.SliceStable(open, func(i, j int) bool { return open[i].Rank < open[j].Rank })
	var out []AttentionItem
	for _, it := range open {
		if it.Decided || len(out) == maxImplications || !(it.Critical || it.Severity == "high") {
			continue
		}
		flag := "severity " + it.Severity
		if it.Critical {
			flag = "critical"
		}
		out = append(out, AttentionItem{Rule: RuleImplicationOpen, Source: "Implications, draft checklist", Count: 1, IDs: []string{it.Key},
			Words: "Open implication, " + esc(flag) + ": " + esc(it.Label)})
	}
	return out
}

// costItems are the Cost Plan's rules from its own totals.
func costItems(t *costs.Totals) []AttentionItem {
	if t == nil {
		return nil
	}
	var out []AttentionItem
	// A section's approved contract above its budget, on known subtotals.
	// A section with no known budget is never over it.
	for _, section := range CostSectionOrder {
		s, ok := t.Sections[section]
		if !ok {
			continue
		}
		b, c := s["budget"], s["commitment"]
		if b.KnownSubtotal == "" || c.KnownSubtotal == "" {
			continue
		}
		if costs.Compare(c.KnownSubtotal, b.KnownSubtotal) > 0 && costs.Compare(b.KnownSubtotal, "0") > 0 {
			name := CostSectionNames[section]
			out = append(out, AttentionItem{Rule: RuleSectionContractOver, Source: "Cost Plan", Count: 1, IDs: []string{section},
				Words:   esc(name) + ": contract %s is over budget %s by %s",
				Figures: []AttentionFigure{{name + ", contract", c.KnownSubtotal}, {name + ", budget", b.KnownSubtotal}, {name + ", contract less budget", costs.Sub(c.KnownSubtotal, b.KnownSubtotal)}}})
		}
	}
	// The forecast final cost above the budget, only when both totals are
	// complete: an unknown or a range on either side says nothing.
	b, f := t.Overall["budget"], t.Overall["forecast"]
	if b.Complete && f.Complete && b.Amount != nil && f.Amount != nil && costs.Compare(*b.Amount, "0") > 0 && costs.Compare(*f.Amount, *b.Amount) > 0 {
		out = append(out, AttentionItem{Rule: RuleForecastOver, Source: "Cost Plan", Count: 1,
			Words:   "Forecast final cost %s is over the total budget %s by %s",
			Figures: []AttentionFigure{{"Forecast final cost", *f.Amount}, {"Total budget", *b.Amount}, {"Forecast less budget", costs.Sub(*f.Amount, *b.Amount)}}})
	}
	if n := len(t.NoBudget); n > 0 {
		out = append(out, AttentionItem{Rule: RuleCostNoBudget, Source: "Cost Plan", Count: n, IDs: append([]string(nil), t.NoBudget...),
			Words: plural(n, "cost line has", "cost lines have") + " no budget amount"})
	}
	return out
}

// lineClaimedOverItem is the rows the Cost Plan tags "over budget": claimed
// to date (invoices, ex GST) above the line's budget, as the ledger flags
// it. A posting line's flag is its own; a group's is its group summary's.
// A line with an unknown budget is never over it. This is not the section
// rule above (contract against budget): which one "over budget" means is an
// open owner question, so both stand, worded apart.
func lineClaimedOverItem(l AttentionLedger) AttentionItem {
	var ids []string
	seen := map[string]bool{}
	for i, s := range l.Summary.Lines {
		if s.Archived || i >= len(l.Lines) {
			continue
		}
		over := s.OverBudget
		if l.Lines[i].Group {
			over = l.Groups[s.ID].OverBudget
		}
		if over && !seen[s.ID] {
			ids = append(ids, s.ID)
			seen[s.ID] = true
		}
	}
	var rest []string
	for id, g := range l.Groups {
		if g.OverBudget && !seen[id] {
			rest = append(rest, id)
		}
	}
	sort.Strings(rest)
	ids = append(ids, rest...)
	return AttentionItem{Rule: RuleLineClaimedOver, Source: "Cost Plan, invoices", Count: len(ids), IDs: ids,
		Words: plural(len(ids), "cost line has", "cost lines have") + " claims to date above the line's budget"}
}

// packageItems are per live package: firms invited with no quote, and
// quotes with readings to check.
func packageItems(pkgs []AttentionPackage) []AttentionItem {
	var out []AttentionItem
	for _, p := range pkgs {
		invited, quoted, review := PackageQuotes(p.Firms)
		// Out to tender and before closing, no quote yet is the normal state
		// of a tender period, not something to chase.
		if invited > 0 && quoted == 0 && (p.Tender == nil || p.Tender.Status != "out_to_tender") {
			out = append(out, AttentionItem{Rule: RulePackageInvitedNoQuote, Source: "Procurement", Count: invited, IDs: []string{p.ID},
				Words: esc(p.Title) + ": " + plural(invited, "firm", "firms") + " invited and no quote received"})
		}
		if review > 0 {
			out = append(out, AttentionItem{Rule: RulePackageQuotesToCheck, Source: "Procurement", Count: review, IDs: []string{p.ID},
				Words: esc(p.Title) + ": " + plural(review, "quote has", "quotes have") + " readings to check"})
		}
	}
	return out
}

// tenderItems are the tender period's rules, one item per rule over every
// package. Business days are Monday to Friday, as the register's are with
// no Program.
func tenderItems(pkgs []AttentionPackage, today string) []AttentionItem {
	if today == "" {
		return nil
	}
	soon, ok := program.BusinessDayAfter(program.Calendar{}, today, 2)
	if !ok {
		return nil
	}
	var closing, quiet, validity, late, thin, addenda, letters []string
	var closingWords, quietWords, validityWords, lateWords, thinWords, addendaWords, lettersWords []string
	quietFirms := 0
	for _, p := range pkgs {
		t := p.Tender
		if t == nil {
			continue
		}
		if t.Status == "out_to_tender" && t.ClosesOn != "" && t.ClosesOn >= today && t.ClosesOn <= soon {
			closing = append(closing, p.ID)
			closingWords = append(closingWords, fmt.Sprintf("%s closes %s, %d of %d tenders received", esc(p.Title), t.ClosesOn, t.Tenders, t.Firms))
		}
		if t.Status == "out_to_tender" {
			n := 0
			for _, f := range p.Firms {
				if f.SentOn == "" || f.Opened || f.Declined || f.Quoted {
					continue
				}
				if due, ok := program.BusinessDayAfter(program.Calendar{}, f.SentOn, 3); ok && due <= today {
					n++
				}
			}
			if n > 0 {
				quiet = append(quiet, p.ID)
				quietFirms += n
				quietWords = append(quietWords, esc(p.Title)+": "+plural(n, "firm", "firms"))
			}
		}
		// Once validity has passed the offers have lapsed; the rule is about
		// the days left to accept, so it stops then.
		// A late tender is taken and compared; the line says it is there.
		if t.Late > 0 && t.Status != "awarded" {
			late = append(late, p.ID)
			lateWords = append(lateWords, esc(p.Title)+": "+plural(t.Late, "late tender", "late tenders"))
		}
		if t.AddendaToCheck > 0 && t.Status != "awarded" {
			addenda = append(addenda, p.ID)
			addendaWords = append(addendaWords, esc(p.Title)+": "+plural(t.AddendaToCheck, "tender", "tenders"))
		}
		if t.Status == "closed" && t.Tenders < 2 {
			thin = append(thin, p.ID)
			thinWords = append(thinWords, esc(p.Title)+": "+plural(t.Tenders, "tender", "tenders"))
		}
		if t.Status == "awarded" && t.LettersUnsent > 0 && t.AwardedOn != "" {
			if due, ok := program.BusinessDayAfter(program.Calendar{}, t.AwardedOn, 5); ok && due <= today {
				letters = append(letters, p.ID)
				lettersWords = append(lettersWords, esc(p.Title)+": "+plural(t.LettersUnsent, "letter", "letters"))
			}
		}
		if t.Status == "closed" && t.ValidUntil != "" && t.ValidUntil >= today && t.ValidUntil <= soon {
			validity = append(validity, p.ID)
			validityWords = append(validityWords, fmt.Sprintf("%s to %s", esc(p.Title), t.ValidUntil))
		}
	}
	var out []AttentionItem
	if len(closing) > 0 {
		out = append(out, AttentionItem{Rule: RuleTenderClosesSoon, Source: "Procurement", Count: len(closing), IDs: closing,
			Words: plural(len(closing), "tender closes", "tenders close") + " within two business days: " + strings.Join(closingWords, "; ")})
	}
	if len(quiet) > 0 {
		out = append(out, AttentionItem{Rule: RuleTenderLinkUnopened, Source: "Procurement", Count: len(quiet), IDs: quiet,
			Words: plural(quietFirms, "firm sent the tender three business days ago has", "firms sent the tender three business days ago have") + " not opened the link: " + strings.Join(quietWords, "; ")})
	}
	if len(late) > 0 {
		out = append(out, AttentionItem{Rule: RuleTenderLate, Source: "Procurement", Count: len(late), IDs: late,
			Words: plural(len(late), "tender period has", "tender periods have") + " a late tender, compared and marked late: " + strings.Join(lateWords, "; ")})
	}
	if len(addenda) > 0 {
		out = append(out, AttentionItem{Rule: RuleTenderAddendaToCheck, Source: "Procurement", Count: len(addenda), IDs: addenda,
			Words: plural(len(addenda), "tender period has", "tender periods have") + " a tender that does not acknowledge an addendum issued before it came, to check: " + strings.Join(addendaWords, "; ")})
	}
	if len(thin) > 0 {
		out = append(out, AttentionItem{Rule: RuleTenderFewerThanTwo, Source: "Procurement", Count: len(thin), IDs: thin,
			Words: plural(len(thin), "tender closed", "tenders closed") + " with fewer than two tenders: " + strings.Join(thinWords, "; ")})
	}
	if len(letters) > 0 {
		out = append(out, AttentionItem{Rule: RuleTenderLettersUnsent, Source: "Procurement", Count: len(letters), IDs: letters,
			Words: plural(len(letters), "tender awarded five business days ago has", "tenders awarded five business days ago have") + " close-out letters not sent: " + strings.Join(lettersWords, "; ")})
	}
	if len(validity) > 0 {
		out = append(out, AttentionItem{Rule: RuleTenderValidityEnds, Source: "Procurement", Count: len(validity), IDs: validity,
			Words: plural(len(validity), "closed tender is", "closed tenders are") + " not awarded, with validity ending within two business days: " + strings.Join(validityWords, "; ")})
	}
	return out
}

// PackageQuotes counts a package's firm cells: firms invited with no quote,
// quotes received, and quotes with readings to check. The no_quote filter
// counts with it too.
func PackageQuotes(firms []AttentionFirm) (invited, quoted, review int) {
	for _, f := range firms {
		if f.Quoted {
			quoted++
		} else {
			invited++
		}
		if f.NeedsReview {
			review++
		}
	}
	return invited, quoted, review
}

func invoiceReviewItem(l AttentionLedger) AttentionItem {
	var ids []string
	for _, inv := range l.Invoices {
		if l.Status[inv.ID] == invoices.StatusNeedsReview {
			ids = append(ids, inv.ID)
		}
	}
	return AttentionItem{Rule: RuleInvoiceNeedsReview, Source: "Invoices", Count: len(ids), IDs: ids,
		Words: plural(len(ids), "invoice needs", "invoices need") + " review"}
}

// invoiceUnallocatedItem is the counted invoices with an amount on no live
// cost line: what the grid's Unallocated row holds.
func invoiceUnallocatedItem(l AttentionLedger) AttentionItem {
	line := map[string]bool{}
	for _, s := range l.Summary.Lines {
		line[s.ID] = true
	}
	var ids []string
	for _, inv := range l.Invoices {
		if !invoices.Counted(inv) {
			continue
		}
		var held int64
		for _, a := range invoices.Shares(inv) {
			if a.LineID != "" && line[a.LineID] && a.Amount != nil {
				held += *a.Amount
			}
		}
		if held != invoices.CountedEx(inv) {
			ids = append(ids, inv.ID)
		}
	}
	return AttentionItem{Rule: RuleInvoiceUnallocated, Source: "Invoices", Count: len(ids), IDs: ids,
		Words:   plural(len(ids), "invoice has", "invoices have") + " amounts on no cost line; the Unallocated row holds %s",
		Figures: []AttentionFigure{{"Unallocated, invoiced to date", centsMoney(l.Summary.Unallocated.Invoiced)}}}
}

// The documents, Program and package sentences keep chat's wording of
// 18 November, plural even for one ("1 documents"): changing chat's words
// is outside this change. Only the cost line count was made singular.

// DocumentNotFiled is a document filing gave up on, with a reason: the
// register's "not filed" row.
func DocumentNotFiled(status string) bool { return status == "not_filed" }

func documentItem(docs []AttentionDocument) AttentionItem {
	var ids []string
	for _, d := range docs {
		if DocumentNotFiled(d.Status) {
			ids = append(ids, d.ID)
		}
	}
	return AttentionItem{Rule: RuleDocumentNotFiled, Source: "Documents", Count: len(ids), IDs: ids,
		Words: plural(len(ids), "document", "documents") + " could not be filed or read"}
}

// ProgramNoDuration is an activity with no duration.
func ProgramNoDuration(kind string, days *int) bool { return kind == "activity" && days == nil }

func programItem(acts []AttentionActivity) AttentionItem {
	var ids []string
	for _, a := range acts {
		if ProgramNoDuration(a.Kind, a.DurationDays) {
			ids = append(ids, a.ID)
		}
	}
	return AttentionItem{Rule: RuleProgramNoDuration, Source: "Program", Count: len(ids), IDs: ids,
		Words: plural(len(ids), "Program row has", "Program rows have") + " no duration, so the finish date is a lower bound"}
}

// completionItem is the Program's planned completion later than the last
// issued project report printed: calendar days on a dated Program, working
// days on a relative one. Unknown on either side, or a Program that changed
// between dated and relative, says nothing.
func completionItem(now, last *AttentionCompletion) AttentionItem {
	if now == nil || last == nil || now.Relative != last.Relative {
		return AttentionItem{}
	}
	days, unit := 0, "day"
	if now.Relative {
		if now.Index == nil || last.Index == nil {
			return AttentionItem{}
		}
		days, unit = *now.Index-*last.Index, "working day"
	} else {
		d, ok := dayDiff(last.Date, now.Date)
		if !ok {
			return AttentionItem{}
		}
		days = d
	}
	if days <= 0 {
		return AttentionItem{}
	}
	return AttentionItem{Rule: RuleCompletionLater, Source: "Program", Count: 1,
		Words: esc(fmt.Sprintf("Planned completion %s is %s later than report %d printed (%s)", now.Label, plural(days, unit, unit+"s"), last.Number, last.Label))}
}

// approvalItem is approvals submitted, not yet determined, whose target
// date has passed. A record with no target date is never past it.
func approvalItem(records []AttentionRecord, today string) AttentionItem {
	var ids []string
	for _, r := range records {
		if r.Kind == "approval" && r.Status == "submitted" && r.TargetDate != "" && today != "" && r.TargetDate < today {
			ids = append(ids, r.ID)
		}
	}
	return AttentionItem{Rule: RuleApprovalPastTarget, Source: "Delivery records", Count: len(ids), IDs: ids,
		Words: plural(len(ids), "approval is", "approvals are") + " submitted, not determined and past the target date"}
}

// rfiOverdueItem is the RFIs past their due date.
func rfiOverdueItem(records []AttentionRecord) AttentionItem {
	var ids []string
	for _, r := range records {
		if RFIOverdue(r) {
			ids = append(ids, r.ID)
		}
	}
	return AttentionItem{Rule: RuleRFIOverdue, Source: "Register", Count: len(ids), IDs: ids,
		Words: plural(len(ids), "RFI is", "RFIs are") + " past the response date"}
}

// registerItem is the register rows one rule matches, in one sentence.
func registerItem(records []AttentionRecord, rule string, match func(AttentionRecord) bool, one, many, rest string) AttentionItem {
	var ids []string
	for _, r := range records {
		if match(r) {
			ids = append(ids, r.ID)
		}
	}
	return AttentionItem{Rule: rule, Source: "Register", Count: len(ids), IDs: ids, Words: plural(len(ids), one, many) + rest}
}

// registerToCheckItem is register rows with a possible answer to check.
func registerToCheckItem(records []AttentionRecord) AttentionItem {
	var ids []string
	for _, r := range records {
		if r.ToCheck {
			ids = append(ids, r.ID)
		}
	}
	return AttentionItem{Rule: RuleRegisterToCheck, Source: "Register", Count: len(ids), IDs: ids,
		Words: plural(len(ids), "register row has", "register rows have") + " a possible answer to check"}
}

// conditionItem is the conditions one of the two gate rules holds for.
func conditionItem(records []AttentionRecord, today, rule string, holds func(AttentionRecord, string) bool, one, many, words string) AttentionItem {
	var ids []string
	for _, r := range records {
		if holds(r, today) {
			ids = append(ids, r.ID)
		}
	}
	return AttentionItem{Rule: rule, Source: "Register", Count: len(ids), IDs: ids, Words: plural(len(ids), one, many) + esc(words)}
}

// plural is "1 cost line has" or "3 cost lines have".
func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// esc keeps a record's own words (a title, a label) from being read as a
// format verb in Words.
func esc(s string) string { return strings.ReplaceAll(s, "%", "%%") }

// centsMoney is whole cents as Money, sign kept once.
func centsMoney(c int64) costs.Money {
	sign := ""
	if c < 0 {
		sign, c = "-", -c
	}
	return costs.Money(fmt.Sprintf("%s%d.%02d", sign, c/100, c%100))
}

// held reports a variation claim whose result waits for the principal.
func held(it delivery.Item) bool {
	r := delivery.VariationClaim(it.Content).Result
	return r != nil && r.Held && delivery.Open(it.Kind, it.Status)
}

// AttentionRecordOf is one register row as the rules read it. Chat's
// attention read and the project report both convert with it.
func AttentionRecordOf(it delivery.Item) AttentionRecord {
	late, target := 0, ""
	if it.LateDays != nil {
		late = *it.LateDays
	}
	if it.TargetDate != nil {
		target = *it.TargetDate
	}
	return AttentionRecord{ID: it.ID, Kind: it.Kind, Status: it.Status, TargetDate: target, LateDays: late, ToCheck: len(it.Readings) > 0,
		Gate: delivery.Condition(it.Content).Stage, Held: held(it)}
}
