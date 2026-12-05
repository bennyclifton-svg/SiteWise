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
	"time"

	"sitewise/internal/delivery"
	"sitewise/internal/markup"
	"sitewise/internal/store"
)

// Sending comments (docs/plans/2026-12-05-document-comments.md, section 8,
// "The send"). Send carries the PM's marks drawn on the drawings: with
// "marked" each listed document with unsent marks drawn on a page goes as a
// copy of its marked pages and the rest are left out; with "pack" every
// listed document goes whole, as its copy when it has such marks. The marks
// drawn freeze in the transaction that queues the message; a comment with
// no place on a page is not drawn, not sent and not frozen. It is the PM's
// press of Send (or of chat's mail.send card), like any send. Nothing here
// calls Jev or the model.

// pathCommentsSend times a send with comments: it draws the copies, so it
// has its own budget row, not transmittal_send's.
const pathCommentsSend = "comments_send"

// Send's comment choices.
const (
	commentsMarked = "marked"
	commentsPack   = "pack"
)

// The largest original drawn on, and the most one send draws on in all,
// each from the documents' recorded sizes before any file is read. A copy
// of marked pages can be far smaller than its original, so these are not
// Send's 10 MB; they bound the work and the memory (independent review,
// 6 December 2026).
const (
	commentOriginalMax  = 64 << 20
	commentOriginalsMax = 256 << 20
)

// commentGate lets one send draw copies at a time in this process: the
// copies share filing's one PDFium worker (identity.PDFium) and hold their
// originals in memory. A send waits for it under its own deadline.
var commentGate = make(chan struct{}, 1)

// commentDeadline bounds a send with comments, the wait for the gate
// included. A variable so a test can shorten it.
var commentDeadline = 2 * time.Minute

// msgCommentsTooSlow refuses a send whose copies were not drawn in time.
const msgCommentsTooSlow = "Drawing these comments took too long, so nothing was sent. Send fewer documents at a time."

// speedPathKey carries a timed request's other budget row, when its body
// says it is one (timeAs).
type speedPathKey struct{}

// timeAs times this request on another budget row.
func timeAs(r *http.Request, path string) {
	if p, ok := r.Context().Value(speedPathKey{}).(*string); ok {
		*p = path
	}
}

// msgNoComments refuses a send with comments when no listed document has a
// mark drawn on a page that has not gone out. A general comment is not
// sent: its words go in the PM's own note.
const msgNoComments = "None of these documents has comments drawn on a page that have not been sent, so nothing was sent. A general comment goes in your note."

// commentCopies makes the listed documents' copies and says which marks
// they carry, after every check that needs no copy has passed (sending set
// up, the address confirmed, the plan, the addresses). Only marks drawn on
// a page go (store.DocumentMark.Drawn, read by MarksToSend): a comment with
// no place is never sealed. It waits for the gate, then reads the marks
// and the documents' sizes, and refuses on size before any file is read.
// The whole of it runs under commentDeadline. Each copy is stored and
// staged under this send, so a send that is then refused leaves none
// behind (finish).
func (o *outboundSender) commentCopies(in store.Outbound, mode string) (store.Outbound, error) {
	ctx, cancel := context.WithTimeout(o.ctx, commentDeadline)
	defer cancel()
	out, err := o.drawComments(ctx, in, mode)
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) && o.ctx.Err() == nil {
		return in, &sendError{http.StatusServiceUnavailable, msgCommentsTooSlow}
	}
	return out, err
}

func (o *outboundSender) drawComments(ctx context.Context, in store.Outbound, mode string) (store.Outbound, error) {
	select {
	case commentGate <- struct{}{}:
	case <-ctx.Done():
		return in, ctx.Err()
	}
	defer func() { <-commentGate }()

	org := o.session.OrgID
	docs, err := o.deps.Store.SendableDocuments(ctx, org, o.project, in.DocumentIDs)
	if err != nil {
		return in, err
	}
	ids := make([]string, len(docs))
	for i, d := range docs {
		ids[i] = d.ID
	}
	marks, err := o.deps.Store.MarksToSend(ctx, org, o.project, ids)
	if err != nil {
		return in, err
	}
	if err := commentSizes(in, docs, marks, mode); err != nil {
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
		if err := ctx.Err(); err != nil {
			return in, err
		}
		f, drawn, err := o.commentCopy(ctx, d, ms, mode == commentsMarked)
		if err != nil {
			return in, err
		}
		if !drawn {
			// Nothing was drawn, so nothing is sealed: the document goes as
			// filed in a pack and is left out of commented sheets only.
			if mode == commentsPack {
				keep = append(keep, d.ID)
			}
			continue
		}
		keep = append(keep, d.ID)
		copies[d.ID] = f
		for _, m := range ms {
			seals = append(seals, store.MarkSeal{ID: m.ID, Version: m.Version})
		}
	}
	if len(seals) == 0 {
		return in, &sendError{http.StatusBadRequest, msgNoComments}
	}
	in.DocumentIDs, in.Copies, in.Freeze = keep, copies, seals
	return in, nil
}

// commentSizes refuses, from the documents' recorded sizes and before any
// file is read, a send that would draw on an original over
// commentOriginalMax or on more than commentOriginalsMax in all; and, in a
// pack, one whose documents already come to more than Send's 10 MB, in
// Send's own words (store.MailTooLarge).
func commentSizes(in store.Outbound, docs []store.SentDocument, marks map[string][]store.DocumentMark, mode string) error {
	var drawn, total int64
	for _, d := range docs {
		total += d.Size
		if len(marks[d.ID]) == 0 {
			continue
		}
		if d.Size > commentOriginalMax {
			return &sendError{http.StatusRequestEntityTooLarge, fmt.Sprintf("%s is larger than 64 MB, too large to mark up. Send the original and your comments separately.", commentDocumentName(d))}
		}
		drawn += d.Size
	}
	if drawn > commentOriginalsMax {
		return &sendError{http.StatusRequestEntityTooLarge, "These documents come to more than 256 MB to mark up at once, so nothing was sent. Send fewer documents at a time."}
	}
	if mode == commentsPack && !in.Listed {
		for _, f := range in.Files {
			total += f.Size
		}
		if total > store.MailSendMaxBytes {
			return store.MailTooLarge{Bytes: total}
		}
	}
	return nil
}

// commentCopy draws one document's marks and stores the copy. A copy that
// would be the original's own bytes is not drawn: drawn is false and the
// document is not sent under a "- comments.pdf" name.
func (o *outboundSender) commentCopy(ctx context.Context, d store.SentDocument, ms []store.DocumentMark, onlyMarked bool) (store.OutboundFile, bool, error) {
	original, err := readOriginal(o.deps, d.SHA256)
	if err != nil {
		return store.OutboundFile{}, false, err
	}
	out, err := markup.Build(ctx, original, markupMarks(ms), onlyMarked)
	switch {
	case ctx.Err() != nil:
		return store.OutboundFile{}, false, ctx.Err()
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
	case bytes.Equal(out, original):
		return store.OutboundFile{}, false, nil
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
		// The recorded size said otherwise (commentSizes); the bytes decide.
		return nil, &sendError{http.StatusRequestEntityTooLarge, "A document is larger than 64 MB, too large to mark up. Send the original and your comments separately."}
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
