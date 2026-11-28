package store

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"sitewise/internal/reports"
)

// Close out, slice 5 of the tender plan (docs/plans/2026-11-26-tender-
// management.md, 3.3 item 7, 3.5 and decision D10): a clarification to one
// firm about its own tender, and the close-out letters after award, the
// award letter first and then one unsuccessful notice per other firm that
// tendered. Each is an ordinary sent message (one firm To, the PM Cc) and a
// tender_letters row (migration 087) that says which letter it was. Every
// word is Go's template or the PM's; nothing here calls Jev or the model.
// Only the PM's press sends: chat opens the dialogs filled in.

// Tender letter kinds.
const (
	LetterClarification = "clarification"
	LetterAward         = "award"
	LetterUnsuccessful  = "unsuccessful"
)

var (
	// ErrClarifyHeld: tenders' figures are held until closing, so no tender
	// is clarified before then.
	ErrClarifyHeld = errors.New("a clarification goes after closing")
	// ErrClarifyNoTender: the firm has no standing tender on the package.
	ErrClarifyNoTender = errors.New("the firm has not tendered")
	// ErrClarifyAddress: a clarification goes To that firm's own address
	// and nobody else's (the PM is copied in).
	ErrClarifyAddress = errors.New("a clarification goes to that firm alone")
	// ErrCloseOutNotAwarded: close-out letters go once the package is awarded.
	ErrCloseOutNotAwarded = errors.New("the package is not awarded")
	// ErrCloseOutSent: every close-out letter has gone already.
	ErrCloseOutSent = errors.New("the close-out letters have been sent")
)

// CloseOutRefused is a letter's wording the store will not send, in the
// PM's words.
type CloseOutRefused struct{ Words string }

func (e CloseOutRefused) Error() string { return e.Words }

// TenderLetter is one clarification or close-out letter sent.
type TenderLetter struct {
	Kind      string    `json:"kind"`
	FirmID    string    `json:"firm_id"`
	FirmName  string    `json:"firm_name"`
	MessageID string    `json:"message_id"`
	Number    int       `json:"number"`
	SentAt    time.Time `json:"sent_at"`
	// SendStatus is the message's: queued, sent or failed.
	SendStatus string `json:"send_status"`
	// AwardID is the award a close-out letter went under; Earlier says that
	// award is no longer the live one (it was undone).
	AwardID string `json:"award_id,omitempty"`
	Earlier bool   `json:"earlier,omitempty"`
	pkg     string
}

// CloseOutLetter is one letter the close-out dialog lists: the award letter
// to the successful firm, or an unsuccessful notice, with Go's wording.
// Sent is the letter already sent to this firm, when one was.
type CloseOutLetter struct {
	Kind     string        `json:"kind"`
	FirmID   string        `json:"firm_id"`
	FirmName string        `json:"firm_name"`
	Email    string        `json:"email"`
	Subject  string        `json:"subject"`
	Body     string        `json:"body"`
	Sent     *TenderLetter `json:"sent,omitempty"`
	// Other: the letter sent to this firm was the other kind, under an
	// award since undone, so this one never goes; Words says so.
	Other  bool   `json:"other,omitempty"`
	Words  string `json:"words,omitempty"`
	linked string // the firm's Release message, for the thread
}

// TenderCloseOut is the close-out dialog's read.
type TenderCloseOut struct {
	Awarded   bool       `json:"awarded"`
	AwardedAt *time.Time `json:"awarded_at,omitempty"`
	// Letters are the award letter first, then the unsuccessful notices in
	// the firms' order; Unsent how many are still to send.
	Letters []CloseOutLetter `json:"letters"`
	Unsent  int              `json:"unsent"`
	// NoLetter names the firms that get nothing: they did not tender, or
	// declined, or withdrew their tender.
	NoLetter []string `json:"no_letter"`
	// Earlier are close-out letters sent under an award since undone: they
	// stay sent.
	Earlier []TenderLetter `json:"earlier"`
	// AwardLetterGone: an award letter went to another firm under an
	// earlier award, so none can go again; the PM writes through Send.
	AwardLetterGone *TenderLetter `json:"award_letter_gone,omitempty"`
}

// readTenderLetters reads the letters of one package, or of every package
// when pkg is "", into their states.
func readTenderLetters(ctx context.Context, tx pgx.Tx, org, project, pkg string, states map[string]*tenderState) error {
	rows, err := tx.Query(ctx, `SELECT l.package_id::text, l.firm_id::text, COALESCE(f.name,''), l.kind, l.message_id::text, COALESCE(m.number,0), l.sent_at, COALESCE(m.send_status,''), COALESCE(l.award_id::text,'')
FROM tender_letters l JOIN mail_messages m ON m.org_id=l.org_id AND m.id=l.message_id LEFT JOIN firms f ON f.org_id=l.org_id AND f.id=l.firm_id
WHERE l.org_id=$1::uuid AND l.project_id=$2::uuid AND ($3='' OR l.package_id::text=$3)
ORDER BY l.sent_at, m.number`, org, project, pkg)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var l TenderLetter
		if err := rows.Scan(&l.pkg, &l.FirmID, &l.FirmName, &l.Kind, &l.MessageID, &l.Number, &l.SentAt, &l.SendStatus, &l.AwardID); err != nil {
			return err
		}
		if st := states[l.pkg]; st != nil {
			st.letters = append(st.letters, l)
		}
	}
	return rows.Err()
}

// standing reports a firm with a tender lodged and not withdrawn.
func standing(f Tenderer) bool {
	return f.SubmissionID != "" && f.subStatus != SubmissionWithdrawn
}

// closeOut works out the close-out letters from the records: the award
// letter to the successful firm, then an unsuccessful notice to every other
// firm with a standing tender that did not decline. Silent, declined and
// withdrawn firms get nothing. A firm sent a close-out letter before is
// shown as sent and never sent another; one award letter per package.
func (st *tenderState) closeOut(project string) *TenderCloseOut {
	co := &TenderCloseOut{Awarded: st.awarded, Letters: []CloseOutLetter{}, NoLetter: []string{}, Earlier: []TenderLetter{}}
	if st.awarded {
		co.AwardedAt = st.tender.AwardedAt
	}
	sent := map[string]*TenderLetter{}
	for i := range st.letters {
		l := &st.letters[i]
		if l.Kind == LetterClarification {
			continue
		}
		l.Earlier = l.AwardID != st.awardID
		sent[l.FirmID] = l
		if l.Earlier {
			co.Earlier = append(co.Earlier, *l)
		}
		if l.Kind == LetterAward && l.FirmID != st.awardFirm {
			c := *l
			co.AwardLetterGone = &c
		}
	}
	if !st.awarded {
		return co
	}
	letter := func(kind string, f Tenderer) CloseOutLetter {
		c := CloseOutLetter{Kind: kind, FirmID: f.FirmID, FirmName: f.FirmName, Email: f.Email, linked: f.MessageID,
			Subject: CloseOutSubject(st.report.Request, st.title), Body: CloseOutBody(kind, st.report.Request, project, st.title, f.FirmName)}
		if l := sent[f.FirmID]; l != nil {
			c.Sent = l
			if l.Kind != kind {
				c.Other = true
				c.Words = letterName(l.Kind) + " sent earlier (" + TransmittalNumber(l.Number) + "), under an award since undone; write through Send."
			}
		}
		return c
	}
	for _, f := range st.firms {
		if f.FirmID == st.awardFirm && st.awardFirm != "" {
			if sent[f.FirmID] == nil && co.AwardLetterGone != nil {
				continue // the package's one award letter went to another firm
			}
			co.Letters = append(co.Letters, letter(LetterAward, f))
		}
	}
	for _, f := range st.firms {
		switch {
		case f.FirmID == st.awardFirm:
		case f.DeclinedAt != nil || !standing(f):
			if f.Invited {
				co.NoLetter = append(co.NoLetter, f.FirmName)
			}
		default:
			co.Letters = append(co.Letters, letter(LetterUnsuccessful, f))
		}
	}
	for _, l := range co.Letters {
		if l.Sent == nil {
			co.Unsent++
		}
	}
	return co
}

func letterName(kind string) string {
	return map[string]string{LetterClarification: "Clarification", LetterAward: "Award letter", LetterUnsuccessful: "Unsuccessful notice"}[kind]
}

// CloseOutSubject is a letter's subject: the same words for the successful
// firm and the rest, until the body, in the request's words ("Your
// proposal for" on an RFP, F61).
func CloseOutSubject(request, pkg string) string {
	return reports.WordsFor(request).YoursSubject(oneLine(pkg))
}

// CloseOutBody is Go's wording of a close-out letter, in the request's
// words. The PM may edit it in the dialog. An unsuccessful notice names no
// other firm and no price.
func CloseOutBody(kind, request, project, pkg, firm string) string {
	w := reports.WordsFor(request)
	head := oneLine(firm) + ",\n\n"
	on := oneLine(pkg)
	if project != "" {
		on += " on " + oneLine(project)
	}
	if kind == LetterAward {
		return head + "Thank you for your " + w.One + " for " + on + ".\n\n" +
			"We are pleased to tell you that your " + w.One + " has been accepted, subject to the contract being signed. We will send the contract documents and the next steps shortly. Please do not start work until the contract is signed.\n\n" +
			strings.ToUpper(w.Firm[:1]) + w.Firm[1:] + "s who were not successful will be told after you.\n"
	}
	return head + "Thank you for your " + w.One + " for " + on + ".\n\n" +
		"We regret to tell you that your " + w.One + " was not successful on this occasion.\n\n" +
		"We appreciate the time and care you put into it, and we hope to invite you " + w.Again + ".\n"
}

// oneLine keeps a name on one line in a letter.
func oneLine(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)), " ")
}

// priceWords finds a figure in a notice: a dollar sign, a number grouped in
// thousands, or an amount with cents.
var priceWords = regexp.MustCompile(`\$|\b\d{1,3}(,\d{3})+\b|\b\d+\.\d{2}\b`)

// checkLetterWords refuses a letter that names another firm on the package,
// or, for an unsuccessful notice, any price.
func (st *tenderState) checkLetterWords(c CloseOutLetter, body string) error {
	text := words(body)
	for _, f := range st.firms {
		if f.FirmID != c.FirmID && namesFirm(text, firmCore(f.FirmName)) {
			return CloseOutRefused{Words: fmt.Sprintf("The letter to %s names %s, another firm on this tender. A letter names no other firm: reword it.", c.FirmName, f.FirmName)}
		}
	}
	if c.Kind == LetterUnsuccessful && priceWords.MatchString(body) {
		return CloseOutRefused{Words: fmt.Sprintf("The notice to %s states a figure. An unsuccessful notice gives no price: take it out.", c.FirmName)}
	}
	return nil
}

// CloseOutWrite is one letter as the PM sends it: the firm and its body.
type CloseOutWrite struct {
	FirmID string `json:"firm_id"`
	Body   string `json:"body"`
}

// CloseOutMessages writes one message per letter, in the letters' order.
type CloseOutMessages func(project string, letters []CloseOutLetter) ([]Outbound, error)

// SendCloseOutLetters is the PM's press of Send in the close-out dialog: in
// one transaction under the project lock, every letter still to send, the
// award letter first and then the unsuccessful notices, each To that one
// firm (checkFirmMessages), each recorded once in tender_letters under the
// live award. writes must name exactly the letters still to send, or
// nothing goes (ErrConflict: the dialog is out of date).
func (s *Store) SendCloseOutLetters(ctx context.Context, org, project, pkg, actor string, writes []CloseOutWrite, now time.Time, build CloseOutMessages) ([]MailMessage, error) {
	if !validUUID(org) || !validUUID(project) || !validUUID(pkg) || !validUUID(actor) || build == nil {
		return nil, ErrNotFound
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := lockProject(ctx, tx, org, project); err != nil {
		return nil, err
	}
	if err := packageActor(ctx, tx, org, actor); err != nil {
		return nil, err
	}
	var archived bool
	var projectName string
	if err := tx.QueryRow(ctx, `SELECT archived_at IS NOT NULL, name FROM projects WHERE org_id=$1::uuid AND id=$2::uuid`, org, project).Scan(&archived, &projectName); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if archived {
		return nil, ErrProjectArchived
	}
	if pkg, err = routeToGroup(ctx, tx, org, project, pkg); err != nil {
		return nil, err
	}
	states, _, err := tenderStates(ctx, tx, org, project, pkg, now)
	if err != nil {
		return nil, err
	}
	st := states[pkg]
	if st == nil {
		return nil, ErrNotFound
	}
	if !st.awarded {
		return nil, ErrCloseOutNotAwarded
	}
	co := st.closeOut(projectName)
	var due []CloseOutLetter
	for _, l := range co.Letters {
		if l.Sent == nil {
			due = append(due, l)
		}
	}
	if len(due) == 0 {
		return nil, ErrCloseOutSent
	}
	bodies := map[string]string{}
	for _, w := range writes {
		id := strings.ToLower(w.FirmID)
		if _, twice := bodies[id]; twice {
			return nil, fmt.Errorf("%w: the letters changed while the dialog was open", ErrConflict)
		}
		bodies[id] = w.Body
	}
	if len(bodies) != len(due) {
		return nil, fmt.Errorf("%w: the letters changed while the dialog was open", ErrConflict)
	}
	emails := map[string]string{}
	var missing []string
	for i := range due {
		body, ok := bodies[due[i].FirmID]
		if !ok {
			return nil, fmt.Errorf("%w: the letters changed while the dialog was open", ErrConflict)
		}
		body = strings.TrimSpace(body)
		if body == "" || len(body) > 10000 {
			return nil, CloseOutRefused{Words: "Give each letter its wording, at most 10,000 characters."}
		}
		if err := st.checkLetterWords(due[i], body); err != nil {
			return nil, err
		}
		due[i].Body = body
		a, err := mail.ParseAddress(due[i].Email)
		if due[i].Email == "" || err != nil {
			missing = append(missing, due[i].FirmName)
			continue
		}
		emails[due[i].FirmID] = strings.ToLower(a.Address)
	}
	if len(missing) > 0 {
		return nil, TenderNoEmail{Firms: missing}
	}
	msgs, err := build(projectName, due)
	if err != nil {
		return nil, err
	}
	// The successful firm hears first (D10): the set is queued in the
	// letters' order, so its number is the lowest.
	if len(msgs) != len(due) {
		return nil, fmt.Errorf("%w: the letters changed while the dialog was open", ErrConflict)
	}
	for i := range msgs {
		if msgs[i].FirmID != due[i].FirmID {
			return nil, fmt.Errorf("%w: the letters changed while the dialog was open", ErrConflict)
		}
		msgs[i].PackageID = st.pkg
		if msgs[i].InReplyTo == "" {
			msgs[i].InReplyTo = due[i].linked
		}
	}
	if err := checkFirmMessages(project, st.pkg, emails, msgs); err != nil {
		return nil, err
	}
	ids, err := queueOutboundSetTx(ctx, tx, org, msgs, now)
	if err != nil {
		return nil, err
	}
	for i, id := range ids {
		if _, err := tx.Exec(ctx, `INSERT INTO tender_letters (org_id,project_id,package_id,firm_id,message_id,kind,award_id,sent_at,sent_by) VALUES ($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5::uuid,$6,$7::uuid,$8,$9::uuid)`,
			org, project, st.pkg, due[i].FirmID, id, due[i].Kind, st.awardID, now, actor); err != nil {
			return nil, err
		}
	}
	if err := invitationEvent(ctx, tx, s, org, project, st.pkg, "close_out"); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.mailMessagesByID(ctx, org, project, ids)
}

// clarifyTarget checks a clarification on the caller's snapshot: the
// package was released and its figures are not held (after closing, or a
// package with no closing), and the firm has a standing tender on it.
func clarifyTarget(ctx context.Context, tx pgx.Tx, org, project, pkg, firm string, now time.Time) (*tenderState, Tenderer, error) {
	pkg, err := routeToGroup(ctx, tx, org, project, pkg)
	if err != nil {
		return nil, Tenderer{}, err
	}
	states, _, err := tenderStates(ctx, tx, org, project, pkg, now)
	if err != nil {
		return nil, Tenderer{}, err
	}
	st := states[pkg]
	if st == nil {
		return nil, Tenderer{}, ErrNotFound
	}
	var f *Tenderer
	for i := range st.firms {
		if st.firms[i].FirmID == strings.ToLower(firm) {
			f = &st.firms[i]
		}
	}
	switch {
	case f == nil:
		return nil, Tenderer{}, ErrClarifyNoTender
	case st.tender.ReleasedAt == nil && !st.awarded || st.tender.Held:
		return nil, Tenderer{}, ErrClarifyHeld
	case !standing(*f):
		return nil, Tenderer{}, ErrClarifyNoTender
	}
	return st, *f, nil
}

// QueueClarification queues one clarification under the project lock: To
// the firm's own address and nobody else (the sender alone may be copied
// in), on the package's record with the firm, threaded on the firm's
// Release message when the PM did not reply to another, and recorded as a
// tender letter. Anything else queues nothing.
func (s *Store) QueueClarification(ctx context.Context, org string, in Outbound, now time.Time) (MailMessage, error) {
	if !validUUID(org) || !validUUID(in.ProjectID) || !validUUID(in.PackageID) || !validUUID(in.FirmID) || !validUUID(in.SentBy) {
		return MailMessage{}, ErrNotFound
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return MailMessage{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockProject(ctx, tx, org, in.ProjectID); err != nil {
		return MailMessage{}, err
	}
	st, f, err := clarifyTarget(ctx, tx, org, in.ProjectID, in.PackageID, in.FirmID, now)
	if err != nil {
		return MailMessage{}, err
	}
	var pm string
	if err := tx.QueryRow(ctx, `SELECT lower(email) FROM users WHERE org_id=$1::uuid AND id=$2::uuid`, org, in.SentBy).Scan(&pm); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return MailMessage{}, ErrNotFound
		}
		return MailMessage{}, err
	}
	own, err := mail.ParseAddress(f.Email)
	if f.Email == "" || err != nil {
		return MailMessage{}, TenderNoEmail{Firms: []string{f.FirmName}}
	}
	if len(in.To) != 1 {
		return MailMessage{}, ErrClarifyAddress
	}
	if to, err := mail.ParseAddress(in.To[0]); err != nil || !strings.EqualFold(to.Address, own.Address) {
		return MailMessage{}, ErrClarifyAddress
	}
	for _, c := range in.Cc {
		if a, err := mail.ParseAddress(c); err != nil || !strings.EqualFold(a.Address, pm) {
			return MailMessage{}, ErrClarifyAddress
		}
	}
	// No other firm's address anywhere in it, as every tender send.
	emails := map[string]string{f.FirmID: strings.ToLower(own.Address)}
	for _, o := range st.firms {
		if a, err := mail.ParseAddress(o.Email); o.FirmID != f.FirmID && o.Email != "" && err == nil && !strings.EqualFold(a.Address, own.Address) {
			emails[o.FirmID] = strings.ToLower(a.Address)
		}
	}
	in.PackageID, in.FirmID = st.pkg, f.FirmID
	text := strings.ToLower(strings.Join(in.Cc, ",") + "\n" + in.Subject + "\n" + in.Body)
	for id, addr := range emails {
		if id != f.FirmID && strings.Contains(text, addr) {
			return MailMessage{}, fmt.Errorf("%w: a message names another firm's address", ErrConflict)
		}
	}
	if in.InReplyTo == "" {
		in.InReplyTo = f.MessageID
	}
	ids, err := queueOutboundSetTx(ctx, tx, org, []Outbound{in}, now)
	if err != nil {
		return MailMessage{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO tender_letters (org_id,project_id,package_id,firm_id,message_id,kind,sent_at,sent_by) VALUES ($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5::uuid,'clarification',$6,$7::uuid)`,
		org, in.ProjectID, st.pkg, f.FirmID, ids[0], now, in.SentBy); err != nil {
		return MailMessage{}, err
	}
	if err := invitationEvent(ctx, tx, s, org, in.ProjectID, st.pkg, "clarification"); err != nil {
		return MailMessage{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return MailMessage{}, err
	}
	return s.MailMessageByID(ctx, org, in.ProjectID, ids[0])
}

// lettersHistory are the sheet's history lines for the letters sent.
func (st *tenderState) lettersHistory() []TenderEvent {
	var out []TenderEvent
	for _, l := range st.letters {
		what := map[string]string{LetterClarification: "Clarification", LetterAward: "Award letter", LetterUnsuccessful: "Unsuccessful notice"}[l.Kind]
		words := what + " sent to " + l.FirmName
		if l.Number > 0 {
			words += ", " + TransmittalNumber(l.Number)
		}
		if l.Kind != LetterClarification && l.AwardID != st.awardID {
			words += " (under an award since undone; it stays sent)"
		}
		out = append(out, TenderEvent{At: l.SentAt, Kind: "letter_" + l.Kind, Words: words, FirmID: l.FirmID})
	}
	return out
}
