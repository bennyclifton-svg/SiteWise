package httpapi

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"sitewise/internal/agent"
	"sitewise/internal/delivery"
	"sitewise/internal/reports"
	"sitewise/internal/store"
)

// The brief (plan 2026-12-02, Slice 4): "brief me" is answered by Go with no
// model call, from the rollups the screens read: the register's rows with
// With and days late, the claims' payment schedule dates
// (invoices.ScheduleDue through the ledger), the tenders' states, the
// project's mail and reports.Attention. At most seven lines, most urgent
// first, each a link that moves the screen. Every date and count is Go's;
// no line judges ("at risk", "fine"). This file imports the agent package
// for its event types only; nothing here reaches the model.

// briefPhrases are the whole messages that ask for the brief.
var briefPhrases = map[string]bool{"brief me": true, "brief": true, "the brief": true, "my brief": true, "morning brief": true, "the morning brief": true,
	"give me the brief": true, "give me my brief": true, "what needs me": true, "what needs me today": true, "what needs my attention": true,
	"what needs my attention today": true, "what's on today": true, "whats on today": true, "what is on today": true}

// briefAsked reads the PM's whole message: a leading "ok", "hey" or "so"
// and a trailing "please" or "thanks" are allowed, as in confirmation.
func briefAsked(text string) bool {
	return briefPhrases[strings.Join(trimCourtesy(text), " ")]
}

// trimCourtesy is a message's words, lower case, with its punctuation and
// a leading "ok"/"hey"/"so" and a trailing "please"/"thanks" taken off.
func trimCourtesy(text string) []string {
	s := strings.ToLower(strings.ReplaceAll(text, "’", "'"))
	s = strings.NewReplacer(",", " ", ".", " ", "!", " ", "?", " ").Replace(s)
	words := strings.Fields(s)
	if len(words) > 0 {
		switch words[0] {
		case "ok", "okay", "hey", "so":
			words = words[1:]
		}
	}
	if n := len(words); n > 0 && (words[n-1] == "please" || words[n-1] == "thanks") {
		words = words[:n-1]
	}
	return words
}

// maxBriefLines is the most lines a brief shows.
const maxBriefLines = 7

// briefPart says what a brief reads. The project's brief reads everything;
// the Projects page reads all but the attention list's other records; the
// strip's placeholder reads only what its count needs.
type briefPart int

const (
	briefFull  briefPart = iota // register, ledger, tenders, mail, attention
	briefHome                   // register, ledger, tenders, mail
	briefCount                  // register, ledger
)

// briefLine is one line of the brief: its text and screen move, a shorter
// form for the Projects page, and its words for the ear.
type briefLine struct {
	agent.Line
	short, say string
}

// brief is a project's brief.
type brief struct {
	Lines []briefLine
	// Needs counts what is the PM's: rows overdue with them, their
	// reminders due, rows due with them this week, and claims waiting for a
	// payment schedule, and what a work run prepared for their click.
	// Prepared is that last count alone.
	Needs, OverdueMine, Reminders, Prepared int
	// rank orders projects worst first on the Projects page.
	rank [5]int
}

// Text is the brief's lines, one a line, or Go's words for nothing.
func (b brief) Text() string {
	if len(b.Lines) == 0 {
		return "Nothing is owed today."
	}
	out := make([]string, len(b.Lines))
	for i, l := range b.Lines {
		out[i] = l.Text
	}
	return strings.Join(out, "\n")
}

// Say is one or two sentences for a spoken turn: how many things are the
// PM's, then the first two lines.
func (b brief) Say() string {
	if len(b.Lines) == 0 {
		return "Nothing is owed today."
	}
	var parts []string
	switch {
	case b.Needs == 1:
		parts = append(parts, "One thing needs you.")
	case b.Needs > 1:
		parts = append(parts, capital(numberWord(b.Needs))+" things need you.")
	}
	for i, l := range b.Lines {
		if i == 2 {
			break
		}
		parts = append(parts, l.say)
	}
	return strings.Join(parts, " ")
}

// Answer is the brief as chat's answer: the text, a link per line and the
// words for the ear.
func (b brief) Answer() *agent.Answer {
	a := &agent.Answer{Text: b.Text(), Say: b.Say()}
	for _, l := range b.Lines {
		a.Lines = append(a.Lines, l.Line)
	}
	return a
}

// projectBrief reads one project's rollups at the same time and writes its
// brief. since is when mail counts from; sinceTurn says it is the PM's
// previous chat turn rather than 24 hours ago.
func projectBrief(ctx context.Context, d Deps, who opActor, project string, part briefPart, since time.Time, sinceTurn bool) (brief, error) {
	today := todaySydney()
	var (
		wg              sync.WaitGroup
		items           []delivery.Item
		mail            []store.MailMessage
		in              reports.AttentionInput
		runs            []store.WorkRun
		itemErr, inErr  error
		mailErr, runErr error
		attentionParts  = attentionLedger
		withAttention   = part == briefFull
		withTendersMail = part != briefCount
	)
	switch part {
	case briefFull:
		attentionParts = attentionAll &^ attentionDelivery
	case briefHome:
		attentionParts = attentionLedger | attentionPackages
	}
	wg.Add(3)
	go func() {
		defer wg.Done()
		items, itemErr = d.Store.ReadDelivery(ctx, who.OrgID, project)
	}()
	go func() {
		defer wg.Done()
		runs, runErr = d.Store.WorkRuns(ctx, who.OrgID, project, 30)
	}()
	go func() {
		defer wg.Done()
		in, inErr = loadAttention(ctx, d, who, project, attentionParts)
	}()
	if withTendersMail {
		wg.Add(1)
		go func() {
			defer wg.Done()
			mail, mailErr = d.Store.MailMessages(ctx, who.OrgID, project, store.MailFilter{Limit: 200})
		}()
	}
	wg.Wait()
	if itemErr != nil {
		return brief{}, itemErr
	}
	// A record that could not be read leaves its lines silent, as chat's
	// attention read does; the register's lines still stand.
	for _, err := range []error{inErr, mailErr, runErr} {
		if err != nil {
			d.Log.Printf("chat brief: a read failed: %v", err)
		}
	}
	if withAttention {
		var err error
		if in.Delivery, err = deliveryRecords(ctx, d, who, project, items); err != nil {
			d.Log.Printf("chat brief: consent gates: %v", err)
		}
	}
	return composeBrief(briefInput{Today: today, User: who.UserID, Items: items, Attention: in, Mail: mail, Since: since,
		SinceTurn: sinceTurn, Tenders: withTendersMail, WithAttention: withAttention, Runs: runs}), nil
}

// briefInput is everything the brief is written from, already read.
type briefInput struct {
	Today, User string
	Items       []delivery.Item
	Attention   reports.AttentionInput
	Mail        []store.MailMessage
	// Since is when mail counts from: the PM's previous chat turn or 24
	// hours ago, whichever is later. SinceTurn says it is the turn.
	Since     time.Time
	SinceTurn bool
	// Tenders says the tenders and mail were read; WithAttention that the
	// attention list's records were.
	Tenders, WithAttention bool
	// Runs are the project's latest work runs, with how many of each one's
	// changes still wait for a click.
	Runs []store.WorkRun
}

// composeBrief writes the brief. It is pure: every figure is in its input.
func composeBrief(in briefInput) brief {
	var b brief
	add := func(l briefLine) {
		if len(b.Lines) < maxBriefLines {
			b.Lines = append(b.Lines, l)
		}
	}
	var overdueMine, reminders, dueWeek, overdueOthers []delivery.Item
	weekEnd := addDays(in.Today, 6)
	for _, it := range in.Items {
		if it.RetiredAt != nil {
			continue
		}
		// A reminder ("remind me in five days" is an action the PM owns) due
		// today or before. reports.Overdue has no rule for actions, and the
		// report's attention list is left as it is; only the brief says it.
		if reminderDue(it, in.User, in.Today) {
			reminders = append(reminders, it)
			continue
		}
		mine := it.With == "You" || (it.OwnerUserID != "" && it.OwnerUserID == in.User)
		late := reports.Overdue(reports.AttentionRecordOf(it))
		switch {
		case late && mine:
			overdueMine = append(overdueMine, it)
		case late:
			overdueOthers = append(overdueOthers, it)
		// An answered or assessed row is the PM's move, but its date was the
		// other party's to reply by; it has no date of the PM's own.
		case mine && delivery.Open(it.Kind, it.Status) && it.Status != "answered" && it.Status != "assessed" &&
			it.TargetDate != nil && *it.TargetDate >= in.Today && *it.TargetDate <= weekEnd:
			dueWeek = append(dueWeek, it)
		}
	}
	sort.SliceStable(overdueMine, func(i, j int) bool { return lateOf(overdueMine[i]) > lateOf(overdueMine[j]) })
	sort.SliceStable(overdueOthers, func(i, j int) bool { return lateOf(overdueOthers[i]) > lateOf(overdueOthers[j]) })
	sort.SliceStable(dueWeek, func(i, j int) bool { return *dueWeek[i].TargetDate < *dueWeek[j].TargetDate })

	sort.SliceStable(reminders, func(i, j int) bool { return *reminders[i].TargetDate < *reminders[j].TargetDate })
	if len(overdueMine) > 0 {
		add(overdueMineLine(overdueMine))
	}
	prepared, preparedCount := preparedLine(in.Runs, in.User)
	if preparedCount > 0 {
		add(prepared)
	}
	if len(reminders) > 0 {
		add(remindersLine(reminders, in.Today))
	}
	if len(dueWeek) > 0 {
		add(dueWeekLine(dueWeek, in.Today))
	}
	if len(overdueOthers) > 0 {
		add(overdueOthersLine(overdueOthers))
	}
	var waiting []reports.AttentionClaim
	schedulesOverdue := 0
	if in.Attention.Ledger != nil {
		for _, c := range in.Attention.Ledger.Claims {
			if c.Waiting {
				waiting = append(waiting, c)
				if c.Alert == "overdue" {
					schedulesOverdue++
				}
			}
		}
	}
	sort.SliceStable(waiting, func(i, j int) bool {
		a, c := waiting[i].Due, waiting[j].Due
		return a != "" && (c == "" || a < c)
	})
	if len(waiting) > 0 {
		add(claimsLine(waiting, in.Today))
	}
	if in.Tenders {
		if l, ok := tendersLine(in.Attention.Packages, in.Today); ok {
			add(l)
		}
		if l, ok := briefMailLine(in.Mail, in.Since, in.SinceTurn); ok {
			add(l)
		}
	}
	if in.WithAttention {
		if l, ok := attentionLine(reports.Attention(in.Attention)); ok {
			add(l)
		}
	}
	b.OverdueMine, b.Reminders, b.Prepared = len(overdueMine), len(reminders), preparedCount
	b.Needs = len(overdueMine) + len(reminders) + len(dueWeek) + len(waiting) + preparedCount
	worst := 0
	if len(overdueMine) > 0 {
		worst = lateOf(overdueMine[0])
	}
	b.rank = [5]int{len(overdueMine) + len(reminders), schedulesOverdue, worst, len(dueWeek) + len(waiting), len(overdueOthers)*100 + len(b.Lines)}
	return b
}

// preparedLine says what the PM's own work runs left for their click:
// "SiteWise prepared 3 things for you: Respond: Stormwater query." It
// opens the newest such run's thread, where the cards are. Another
// member's run is theirs: its cards act as them and sit in their thread.
func preparedLine(runs []store.WorkRun, user string) (briefLine, int) {
	n, thread := 0, ""
	var titles []string
	for _, r := range runs { // newest first
		if r.ActorID != user || r.Waiting == 0 || r.Live() || r.ConversationID == "" {
			continue
		}
		n += r.Waiting
		if thread == "" {
			thread = r.ConversationID
		}
		if len(titles) < 2 {
			titles = append(titles, strings.TrimSuffix(r.Title, "."))
		} else if len(titles) == 2 {
			titles = append(titles, "and more")
		}
	}
	if n == 0 {
		return briefLine{}, 0
	}
	things := "1 thing"
	if n > 1 {
		things = fmt.Sprintf("%d things", n)
	}
	text := "SiteWise prepared " + things + " for you: " + strings.Join(titles, "; ") + "."
	return briefLine{Line: agent.Line{Text: text, Thread: thread}, short: things + " prepared for you", say: "SiteWise prepared " + things + " for you."}, n
}

// coveredRules are the attention rules a line above already says.
var coveredRules = map[string]bool{reports.RuleRFIOverdue: true, reports.RuleEOTOverdue: true, reports.RuleLetterOverdue: true, reports.RuleVariationClaimOverdue: true,
	reports.RuleTenderQueryOverdue: true, reports.RuleScheduleOverdue: true, reports.RuleScheduleDue: true, reports.RuleTenderClosesSoon: true, reports.RuleEOTDue: true}

// attentionLine is reports.Attention's first item the lines above do not
// already say, in its own words, opening the screen it comes from.
func attentionLine(items []reports.AttentionItem) (briefLine, bool) {
	for _, it := range items {
		if coveredRules[it.Rule] {
			continue
		}
		// Its figures are amounts and are said as dollars: played, the
		// brief read "Forecast final cost 19928500".
		said := it.Sentence(func(f reports.AttentionFigure) string { return dollars(f.Amount) })
		text := end(said)
		l := briefLine{Line: agent.Line{Text: text}, short: strings.TrimSuffix(lowerFirst(said), "."), say: text}
		switch {
		case strings.HasPrefix(it.Source, "Register") && len(it.IDs) > 0 && len(it.IDs) <= maxScreenIDs:
			l.View = &agent.View{Do: "only", Table: "register", IDs: it.IDs, Line: "Showing the register rows it names.", Shown: "named in the brief"}
		case strings.HasPrefix(it.Source, "Cost Plan"), it.Source == "Invoices":
			l.Go = "costs"
		case it.Source == "Procurement":
			l.Go = "procurement"
		case it.Source == "Program":
			l.Go = "program"
		case it.Source == "Documents":
			l.Go = "documents"
		case strings.HasPrefix(it.Source, "Register"), it.Source == "Delivery records":
			l.Go = "correspondence"
		}
		return l, true
	}
	return briefLine{}, false
}

func overdueMineLine(items []delivery.Item) briefLine {
	w := items[0]
	ids := rowIDs(items)
	view := &agent.View{Do: "only", Table: "register", IDs: ids, Shown: "overdue with you", Line: "Showing " + countOf(len(ids), "register row") + " overdue with you."}
	if len(items) == 1 {
		return briefLine{Line: agent.Line{Text: fmt.Sprintf("%s is overdue with you: %s.", itemWords(w), lateWords(w)), View: view},
			short: "1 overdue with you", say: fmt.Sprintf("%s is %s overdue with you.", itemName(w), lateSaid(w))}
	}
	return briefLine{Line: agent.Line{Text: fmt.Sprintf("%d items are overdue with you; the worst, %s, is %s.", len(items), itemWords(w), lateWords(w)), View: view},
		short: fmt.Sprintf("%d overdue with you", len(items)),
		say:   fmt.Sprintf("%s items are overdue with you; %s is %s late.", capital(numberWord(len(items))), itemName(w), lateSaid(w))}
}

// reminderDue is an open action the signed-in PM owns whose target date is
// today or before.
func reminderDue(it delivery.Item, user, today string) bool {
	return it.Kind == "action" && user != "" && it.OwnerUserID == user && delivery.Open(it.Kind, it.Status) &&
		it.TargetDate != nil && *it.TargetDate <= today
}

// agoWords is "due today", "1 day ago" or "3 days ago", in calendar days.
func agoWords(date, today string) string {
	d, err := time.Parse("2006-01-02", date)
	t, err2 := time.Parse("2006-01-02", today)
	if err != nil || err2 != nil {
		return "due " + date
	}
	switch n := int(t.Sub(d).Hours() / 24); {
	case n <= 0:
		return "due today"
	case n == 1:
		return "1 day ago"
	default:
		return fmt.Sprintf("%d days ago", n)
	}
}

// remindersLine is the PM's own reminders due today or before, the oldest
// first, linking to their register rows.
func remindersLine(items []delivery.Item, today string) briefLine {
	ids := rowIDs(items)
	view := &agent.View{Do: "only", Table: "register", IDs: ids, Shown: "your reminders due", Line: "Showing " + countOf(len(ids), "reminder") + " due."}
	var parts []string
	for i, it := range items {
		if i == 3 {
			parts = append(parts, fmt.Sprintf("and %d more", len(items)-3))
			break
		}
		parts = append(parts, fmt.Sprintf("%s (%s)", quoted(it.Title), agoWords(*it.TargetDate, today)))
	}
	if len(items) == 1 {
		text := "Reminder: " + parts[0] + "."
		return briefLine{Line: agent.Line{Text: text, View: view}, short: "1 reminder due", say: text}
	}
	text := fmt.Sprintf("%d reminders: %s.", len(items), strings.Join(parts, ", "))
	return briefLine{Line: agent.Line{Text: text, View: view}, short: fmt.Sprintf("%d reminders due", len(items)),
		say: fmt.Sprintf("%s reminders are due; the first, %s.", capital(numberWord(len(items))), parts[0])}
}

func dueWeekLine(items []delivery.Item, today string) briefLine {
	f := items[0]
	day := dayWords(*f.TargetDate, today)
	ids := rowIDs(items)
	view := &agent.View{Do: "only", Table: "register", IDs: ids, Shown: "due with you this week", Line: "Showing " + countOf(len(ids), "register row") + " due with you this week."}
	if len(items) == 1 {
		return briefLine{Line: agent.Line{Text: fmt.Sprintf("%s is due with you %s.", itemWords(f), day), View: view},
			short: itemName(f) + " due " + day, say: fmt.Sprintf("%s is due with you %s.", itemName(f), day)}
	}
	return briefLine{Line: agent.Line{Text: fmt.Sprintf("%d items are due with you this week; the first, %s, %s.", len(items), itemWords(f), day), View: view},
		short: fmt.Sprintf("%d due with you this week", len(items)),
		say:   fmt.Sprintf("%s items are due with you this week, the first %s.", capital(numberWord(len(items))), day)}
}

func overdueOthersLine(items []delivery.Item) briefLine {
	ids := rowIDs(items)
	view := &agent.View{Do: "only", Table: "register", IDs: ids, Shown: "overdue with others", Line: "Showing " + countOf(len(ids), "register row") + " overdue with others."}
	if len(items) == 1 {
		w := items[0]
		return briefLine{Line: agent.Line{Text: fmt.Sprintf("%s is overdue with %s: %s.", itemWords(w), withWords(w), lateWords(w)), View: view},
			short: "1 overdue with others", say: fmt.Sprintf("%s is overdue with %s.", itemName(w), withWords(w))}
	}
	counts := map[string]int{}
	var order []string
	for _, it := range items {
		who := withWords(it)
		if counts[who] == 0 {
			order = append(order, who)
		}
		counts[who]++
	}
	var parts []string
	for i, who := range order {
		if i == 3 {
			parts = append(parts, fmt.Sprintf("%d more", len(order)-3))
			break
		}
		parts = append(parts, fmt.Sprintf("%s %d", who, counts[who]))
	}
	return briefLine{Line: agent.Line{Text: fmt.Sprintf("%d items are overdue with others: %s.", len(items), strings.Join(parts, ", ")), View: view},
		short: fmt.Sprintf("%d overdue with others", len(items)),
		say:   fmt.Sprintf("%s items are overdue with others.", capital(numberWord(len(items))))}
}

// claimsLine is the claims waiting for a payment schedule, the earliest
// due first. The due date is the ledger's (invoices.ScheduleDue).
func claimsLine(claims []reports.AttentionClaim, today string) briefLine {
	c := claims[0]
	name := "Claim " + c.Number
	if c.Number == "" {
		name = "A claim"
	}
	var due, short string
	switch {
	case c.Due == "":
		due, short = "its due date is to check", "due date to check"
	case c.Alert == "overdue":
		due, short = "it was due "+dayWords(c.Due, today)+" and is not served", "overdue"
	default:
		due, short = "by "+dayWords(c.Due, today), "due "+dayWords(c.Due, today)
		if c.Alert == "check" {
			due += " (a date to check)"
		}
	}
	l := briefLine{short: strings.ToLower(name[:1]) + name[1:] + " schedule " + short}
	if len(claims) == 1 {
		l.Text = fmt.Sprintf("%s needs its payment schedule; %s.", name, due)
		if c.Due != "" && c.Alert != "overdue" {
			l.Text = fmt.Sprintf("%s needs its payment schedule %s.", name, due)
		}
		l.View = &agent.View{Do: "open", Dialog: "claim", Fields: map[string]string{"claim": c.ID}, Line: "Opened " + strings.ToLower(name[:1]) + name[1:] + "."}
	} else {
		l.Text = fmt.Sprintf("%d claims need payment schedules; the first, %s, %s.", len(claims), strings.ToLower(name[:1])+name[1:], strings.TrimPrefix(due, "it "))
		ids := make([]string, len(claims))
		for i, x := range claims {
			ids[i] = x.ID
		}
		l.View = &agent.View{Do: "only", Table: "claims", IDs: ids, Shown: "waiting for a payment schedule", Line: "Showing " + countOf(len(ids), "progress claim") + " waiting for a payment schedule."}
		l.short = fmt.Sprintf("%d claims need schedules", len(claims))
	}
	l.say = l.Text
	return l
}

// tendersLine is the tenders that close within seven days, and those that
// closed in the last seven and are not awarded. SiteWise keeps no record of
// the PM opening a closed tender, so "closed and not awarded" stands for it.
func tendersLine(pkgs []reports.AttentionPackage, today string) (briefLine, bool) {
	soon, ago := addDays(today, 7), addDays(today, -7)
	var parts []string
	var ids []string
	for _, p := range pkgs {
		t := p.Tender
		if t == nil || t.ClosesOn == "" {
			continue
		}
		switch {
		case t.Status == "out_to_tender" && t.ClosesOn >= today && t.ClosesOn <= soon:
			parts = append(parts, fmt.Sprintf("%s closes %s, %d of %d tenders in", p.Title, dayWords(t.ClosesOn, today), t.Tenders, t.Firms))
		case t.Status == "closed" && t.ClosesOn >= ago && t.ClosesOn <= today:
			parts = append(parts, fmt.Sprintf("%s closed %s with %s, not awarded", p.Title, dayWords(t.ClosesOn, today), countOf(t.Tenders, "tender")))
		default:
			continue
		}
		ids = append(ids, p.ID)
	}
	if len(parts) == 0 {
		return briefLine{}, false
	}
	l := briefLine{}
	if len(parts) == 1 {
		l.Text = "Tender: " + parts[0] + "."
		l.short = parts[0]
		if i := strings.Index(l.short, ","); i > 0 {
			l.short = l.short[:i]
		}
		l.View = &agent.View{Do: "open", Dialog: "tender", Fields: map[string]string{"package": ids[0]}, Line: "Opened the Tender sheet."}
	} else {
		l.Text = fmt.Sprintf("%d tenders: %s.", len(parts), strings.Join(parts, "; "))
		l.short = fmt.Sprintf("%d tenders this week", len(parts))
		l.View = &agent.View{Do: "open", Dialog: "tenders", Line: "Showed the tenders in Procurement."}
	}
	l.say = l.Text
	return l, true
}

// briefMailLine counts the messages received since the PM last asked, or in the
// last 24 hours, and how many of them are held for the team.
func briefMailLine(list []store.MailMessage, since time.Time, sinceTurn bool) (briefLine, bool) {
	var ids []string
	held := 0
	for _, m := range list {
		if m.Direction != "in" || m.ReceivedAt.Before(since) {
			continue
		}
		ids = append(ids, m.ID)
		if m.Status == "held" {
			held++
		}
	}
	if len(ids) == 0 {
		return briefLine{}, false
	}
	when := "in the last 24 hours"
	if sinceTurn {
		when = "since you last asked"
	}
	text := fmt.Sprintf("%s %s", countOf(len(ids), "message"), when)
	if held > 0 {
		text += fmt.Sprintf("; %d held for the team", held)
	}
	text += "."
	l := briefLine{Line: agent.Line{Text: text}, short: countOf(len(ids), "new message"), say: text}
	if len(ids) <= maxScreenIDs {
		l.View = &agent.View{Do: "only", Table: "messages", IDs: ids, Shown: "received " + when, Line: "Showing " + countOf(len(ids), "message") + " received " + when + "."}
	}
	return l, true
}

func rowIDs(items []delivery.Item) []string {
	var ids []string
	for i, it := range items {
		if i == maxScreenIDs {
			break
		}
		ids = append(ids, it.ID)
	}
	return ids
}

func lateOf(it delivery.Item) int {
	if it.LateDays == nil {
		return 0
	}
	return *it.LateDays
}

// lateUnit is the register's unit: an EOT claim counts calendar days.
func lateUnit(it delivery.Item, n int) string {
	unit := "working day"
	if it.Kind == delivery.KindEOTClaim {
		unit = "day"
	}
	if n != 1 {
		unit += "s"
	}
	return unit
}

func lateWords(it delivery.Item) string {
	n := lateOf(it)
	return fmt.Sprintf("%d %s late", n, lateUnit(it, n))
}

func lateSaid(it delivery.Item) string {
	n := lateOf(it)
	return numberWord(n) + " " + lateUnit(it, n)
}

// itemName is a row's number ("RFI-003"), or its title when it has none.
func itemName(it delivery.Item) string {
	if it.Number != nil {
		if l := delivery.Label(it.Kind, *it.Number); l != "" {
			return l
		}
	}
	return quoted(it.Title)
}

// withWords is who holds a row, or "no one named".
func withWords(it delivery.Item) string {
	if it.With == "" {
		return "no one named"
	}
	return it.With
}

// dayWords is a date as the brief says it: today, tomorrow, yesterday, a
// weekday within six days either side, else "5 December" (with the year
// when it is not this year).
func dayWords(date, today string) string {
	d, err := time.Parse("2006-01-02", date)
	t, err2 := time.Parse("2006-01-02", today)
	if err != nil || err2 != nil {
		return date
	}
	switch days := int(d.Sub(t).Hours() / 24); {
	case days == 0:
		return "today"
	case days == 1:
		return "tomorrow"
	case days == -1:
		return "yesterday"
	case days > 1 && days <= 6:
		return d.Weekday().String()
	case days < -1 && days >= -6:
		return "last " + d.Weekday().String()
	}
	if d.Year() != t.Year() {
		return d.Format("2 January 2006")
	}
	return d.Format("2 January")
}

func addDays(date string, n int) string {
	d, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date
	}
	return d.AddDate(0, 0, n).Format("2006-01-02")
}

var smallNumbers = []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten", "eleven", "twelve"}

// numberWord is a small count in words, for the ear; larger ones stay digits.
func numberWord(n int) string {
	if n >= 0 && n < len(smallNumbers) {
		return smallNumbers[n]
	}
	return fmt.Sprint(n)
}

func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

func end(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, ".") {
		return s
	}
	return s + "."
}

// briefSince is when the brief counts mail from: the PM's previous turn on
// this conversation, or 24 hours ago, whichever is later; true when it is
// the turn.
func briefSince(earlier []store.ChatTurn, now time.Time) (time.Time, bool) {
	since := now.Add(-24 * time.Hour)
	if n := len(earlier); n > 0 && earlier[n-1].At.After(since) {
		return earlier[n-1].At, true
	}
	return since, false
}

// briefNeeds is the strip's placeholder count: what is the PM's on the
// project, shown only when something is overdue with them or a work run
// left something for their click. It reads the register, the ledger and
// the runs only.
func briefNeeds(ctx context.Context, d Deps, who opActor, project string) int {
	b, err := projectBrief(ctx, d, who, project, briefCount, time.Time{}, false)
	if err != nil || b.OverdueMine+b.Reminders+b.Prepared == 0 {
		return 0
	}
	return b.Needs
}
