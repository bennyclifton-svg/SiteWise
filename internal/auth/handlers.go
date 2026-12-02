package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net"
	"net/smtp"
	"strings"
	"sync"
	"time"

	"sitewise/internal/store"
)

// Mailer delivers an invite token to a person. Implementations must not log the token.
type Mailer interface {
	SendInvite(ctx context.Context, to, body string) error
}

// Message is one invite captured by Sink.
type Message struct {
	To   string
	Body string
}

// Sink is the test and local mail delivery. It keeps the message instead of sending it.
type Sink struct {
	mu       sync.Mutex
	Messages []Message
}

// SendInvite records the message.
func (s *Sink) SendInvite(_ context.Context, to, body string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Messages = append(s.Messages, Message{To: to, Body: body})
	return nil
}

// ResetMailer delivers a password reset link. Implementations must not log it.
type ResetMailer interface {
	SendReset(ctx context.Context, to, link string) error
}

// SendReset records the reset link.
func (s *Sink) SendReset(_ context.Context, to, link string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Messages = append(s.Messages, Message{To: to, Body: link})
	return nil
}

// AccountMailer delivers email confirmation and team invite links.
// Implementations must not log the link outside local development.
type AccountMailer interface {
	SendVerify(ctx context.Context, to, link string) error
	SendTeamInvite(ctx context.Context, to, inviter, link string) error
}

// SendVerify records the confirmation link.
func (s *Sink) SendVerify(_ context.Context, to, link string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Messages = append(s.Messages, Message{To: to, Body: link})
	return nil
}

// SendTeamInvite records the invite link.
func (s *Sink) SendTeamInvite(_ context.Context, to, _ string, link string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Messages = append(s.Messages, Message{To: to, Body: link})
	return nil
}

// SendNotice records a notice about a register item (its link is in the body).
func (s *Sink) SendNotice(_ context.Context, to, subject, body string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Messages = append(s.Messages, Message{To: to, Body: subject + "\n" + body})
	return nil
}

// SendNotice sends a notice about a register item: a line of what happened
// and a link. The caller keeps the subject to one plain line.
func (s SMTP) SendNotice(_ context.Context, to, subject, body string) error {
	return s.send(to, subject, body)
}

// SMTP delivers mail. Addr is host:port. With a User the client signs in
// (PLAIN, which Go only sends over TLS or to localhost); without one it
// expects a local relay.
type SMTP struct {
	Addr     string
	From     string
	User     string
	Password string
}

// SendInvite sends a plain-text invite. The token is in the message body only.
func (s SMTP) SendInvite(_ context.Context, to, body string) error {
	return s.send(to, "SiteWise invite", body)
}

// SendReset sends the password reset link.
func (s SMTP) SendReset(_ context.Context, to, link string) error {
	body := "Someone asked to reset the password for your SiteWise account.\r\n\r\n" +
		"Open this link within one hour to choose a new password:\r\n" + link + "\r\n\r\n" +
		"If it was not you, ignore this email. Your password stays the same.\r\n"
	return s.send(to, "Reset your SiteWise password", body)
}

// SendVerify sends the email confirmation link.
func (s SMTP) SendVerify(_ context.Context, to, link string) error {
	body := "Welcome to SiteWise.\r\n\r\n" +
		"Open this link within 24 hours to confirm your email address:\r\n" + link + "\r\n\r\n" +
		"You can look around before confirming; uploading documents needs a confirmed address.\r\n" +
		"If you did not sign up, ignore this email.\r\n"
	return s.send(to, "Confirm your SiteWise email", body)
}

// SendTeamInvite sends a team invite link. The inviter's email is shown so the
// recipient can judge the invite before opening it.
func (s SMTP) SendTeamInvite(_ context.Context, to, inviter, link string) error {
	body := inviter + " has invited you to their SiteWise team.\r\n\r\n" +
		"Open this link within 7 days to choose a password and join:\r\n" + link + "\r\n\r\n" +
		"If you were not expecting this, ignore this email.\r\n"
	return s.send(to, "You are invited to SiteWise", body)
}

func (s SMTP) send(to, subject, body string) error {
	var a smtp.Auth
	if s.User != "" {
		host, _, err := net.SplitHostPort(s.Addr)
		if err != nil {
			return err
		}
		a = smtp.PlainAuth("", s.User, s.Password, host)
	}
	msg, err := accountMessage(s.From, to, subject, body, time.Now())
	if err != nil {
		return err
	}
	return smtp.SendMail(s.Addr, a, s.From, []string{to}, msg)
}

// accountMessage builds the plain-text message. Date and Message-ID are set
// here rather than left to the relay: Gmail refuses or junks mail without a
// valid Message-ID, and the transmittal path (correspondence.Build) already
// sets both.
func accountMessage(from, to, subject, body string, now time.Time) ([]byte, error) {
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return nil, err
	}
	domain := "sitewise.au"
	if at := strings.LastIndexByte(from, '@'); at >= 0 && at < len(from)-1 {
		domain = from[at+1:]
	}
	msg := "From: SiteWise <" + from + ">\r\nTo: " + to + "\r\nSubject: " + subject +
		"\r\nDate: " + now.Format(time.RFC1123Z) +
		"\r\nMessage-ID: <" + hex.EncodeToString(id) + "@" + domain + ">" +
		"\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" + body
	return []byte(msg), nil
}

// DevResetMail prints the reset link to the local server log. serve uses it
// only with -dev-login and no SMTP, so a developer can finish a reset.
type DevResetMail struct{ Log *log.Logger }

// SendNotice logs a notice about a register item, with its link.
func (d DevResetMail) SendNotice(_ context.Context, to, subject, body string) error {
	d.Log.Printf("dev notice for %s: %s: %s", to, subject, body)
	return nil
}

// SendReset logs the link.
func (d DevResetMail) SendReset(_ context.Context, to, link string) error {
	d.Log.Printf("dev reset link for %s: %s", to, link)
	return nil
}

// SendVerify logs the confirmation link.
func (d DevResetMail) SendVerify(_ context.Context, to, link string) error {
	d.Log.Printf("dev verify link for %s: %s", to, link)
	return nil
}

// SendTeamInvite logs the invite link.
func (d DevResetMail) SendTeamInvite(_ context.Context, to, _ string, link string) error {
	d.Log.Printf("dev team invite link for %s: %s", to, link)
	return nil
}

// CreateInvite stores a hashed single-use token and hands the raw token to mail.
func CreateInvite(ctx context.Context, st *store.Store, mail Mailer, orgID, email, role string, expires time.Time, logw io.Writer) (string, error) {
	raw, hash, err := NewToken()
	if err != nil {
		return "", err
	}
	if err := st.CreateInvite(ctx, orgID, store.Invite{
		ID:        newID(),
		Email:     email,
		TokenHash: hash,
		Role:      role,
		ExpiresAt: expires,
	}); err != nil {
		return "", err
	}
	if err := mail.SendInvite(ctx, email, "Sign in to SiteWise with this token:\n"+raw+"\n"); err != nil {
		return "", err
	}
	logger(logw).Printf("invite created org=%s email=%s", orgID, email)
	return raw, nil
}

// Bootstrap creates an org and a single owner invite. The raw token is returned
// to the caller so a local operator can sign in. It is not written to logw.
func Bootstrap(ctx context.Context, st *store.Store, mail Mailer, orgName, email string, logw io.Writer) (string, string, error) {
	orgID := newID()
	if err := st.CreateOrg(ctx, orgID, orgName); err != nil {
		return "", "", err
	}
	raw, err := CreateInvite(ctx, st, mail, orgID, email, "owner", time.Now().Add(24*time.Hour), logw)
	if err != nil {
		return "", "", err
	}
	return raw, orgID, nil
}

func logger(w io.Writer) *log.Logger {
	if w == nil {
		w = io.Discard
	}
	return log.New(w, "", 0)
}

func newID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
