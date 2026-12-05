package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"path/filepath"
	"strings"

	"sitewise/internal/delivery"
	"sitewise/internal/markup"
	"sitewise/internal/store"
)

// Sending comments (docs/plans/2026-12-05-document-comments.md, section 8,
// "The send"). Send carries the PM's marks drawn on the drawings: with
// "marked" each listed document with unsent marks goes as a copy of its
// marked pages and the rest are left out; with "pack" every listed document
// goes whole, as its copy when it has unsent marks. The marks drawn freeze
// in the transaction that queues the message. It is the PM's press of Send
// (or of chat's mail.send card), like any send. Nothing here calls Jev or
// the model.

// pathCommentsSend times a send with comments: it draws the copies, so it
// has its own budget row, not transmittal_send's.
const pathCommentsSend = "comments_send"

// Send's comment choices.
const (
	commentsMarked = "marked"
	commentsPack   = "pack"
)

// The largest original drawn on. A copy of marked pages can be far smaller
// than its original, so this is not Send's 10 MB; it only bounds the work.
const commentOriginalMax = 256 << 20

// speedPathKey carries a timed request's other budget row, when its body
// says it is one (timeAs).
type speedPathKey struct{}

// timeAs times this request on another budget row.
func timeAs(r *http.Request, path string) {
	if p, ok := r.Context().Value(speedPathKey{}).(*string); ok {
		*p = path
	}
}

// msgNoComments refuses a send with comments when no listed document has any.
const msgNoComments = "None of these documents has comments that have not been sent, so nothing was sent."

// commentCopies makes the listed documents' copies and says which marks
// they carry, after every check that needs no copy has passed (sending set
// up, the address confirmed, the plan, the addresses). Each copy is stored
// and staged under this send, so a send that is then refused leaves none
// behind (finish).
func (o *outboundSender) commentCopies(in store.Outbound, mode string) (store.Outbound, error) {
	org := o.session.OrgID
	docs, err := o.deps.Store.SendableDocuments(o.ctx, org, o.project, in.DocumentIDs)
	if err != nil {
		return in, err
	}
	ids := make([]string, len(docs))
	for i, d := range docs {
		ids[i] = d.ID
	}
	marks, err := o.deps.Store.UnsentMarks(o.ctx, org, o.project, ids)
	if err != nil {
		return in, err
	}
	var keep []string
	var seals []store.MarkSeal
	copies := map[string]store.OutboundFile{}
	for _, d := range docs {
		ms := marks[d.ID]
		if len(ms) == 0 {
			if mode == commentsPack {
				keep = append(keep, d.ID)
			}
			continue
		}
		keep = append(keep, d.ID)
		for _, m := range ms {
			seals = append(seals, store.MarkSeal{ID: m.ID, Version: m.Version})
		}
		f, drawn, err := o.commentCopy(d, ms, mode == commentsMarked)
		if err != nil {
			return in, err
		}
		if drawn {
			copies[d.ID] = f
		}
	}
	if len(seals) == 0 {
		return in, &sendError{http.StatusBadRequest, msgNoComments}
	}
	in.DocumentIDs, in.Copies, in.Freeze = keep, copies, seals
	return in, nil
}

// commentCopy draws one document's marks and stores the copy. A document
// whose marks are all general comments (no page) is not drawn on: it goes
// as filed, and drawn is false.
func (o *outboundSender) commentCopy(d store.SentDocument, ms []store.DocumentMark, onlyMarked bool) (store.OutboundFile, bool, error) {
	placed := false
	for _, m := range ms {
		placed = placed || m.Page != nil
	}
	if !placed {
		return store.OutboundFile{}, false, nil
	}
	original, err := readOriginal(o.deps, d.SHA256)
	if err != nil {
		return store.OutboundFile{}, false, err
	}
	out, err := markup.Build(o.ctx, original, markupMarks(ms), onlyMarked)
	switch {
	case errors.Is(err, markup.ErrNoMarkedPages):
		return store.OutboundFile{}, false, nil
	case errors.Is(err, markup.ErrNoPage):
		return store.OutboundFile{}, false, &sendError{http.StatusUnprocessableEntity, fmt.Sprintf("A comment on %s is on a page the document does not have, so nothing was sent. Remove that comment and send again.", commentDocumentName(d))}
	case errors.Is(err, markup.ErrBadMark):
		return store.OutboundFile{}, false, &sendError{http.StatusUnprocessableEntity, fmt.Sprintf("A comment on %s cannot be drawn, so nothing was sent. Remove it and draw it again.", commentDocumentName(d))}
	case errors.Is(err, markup.ErrCannotMarkUp):
		return store.OutboundFile{}, false, &sendError{http.StatusUnprocessableEntity, markup.Refusal(d.Filename)}
	case err != nil:
		return store.OutboundFile{}, false, err
	}
	f, err := o.stage(out)
	if err != nil {
		return f, false, err
	}
	f.Name, f.ContentType = commentFileName(d), "application/pdf"
	return f, true, nil
}

// stage stores bytes this send carries and stages them under its request
// until the send is recorded or refused (security review L6).
func (o *outboundSender) stage(b []byte) (store.OutboundFile, error) {
	blob, err := o.deps.Blobs.Put(o.ctx, bytes.NewReader(b))
	if err != nil {
		return store.OutboundFile{}, err
	}
	o.mu.Lock()
	o.sums = append(o.sums, blob.SHA256)
	o.mu.Unlock()
	if err := o.deps.Store.StageMailBlob(o.ctx, blob.SHA256, o.request); err != nil {
		return store.OutboundFile{}, err
	}
	return store.OutboundFile{SHA256: blob.SHA256, Size: blob.Size}, nil
}

func readOriginal(deps Deps, sum []byte) ([]byte, error) {
	f, err := deps.Blobs.Open(sum)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, commentOriginalMax+1))
	if err != nil {
		return nil, err
	}
	if len(b) > commentOriginalMax {
		return nil, &sendError{http.StatusRequestEntityTooLarge, "A document is larger than 256 MB, too large to mark up. Send the original and your comments separately."}
	}
	return b, nil
}

// markupMarks are the store's marks as the copy draws them.
func markupMarks(ms []store.DocumentMark) []markup.Mark {
	out := make([]markup.Mark, 0, len(ms))
	for _, m := range ms {
		mk := markup.Mark{Kind: m.Kind, Shape: m.Shape, Body: m.Body, Colour: m.Colour}
		if m.Page != nil {
			mk.Page = *m.Page
		}
		if m.Number != nil {
			mk.Number = *m.Number
		}
		out = append(out, mk)
	}
	return out
}

// commentDocumentName is a document as a refusal names it.
func commentDocumentName(d store.SentDocument) string {
	if name := numberAndTitle(d); name != "" {
		return name
	}
	return d.Filename
}

func numberAndTitle(d store.SentDocument) string {
	number, title := strings.TrimSpace(d.Number), strings.TrimSpace(d.Title)
	if number != "" && strings.Contains(title, number) {
		return title
	}
	return strings.TrimSpace(number + " " + title)
}

// commentFileName is "<number> <title> - comments.pdf", falling back to the
// file's own name.
func commentFileName(d store.SentDocument) string {
	name := numberAndTitle(d)
	if name == "" {
		name = strings.TrimSuffix(d.Filename, filepath.Ext(d.Filename))
	}
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`/\:*?"<>|`, r) {
			return ' '
		}
		return r
	}, name)
	name = strings.Join(strings.Fields(name), " ")
	if len([]rune(name)) > 120 {
		name = strings.TrimSpace(string([]rune(name)[:120]))
	}
	if name == "" {
		name = "Document"
	}
	return name + " - comments.pdf"
}

// originAddress is where a document came from as Send's To shows it: the
// sender of the message it arrived on, else its submission's firm.
func originAddress(o store.MailOrigin) string {
	if o.Sender != "" {
		if a, err := mail.ParseAddress(o.Sender); err == nil {
			return addressWords(*a)
		}
	}
	if o.FirmEmail != "" {
		return addressWords(mail.Address{Name: o.FirmName, Address: o.FirmEmail})
	}
	return ""
}

// documentsOrigin is the first listed document's origin that has one.
func documentsOrigin(ctx context.Context, d Deps, org, project string, ids []string) (string, error) {
	origins, err := d.Store.DocumentOrigins(ctx, org, project, ids)
	if err != nil {
		return "", err
	}
	for _, id := range ids {
		if a := originAddress(origins[strings.ToLower(id)]); a != "" {
			return a, nil
		}
	}
	return "", nil
}

// raiseTrackedLetter raises the letter that tracks a reply to a send (the
// Send dialog's "Track a reply in the Register"): direction out, titled by
// the subject, its body the note, with whoever it went to, due by the
// letter's default from today, and linked to the message so a reply in its
// thread lands on it.
func raiseTrackedLetter(ctx context.Context, deps Deps, session store.Session, project string, m store.MailMessage, subject, note string, to []string) (string, error) {
	title := strings.TrimSpace(subject)
	if title == "" && m.Number != nil {
		title = TransmittalNumber(*m.Number)
	}
	today := todaySydney()
	details, err := json.Marshal(delivery.LetterDetails{Direction: "out", ReceivedOn: &today, Body: clipRunes(note, 8000)})
	if err != nil {
		return "", err
	}
	item, err := deps.Store.CreateDelivery(ctx, session.OrgID, project, session.UserID, store.DeliveryInput{Content: delivery.Content{
		Kind: delivery.KindLetter, Title: clipRunes(title, 200), OwnerText: clipRunes(strings.Join(to, ", "), 200), Details: details}})
	if err != nil {
		return "", err
	}
	if err := deps.Store.LinkRFIMessage(ctx, session.OrgID, project, item.ID, m.ID); err != nil {
		return item.ID, err
	}
	return item.ID, nil
}

func clipRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// transmittalReply is Send's answer: the queued message, and, when a reply
// is tracked, the letter raised or why it was not. The send stands either way.
type transmittalReply struct {
	store.MailMessage
	Letter      string `json:"letter,omitempty"`
	LetterError string `json:"letter_error,omitempty"`
}

// msgLetterNotRaised: the message went but the letter tracking it did not.
const msgLetterNotRaised = "The message went, but the letter to track a reply was not raised. Raise it in the Register."
