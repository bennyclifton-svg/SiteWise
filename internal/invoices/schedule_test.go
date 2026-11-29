package invoices

import (
	"testing"
	"time"
)

// The owner's own payment schedule, claim 04 of an early works contract
// (docs/plans/2026-11-26-payment-schedules.md, section 2.2): five works
// lines, four provisional sums, four variations and four claims. The lines'
// sums, what is complete, retention and the payment list are the
// schedule's. How the first three claims split across lines is this
// fixture's: any split that pays 380,006.45, 450,780.90 and 169,757.30
// would do.

func sheetCents(n int64) *int64 { return &n }

// sumsOf are the contract values of the cost lines a breakdown stands for.
func sumsOf(lines []BreakdownLine) []*int64 {
	out := make([]*int64, 0, len(lines))
	for _, l := range lines {
		out = append(out, l.Amount)
	}
	return out
}

func goldenLines() []BreakdownLine {
	return []BreakdownLine{
		{ID: "w1", Section: SectionWorks, Label: "Demolition", Amount: sheetCents(74801700)},
		{ID: "w2", Section: SectionWorks, Label: "Tree felling", Amount: sheetCents(13455000)},
		{ID: "w3", Section: SectionWorks, Label: "Containers", Amount: sheetCents(1652000)},
		{ID: "w4", Section: SectionWorks, Label: "New containers", Amount: sheetCents(1078000)},
		{ID: "w5", Section: SectionWorks, Label: "Labour", Amount: sheetCents(987500)},
		{ID: "p1", Section: SectionProvisional, Label: "Fill, 40 tonne", Note: "actual 30.31 tonne", Amount: sheetCents(480000), Final: true},
		{ID: "p2", Section: SectionProvisional, Label: "Fill, 20 tonne", Amount: sheetCents(760000), Final: true},
		{ID: "p3", Section: SectionProvisional, Label: "Leaf litter", Amount: sheetCents(3250000), Final: true},
		{ID: "p4", Section: SectionProvisional, Label: "Arborist", Amount: sheetCents(3000000), Final: true},
	}
}

func goldenVariations() []Variation {
	v := func(id, number string, approved int64) Variation {
		return Variation{ID: id, PackageID: "ew", AwardID: "A", LineID: "w1", Number: number, Title: "Variation", Status: VariationApproved, Approved: &approved}
	}
	return []Variation{v("v1", "V01", 300000), v("v2", "V02", 3373500), v("v3", "V03", 1763000), v("v4", "V04", 201400)}
}

// goldenClaims are the four claims as the ledger worked them out. Every row
// is assessed as claimed. rows4 are claim 04's rows; issue4 issues it.
func goldenClaims(rows4 []ClaimRow, issue4 bool) []SheetClaim {
	row := func(key string, toDate int64) ClaimRow {
		r := ClaimRow{ID: key, Label: key, ToDate: &toDate, Assessed: &toDate}
		switch key[0] {
		case 'v':
			r.Kind, r.VariationID = RowVariation, key
		case 'r':
			r.Kind = RowRetention
		default:
			r.Kind, r.LineID = RowContract, key
		}
		return r
	}
	if rows4 == nil {
		// Claim 04 prints the works and nothing else; retention held falls to nil.
		rows4 = []ClaimRow{row("w1", 74801700), row("w2", 13455000), row("w3", 1652000), row("w4", 1078000), row("w5", 987500), row("retention", 0)}
	}
	day := func(d int) time.Time { return time.Date(2026, 3, d, 0, 0, 0, 0, time.UTC) }
	claims := []SheetClaim{
		{ID: "c1", Number: "001", Period: "MAR26", InvoiceNo: "8514", InvoiceDate: "2026-03-26",
			Rows: []ClaimRow{row("w1", 38000000), row("w2", 2300000), row("retention", 2299355)}},
		{ID: "c2", Number: "002", Period: "APR26", InvoiceNo: "8569", InvoiceDate: "2026-04-24",
			Rows: []ClaimRow{row("w1", 74801700), row("w2", 9022025), row("w3", 1652000), row("w4", 1078000), row("p1", 363720), row("p2", 760000), row("retention", 4598710)}},
		// Claim 03 leaves five lines out; they keep what was certified.
		{ID: "c3", Number: "003", Period: "MAY26", InvoiceNo: "8617", InvoiceDate: "2026-05-28",
			Rows: []ClaimRow{row("w2", 13455000), row("w5", 987500), row("p3", 3250000), row("p4", 368000), row("v1", 300000), row("v2", 3373500), row("v3", 1763000), row("v4", 201400), row("retention", 2299355)}},
		{ID: "c4", Number: "004", Period: "AUG26", InvoiceNo: "8642", InvoiceDate: "2026-08-12", Rows: rows4},
	}
	var inputs []ClaimInput
	for i, c := range claims {
		in := ClaimInput{ID: c.ID, PackageID: "ew", Created: day(i + 1), Rows: c.Rows}
		if i < 3 || issue4 {
			in.Issued, in.IssuedAt = true, day(i+10)
			claims[i].IssuedOn, claims[i].ReportID, claims[i].VersionID = "2026-08-18", "R"+c.ID, "V"+c.ID
		}
		inputs = append(inputs, in)
	}
	line, status := map[string]string{}, map[string]string{}
	for _, v := range goldenVariations() {
		line[v.ID], status[v.ID] = v.LineID, v.Status
	}
	figures := ClaimLedger(inputs, line, status, map[string]*int64{})
	for i := range claims {
		claims[i].Figures = figures[claims[i].ID]
	}
	return claims
}

func goldenSheet(rows4 []ClaimRow) ScheduleSheet {
	rate := 500
	return BuildSheet(SheetInput{Lines: goldenLines(), Variations: goldenVariations(), Terms: RetentionTerms{RateBP: &rate, Base: RetentionBaseWorks},
		Claims: goldenClaims(rows4, false), ClaimID: "c4"})
}

func wantCents(t *testing.T, what string, got *int64, want int64) {
	t.Helper()
	if got == nil {
		t.Errorf("%s: unknown, want %s", what, DisplayCents(want))
		return
	}
	if *got != want {
		t.Errorf("%s: %s, want %s", what, DisplayCents(*got), DisplayCents(want))
	}
}

func section(t *testing.T, s ScheduleSheet, kind string) SheetSection {
	t.Helper()
	for _, sec := range s.Sections {
		if sec.Kind == kind {
			return sec
		}
	}
	t.Fatalf("no %s section", kind)
	return SheetSection{}
}

func TestSheetSectionsAreTheOwnersSchedule(t *testing.T) {
	s := goldenSheet(nil)
	for _, want := range []struct {
		kind                  string
		let, completed, prior int64
		lets                  []int64
		percents              []string
	}{
		{SectionWorks, 91974200, 91974200, 91974200, []int64{74801700, 13455000, 1652000, 1078000, 987500}, []string{"100.0", "100.0", "100.0", "100.0", "100.0"}},
		{SectionProvisional, 7490000, 4741720, 4741720, []int64{480000, 760000, 3250000, 3000000}, []string{"75.8", "100.0", "100.0", "12.3"}},
		{SectionVariations, 5637900, 5637900, 5637900, []int64{300000, 3373500, 1763000, 201400}, []string{"100.0", "100.0", "100.0", "100.0"}},
	} {
		sec := section(t, s, want.kind)
		wantCents(t, want.kind+" total let", sec.TotalLet, want.let)
		wantCents(t, want.kind+" completed to date", sec.Completed, want.completed)
		wantCents(t, want.kind+" less prior", &sec.Prior, want.prior)
		wantCents(t, want.kind+" this claim", sec.ThisClaim, 0)
		if len(sec.Lines) != len(want.lets) {
			t.Fatalf("%s: %d lines, want %d", want.kind, len(sec.Lines), len(want.lets))
		}
		for i, l := range sec.Lines {
			wantCents(t, l.Label+" total let", l.TotalLet, want.lets[i])
			wantCents(t, l.Label+" this claim", l.ThisClaim, 0)
			if l.Percent != want.percents[i] {
				t.Errorf("%s: %s%%, want %s%%", l.Label, l.Percent, want.percents[i])
			}
		}
	}
	wantCents(t, "total let", s.TotalLet, 105102100)
	wantCents(t, "completed to date", s.Completed, 102353820)
	wantCents(t, "less prior", &s.Prior, 102353820)
	wantCents(t, "this claim", s.ThisClaim, 0)
	if !s.PaidInFull {
		t.Error("nothing is below claimed, so the claim is paid in full")
	}
	if note := section(t, s, SectionProvisional).Lines[0].Note; note != "actual 30.31 tonne" {
		t.Errorf("the provisional sum's note is %q", note)
	}
}

func TestSheetRetentionIsHeldAndReturnedAgainstTheContractsTerms(t *testing.T) {
	r := goldenSheet(nil).Retention
	wantCents(t, "limit, 5% of the works sub total", r.Limit, 4598710)
	wantCents(t, "held before this claim", &r.HeldBefore, 2299355)
	wantCents(t, "held this claim (a return is negative)", r.Held, -2299355)
	wantCents(t, "held to date", r.HeldToDate, 0)
	if r.Percent != "2.5" {
		t.Errorf("this claim's movement is %s%% of the base, want 2.5%%", r.Percent)
	}
}

func TestSheetPaymentListIsEveryCertifiedClaimAndThisOne(t *testing.T) {
	s := goldenSheet(nil)
	wantCents(t, "total claim inc retention, ex GST", s.Net, 2299355)
	wantCents(t, "GST", s.GST, 229936)
	wantCents(t, "payable", s.Payable, 2529291)
	want := []struct {
		period, number, invoice, date string
		ex, gst, inc                  int64
	}{
		{"MAR26", "001", "8514", "2026-03-26", 38000645, 3800065, 41800710},
		{"APR26", "002", "8569", "2026-04-24", 45078090, 4507809, 49585899},
		{"MAY26", "003", "8617", "2026-05-28", 16975730, 1697573, 18673303},
		{"AUG26", "004", "8642", "2026-08-12", 2299355, 229936, 2529291},
	}
	if len(s.Payments) != len(want) {
		t.Fatalf("%d payment rows, want %d", len(s.Payments), len(want))
	}
	for i, w := range want {
		p := s.Payments[i]
		if p.Period != w.period || p.Number != w.number || p.InvoiceNo != w.invoice || p.InvoiceDate != w.date {
			t.Errorf("row %d is %s %s %s %s", i+1, p.Period, p.Number, p.InvoiceNo, p.InvoiceDate)
		}
		wantCents(t, w.period+" value", p.Ex, w.ex)
		wantCents(t, w.period+" GST", p.GST, w.gst)
		wantCents(t, w.period+" value inc GST", p.Inc, w.inc)
		if p.Current != (i == 3) {
			t.Errorf("row %d current is %v", i+1, p.Current)
		}
	}
	// The totals are the sum of the rows (owner decision 3). The owner's
	// schedule prints 102,353.82 and 1,125,892.02, a cent less than its own
	// rows add to.
	wantCents(t, "payment list, ex GST", s.Paid.Ex, 102353820)
	wantCents(t, "payment list, GST", s.Paid.GST, 10235383)
	wantCents(t, "payment list, inc GST", s.Paid.Inc, 112589203)
}

func TestSheetLineCutBelowClaimedAsksForItsReason(t *testing.T) {
	claimed, assessed, zero := int64(74801700), int64(59841360), int64(0) // 80% of the line
	s := goldenSheet([]ClaimRow{
		{ID: "r1", Kind: RowContract, Label: "Demolition", LineID: "w1", ToDate: &claimed, Assessed: &assessed},
		{ID: "r2", Kind: RowRetention, Label: "Retention", ToDate: &zero, Assessed: &zero},
	})
	l := section(t, s, SectionWorks).Lines[0]
	wantCents(t, "completed to date", l.Completed, 59841360)
	wantCents(t, "this claim", l.ThisClaim, -14960340)
	wantCents(t, "claimed to date", l.ClaimedToDate, 74801700)
	if l.Percent != "80.0" || !l.BelowClaimed || l.RowID != "r1" {
		t.Errorf("line is %s%%, below claimed %v, row %q", l.Percent, l.BelowClaimed, l.RowID)
	}
	if s.PaidInFull {
		t.Error("a line below claimed is not paid in full")
	}
	// The sheet and the ledger cannot disagree on what the schedule pays.
	gross := goldenClaims([]ClaimRow{
		{ID: "r1", Kind: RowContract, Label: "Demolition", LineID: "w1", ToDate: &claimed, Assessed: &assessed},
		{ID: "r2", Kind: RowRetention, Label: "Retention", ToDate: &zero, Assessed: &zero},
	}, false)[3].Figures.Gross
	wantCents(t, "sheet's this claim against the ledger's gross", s.ThisClaim, *gross)
}

func TestSheetLineNotYetAssessedLeavesTheTotalsUnknown(t *testing.T) {
	claimed := int64(74801700)
	s := goldenSheet([]ClaimRow{{ID: "r1", Kind: RowContract, Label: "Demolition", LineID: "w1", ToDate: &claimed}})
	works := section(t, s, SectionWorks)
	if works.Lines[0].Completed != nil || works.Lines[0].Percent != "" || works.Completed != nil || s.Completed != nil || s.ThisClaim != nil || s.Net != nil {
		t.Errorf("an unassessed line must leave its figures unknown: %+v", works.Lines[0])
	}
	// The lines the claim left out still print what was certified.
	wantCents(t, "a line the claim left out", works.Lines[1].Completed, 13455000)
	if s.Retention.Held == nil || *s.Retention.Held != 0 {
		t.Error("with no retention row, nothing is held or returned this claim")
	}
}

func TestSheetUnknownSumLeavesPercentAndTotalLetUnknown(t *testing.T) {
	lines := goldenLines()
	lines[1].Amount = nil
	s := BuildSheet(SheetInput{Lines: lines, Variations: goldenVariations(), Claims: goldenClaims(nil, false), ClaimID: "c4"})
	works := section(t, s, SectionWorks)
	if works.Lines[1].TotalLet != nil || works.Lines[1].Percent != "" || works.TotalLet != nil || s.TotalLet != nil {
		t.Errorf("an unknown sum must stay unknown: line %+v", works.Lines[1])
	}
	wantCents(t, "completed still adds up", s.Completed, 102353820)
	if s.Retention.Limit != nil || s.Retention.Percent != "" {
		t.Error("with no retention terms there is no limit and no percent")
	}
}

func TestSheetRowOnNoLineIsListedSoTheTotalsStillAdd(t *testing.T) {
	stray, zero := int64(120000), int64(0)
	rows := []ClaimRow{
		{ID: "r1", Kind: RowContract, Label: "Site shed hire", ToDate: &stray, Assessed: &stray},
		{ID: "r2", Kind: RowRetention, Label: "Retention", ToDate: &zero, Assessed: &zero},
	}
	s := goldenSheet(rows)
	un := section(t, s, SectionUnplaced)
	if len(un.Lines) != 1 || un.Lines[0].Label != "Site shed hire" {
		t.Fatalf("unplaced lines: %+v", un.Lines)
	}
	wantCents(t, "the unplaced row this claim", un.Lines[0].ThisClaim, 120000)
	wantCents(t, "this claim", s.ThisClaim, *goldenClaims(rows, false)[3].Figures.Gross)
}

func TestSheetVariationNotApprovedHasNoSum(t *testing.T) {
	vs := append(goldenVariations(), Variation{ID: "v5", PackageID: "ew", AwardID: "A", LineID: "w1", Number: "V05", Title: "Extra fence", Status: VariationSubmitted})
	amount, zero := int64(50000), int64(0)
	rows := []ClaimRow{
		{ID: "r1", Kind: RowVariation, Label: "V05", VariationID: "v5", ToDate: &amount, Assessed: &amount},
		{ID: "r2", Kind: RowRetention, Label: "Retention", ToDate: &zero, Assessed: &zero},
	}
	s := BuildSheet(SheetInput{Lines: goldenLines(), Variations: vs, Claims: goldenClaims(rows, false), ClaimID: "c4"})
	lines := section(t, s, SectionVariations).Lines
	last := lines[len(lines)-1]
	if len(lines) != 5 || last.Label != "V05 Extra fence" || last.TotalLet != nil || !last.NotApproved {
		t.Errorf("the unapproved variation's line: %+v", last)
	}
	if s.TotalLet != nil {
		t.Error("total let is unknown while a claimed variation has no approved sum")
	}
}

func TestContractSummaryIsTheReportsRow(t *testing.T) {
	c := SummariseContract(sumsOf(goldenLines()), goldenLines(), goldenVariations(), goldenClaims(nil, true))
	wantCents(t, "original", c.Original, 99464200)
	wantCents(t, "variations", &c.Variations, 5637900)
	wantCents(t, "provisional sums marked final, completed less the sum", &c.Provisional, -2748280)
	wantCents(t, "total let", c.TotalLet, 105102100)
	wantCents(t, "adjusted", c.Adjusted, 102353820)
	wantCents(t, "certified", &c.Certified, 102353820)
	wantCents(t, "retention held", &c.Retention, 0)
	wantCents(t, "paid", &c.Paid, 102353820)
	if c.Latest == nil || c.Latest.ClaimID != "c4" || c.Latest.Number != "004" || c.Latest.VersionID != "Vc4" || c.Latest.ExGST != 2299355 || c.Latest.IncGST != 2529291 {
		t.Errorf("latest issued schedule: %+v", c.Latest)
	}
}

func TestContractSummaryBeforeAnyClaimCarriesTheAllowances(t *testing.T) {
	lines := goldenLines()
	for i := range lines {
		lines[i].Final = false
	}
	c := SummariseContract(sumsOf(lines), lines, goldenVariations(), nil)
	wantCents(t, "adjusted, nothing final", c.Adjusted, 105102100)
	if c.Provisional != 0 || c.Certified != 0 || c.Paid != 0 || c.Latest != nil {
		t.Errorf("a contract with no claims: %+v", c)
	}
	lines[0].Amount = nil
	if c := SummariseContract(sumsOf(lines), lines, nil, nil); c.Original != nil || c.TotalLet != nil || c.Adjusted != nil {
		t.Errorf("an unknown line leaves the sums unknown: %+v", c)
	}
}

func TestPeriodLabel(t *testing.T) {
	for date, want := range map[string]string{"2026-08-12": "AUG26", "2026-04-24": "APR26", "": "", "12/08/2026": ""} {
		if got := PeriodLabel(date); got != want {
			t.Errorf("PeriodLabel(%q) = %q, want %q", date, got, want)
		}
	}
}

// Slice 3: the breakdown has its own lines. A stored line carries its own
// ledger key, and a claim row sits on it by its breakdown line.

func breakdownRow(id, on string, toDate int64) ClaimRow {
	return ClaimRow{ID: id, Kind: RowContract, Label: id, LineID: "cost-1", BreakdownID: on, ToDate: &toDate, Assessed: &toDate}
}

func breakdownSheet(lines []BreakdownLine, rows []ClaimRow) (ScheduleSheet, ClaimFigures) {
	in := ClaimInput{ID: "c1", PackageID: "p", Rows: rows}
	f := ClaimLedger([]ClaimInput{in}, nil, nil, map[string]*int64{})["c1"]
	return BuildSheet(SheetInput{Lines: lines, Claims: []SheetClaim{{ID: "c1", Received: "2026-08-12", Rows: rows, Figures: f}}, ClaimID: "c1"}), f
}

func TestSheetPlacesRowsOnTheirBreakdownLines(t *testing.T) {
	lines := []BreakdownLine{
		{ID: "a", Key: BreakdownKey("a"), Section: SectionWorks, Label: "Demolition", Amount: sheetCents(600000)},
		{ID: "b", Key: BreakdownKey("b"), Section: SectionProvisional, Label: "Rock", Amount: sheetCents(400000)},
	}
	// Two rows on one cost line, each on its own breakdown line; a third names the cost line only.
	stray := int64(5000)
	s, f := breakdownSheet(lines, []ClaimRow{breakdownRow("r1", "a", 300000), breakdownRow("r2", "b", 100000),
		{ID: "r3", Kind: RowContract, Label: "Extra", LineID: "cost-1", ToDate: &stray, Assessed: &stray}})
	wantCents(t, "works completed", section(t, s, SectionWorks).Lines[0].Completed, 300000)
	wantCents(t, "provisional completed", section(t, s, SectionProvisional).Lines[0].Completed, 100000)
	if un := section(t, s, SectionUnplaced); len(un.Lines) != 1 || un.Lines[0].RowID != "r3" {
		t.Fatalf("a row on the cost line but on no breakdown line is not placed: %+v", un.Lines)
	}
	wantCents(t, "the sheet against the ledger", s.ThisClaim, *f.Gross)
	if f.After[BreakdownKey("a")] != 0 || section(t, s, SectionWorks).Lines[0].Key != BreakdownKey("a") {
		t.Errorf("an unissued claim certifies nothing, and the line keeps its key: %+v", f.After)
	}
}

func TestSheetProvisionalSumOverItsAllowanceAndFinal(t *testing.T) {
	// Marked final in May; the claim came in on 12 August.
	lines := []BreakdownLine{{ID: "b", Key: BreakdownKey("b"), Section: SectionProvisional, Label: "Rock", Amount: sheetCents(400000), Final: true, FinalOn: "2026-05-28"}}
	s, _ := breakdownSheet(lines, []ClaimRow{breakdownRow("r1", "b", 450000)})
	l := section(t, s, SectionProvisional).Lines[0]
	wantCents(t, "over the allowance by", l.OverBy, 50000)
	if !l.Final || !l.FinalClaimed {
		t.Errorf("a sum marked final and claimed again is flagged: %+v", l)
	}
	// Marked final while this claim was being scheduled: that is settling it, not claiming it again.
	lines[0].FinalOn = "2026-08-18"
	s, _ = breakdownSheet(lines, []ClaimRow{breakdownRow("r1", "b", 450000)})
	if l := section(t, s, SectionProvisional).Lines[0]; !l.Final || l.FinalClaimed {
		t.Errorf("the claim a sum is settled on is not flagged: %+v", l)
	}
	lines[0].FinalOn = "2026-05-28"
	s, _ = breakdownSheet(lines, []ClaimRow{breakdownRow("r1", "b", 400000)})
	if l := section(t, s, SectionProvisional).Lines[0]; l.OverBy != nil {
		t.Errorf("a sum spent exactly is not over: %+v", l)
	}
}

func TestSheetRetiredLineShowsOnlyWhileItHasHistory(t *testing.T) {
	lines := []BreakdownLine{
		{ID: "a", Key: BreakdownKey("a"), Section: SectionWorks, Label: "Kept", Amount: sheetCents(100)},
		{ID: "x", Key: BreakdownKey("x"), Section: SectionWorks, Label: "Retired, never claimed", Amount: sheetCents(100), Retired: true},
		{ID: "y", Key: BreakdownKey("y"), Section: SectionWorks, Label: "Retired, claimed", Amount: sheetCents(100), Retired: true},
	}
	s, _ := breakdownSheet(lines, []ClaimRow{breakdownRow("r1", "y", 40)})
	works := section(t, s, SectionWorks)
	if len(works.Lines) != 2 || works.Lines[0].Label != "Kept" || works.Lines[1].Label != "Retired, claimed" {
		t.Fatalf("lines: %+v", works.Lines)
	}
	// What is let is the live lines'; the retired line still shows its money.
	wantCents(t, "total let", works.TotalLet, 100)
	wantCents(t, "completed", works.Completed, 40)
}

func TestBreakdownFromTenderKeepsTheSplitOnlyWhenItAddsUp(t *testing.T) {
	parts := []TenderPart{{Label: "Demolition", Kind: "base", Amount: 600000}, {Label: "Rock, 40 t", Kind: "ps", Amount: 300000}, {Label: "Door hardware", Kind: "pc", Amount: 100000}}
	lines, ok := BreakdownFromTender(sheetCents(1000000), parts)
	if !ok || len(lines) != 3 || lines[0].Section != SectionWorks || lines[1].Section != SectionProvisional || lines[2].Section != SectionProvisional || lines[1].Label != "Rock, 40 t" {
		t.Fatalf("split: %v %+v", ok, lines)
	}
	wantCents(t, "a part's sum", lines[1].Amount, 300000)
	if _, ok := BreakdownFromTender(sheetCents(1000001), parts); ok {
		t.Error("a split a cent out is not kept")
	}
	if _, ok := BreakdownFromTender(nil, parts); ok {
		t.Error("an unknown contract value has no split")
	}
	if _, ok := BreakdownFromTender(sheetCents(600000), parts[:1]); ok {
		t.Error("one base line is the line itself, not a split")
	}
	if lines, ok := BreakdownFromTender(sheetCents(300000), parts[1:2]); !ok || lines[0].Section != SectionProvisional {
		t.Error("a line that is one provisional sum is provisional")
	}
}

func TestContractSummaryTakesAFinalSumByItsOwnKey(t *testing.T) {
	lines := []BreakdownLine{{ID: "b", Key: BreakdownKey("b"), Section: SectionProvisional, Label: "Rock", Amount: sheetCents(400000), Final: true}}
	rows := []ClaimRow{breakdownRow("r1", "b", 250000)}
	in := ClaimInput{ID: "c1", PackageID: "p", Rows: rows, Issued: true, IssuedAt: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)}
	f := ClaimLedger([]ClaimInput{in}, nil, nil, map[string]*int64{})["c1"]
	c := SummariseContract(sumsOf(lines), lines, nil, []SheetClaim{{ID: "c1", Rows: rows, Figures: f}})
	wantCents(t, "provisional adjustment", &c.Provisional, -150000)
	wantCents(t, "adjusted", c.Adjusted, 250000)
}

// Slice 4: the contract's retention terms show on the sheet, and a claim on
// a contract with terms is open until it says what it holds or returns.
func TestSheetRetentionTermsAndTheOpenClaim(t *testing.T) {
	r := goldenSheet(nil).Retention
	if r.RateBP == nil || *r.RateBP != 500 || r.BaseKind != RetentionBaseWorks || r.Open {
		t.Fatalf("terms on the golden sheet: %+v", r)
	}
	wantCents(t, "the base, the works sub total", r.Base, 91974200)
	// Claim 04 again, printing no retention row.
	toDate := int64(74801700)
	r = goldenSheet([]ClaimRow{{ID: "r1", Kind: RowContract, Label: "Demolition", LineID: "w1", ToDate: &toDate, Assessed: &toDate}}).Retention
	if !r.Open {
		t.Error("with terms on the contract, a claim that has not said its retention is open")
	}
	// Without terms nothing is asked of the claim.
	s := BuildSheet(SheetInput{Lines: goldenLines(), Variations: goldenVariations(), Claims: goldenClaims([]ClaimRow{{ID: "r1", Kind: RowContract, Label: "Demolition", LineID: "w1", ToDate: &toDate, Assessed: &toDate}}, false), ClaimID: "c4"})
	if s.Retention.Open || s.Retention.RateBP != nil || s.Retention.BaseKind != "" {
		t.Errorf("no terms: %+v", s.Retention)
	}
}

func TestCompanyNumberCheck(t *testing.T) {
	for typed, ok := range map[string]bool{"": true, "51 824 753 556": true, "605 081 488": true, "605 0814 883": false, "51 824 753 557": false, "12": false} {
		if got := CompanyNumberCheck(typed); (got == "") != ok {
			t.Errorf("CompanyNumberCheck(%q) = %q", typed, got)
		}
	}
}
