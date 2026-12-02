package httpapi

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode"

	"sitewise/internal/auth"
	"sitewise/internal/delivery"
	"sitewise/internal/invoices"
	"sitewise/internal/store"
)

// People from outside the host organisation
// (docs/plans/2026-12-02-correspondence-remaining-slices.md, steps D and E;
// section 5 is the security review).
//
// These are the only routes that read a host's project for another
// organisation. Each passes one of two checks and takes the host
// organisation and the project from what that check returns, never from the
// request:
//
//   - partyLink: the emailed link's cookie. It opens one item, read-only,
//     for one address. It cannot reply.
//   - partySession: the person's own member session (their own
//     organisation) and that organisation's grant on the project.
//
// No member route changes: a party's session reaches the host's project
// only here. All of it is off unless the server sets SITEWISE_PARTIES=1
// (Deps.Parties); off, every route answers 404. Nothing here calls Jev or
// the model.

// PartyCookie holds the emailed link's token. Only the link routes read it.
const PartyCookie = "sitewise_party"

const partyLinkPath = "/api/party/link"

const (
	// Budget rows: a link open is a guest open; a party's reads and writes
	// are the register's.
	pathPartyLink  = pathGuestOpen
	pathPartyRead  = pathDeliveryRead
	pathPartyWrite = pathDeliveryWrite
	// Wrong or dead link tokens per client address, as a guest link's.
	partyMissPerIP = 30
	// Sign-in links mailed to one address an hour.
	partySigninsHour = 3
	// A granted organisation's writes on one project an hour.
	partyWritesHour = 60
	// Notices one member, and one project, may send a day.
	partyNoticesMemberDay  = 60
	partyNoticesProjectDay = 200
)

// msgPartyGone is the one answer for a wrong, used or expired link.
const msgPartyGone = "This link has expired or been used. Ask the person who sent it for a new one, or sign in."

var partyRoutes = map[string]func(http.ResponseWriter, *http.Request, Deps){
	"POST /party/link":                                postPartyLink,
	"GET /party/link":                                 getPartyLink,
	"POST /party/link/signin":                         postPartyLinkSignin,
	"POST /party/session":                             postPartySession,
	"GET /party/projects":                             getPartyProjects,
	"GET /party/projects/{id}/items":                  getPartyItems,
	"POST /party/projects/{id}/items":                 postPartyItem,
	"POST /party/projects/{id}/items/{item}/messages": postPartyMessage,
	"POST /party/projects/{id}/items/{item}/withdraw": postPartyWithdraw,
	"GET /party/projects/{id}/items/{item}/export":    getPartyExport,
	"PUT /projects/{id}/delivery/{item}/addressees":   putItemAddressees,
	"GET /projects/{id}/partners":                     getPartners,
	"PUT /projects/{id}/partners":                     putPartner,
}

func init() {
	for route := range partyRoutes {
		switch {
		case strings.Contains(route, "/party/link"), strings.Contains(route, "/party/session"):
			routePaths[route] = pathPartyLink
		case strings.HasPrefix(route, "GET /party/"):
			routePaths[route] = pathPartyRead
		case strings.HasPrefix(route, "GET "):
			routePaths[route] = pathDeliveryRead
		case strings.Contains(route, "/party/"):
			routePaths[route] = pathPartyWrite
		default:
			routePaths[route] = pathDeliveryWrite
		}
	}
}

// partiesOn answers 404 unless the server has switched outside parties on.
func partiesOn(w http.ResponseWriter, deps Deps) bool {
	if !deps.Parties {
		http.Error(w, "not found", http.StatusNotFound)
		return false
	}
	return true
}

func partyCookie(deps Deps, token string, expires time.Time) *http.Cookie {
	return &http.Cookie{Name: PartyCookie, Value: token, Path: partyLinkPath, Expires: expires, HttpOnly: true, Secure: deps.SecureCookie, SameSite: http.SameSiteStrictMode}
}

func partyGone(w http.ResponseWriter, r *http.Request, deps Deps) {
	c := partyCookie(deps, "", time.Time{})
	c.MaxAge = -1
	http.SetCookie(w, c)
	if !deps.limits.allow("party-miss:"+clientIP(r), partyMissPerIP, limitWindow) {
		tooMany(w)
		return
	}
	http.Error(w, msgPartyGone, http.StatusUnauthorized)
}

// partyLink is the one check the link routes pass: the cookie's token,
// hashed, finds a live link. The host, the project, the item and the
// address all come from that row.
func partyLink(w http.ResponseWriter, r *http.Request, deps Deps, write bool) (store.PartyLink, bool) {
	guestHeaders(w)
	if !partiesOn(w, deps) {
		return store.PartyLink{}, false
	}
	if write && !originOK(r, deps.PublicOrigin) {
		http.Error(w, "origin rejected", http.StatusForbidden)
		return store.PartyLink{}, false
	}
	cookie, err := r.Cookie(PartyCookie)
	if err != nil || !tokenPattern.MatchString(cookie.Value) {
		partyGone(w, r, deps)
		return store.PartyLink{}, false
	}
	l, err := deps.Store.PartyLinkByToken(r.Context(), auth.HashToken(cookie.Value), time.Now())
	if errors.Is(err, store.ErrPartyGone) {
		partyGone(w, r, deps)
		return store.PartyLink{}, false
	}
	if err != nil {
		deps.Log.Printf("party link check failed: %v", err)
		http.Error(w, "read failed", http.StatusInternalServerError)
		return store.PartyLink{}, false
	}
	if !deps.limits.allow("party-read:"+l.ID, guestReadsHour, time.Hour) {
		tooMany(w)
		return store.PartyLink{}, false
	}
	return l, true
}

// postPartyLink exchanges the token from the link's fragment for the link
// cookie, as a guest link does.
func postPartyLink(w http.ResponseWriter, r *http.Request, deps Deps) {
	guestHeaders(w)
	if !partiesOn(w, deps) {
		return
	}
	if !originOK(r, deps.PublicOrigin) {
		http.Error(w, "origin rejected", http.StatusForbidden)
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	if err := readJSON(w, r, 4096, &body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	token := strings.TrimSpace(body.Token)
	if !tokenPattern.MatchString(token) {
		partyGone(w, r, deps)
		return
	}
	l, err := deps.Store.PartyLinkByToken(r.Context(), auth.HashToken(token), time.Now())
	if errors.Is(err, store.ErrPartyGone) {
		partyGone(w, r, deps)
		return
	}
	if err != nil {
		deps.Log.Printf("party link exchange failed: %v", err)
		http.Error(w, "read failed", http.StatusInternalServerError)
		return
	}
	if !deps.limits.allow("party-exchange:"+l.ID, guestExchangesHour, time.Hour) {
		tooMany(w)
		return
	}
	if err := deps.Store.TouchPartyLink(r.Context(), l, time.Now()); err != nil {
		deps.Log.Printf("party link open not recorded link=%s: %v", l.ID, err)
	} else if deps.Broker != nil {
		deps.Broker.Wake(l.OrgID)
	}
	http.SetCookie(w, partyCookie(deps, token, l.ExpiresAt))
	w.WriteHeader(http.StatusNoContent)
}

// getPartyLink is the one item the link opens, read-only.
func getPartyLink(w http.ResponseWriter, r *http.Request, deps Deps) {
	l, ok := partyLink(w, r, deps, false)
	if !ok {
		return
	}
	item, host, project, err := deps.Store.PartyLinkItem(r.Context(), l, todaySydney())
	if errors.Is(err, store.ErrPartyGone) {
		partyGone(w, r, deps)
		return
	}
	if err != nil {
		deps.Log.Printf("party link read link=%s: %v", l.ID, err)
		http.Error(w, "read failed", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": item, "host": host, "project": project, "email": l.Email, "today": todaySydney()})
}

// postPartyLinkSignin mails a single-use sign-in link to the link's own
// address. The answer is the same whether or not a mail went, and it never
// goes anywhere but that address: a forwarded item link cannot sign in.
func postPartyLinkSignin(w http.ResponseWriter, r *http.Request, deps Deps) {
	l, ok := partyLink(w, r, deps, true)
	if !ok {
		return
	}
	if deps.limits.allow("party-signin:"+l.Email, partySigninsHour, time.Hour) {
		raw, _, err := auth.NewToken()
		if err == nil {
			err = deps.Store.CreatePartySignin(r.Context(), l, auth.HashToken(raw), time.Now())
		}
		if err == nil {
			err = sendPartyMail(r.Context(), deps, l.Email, "Sign in to SiteWise",
				"Open this link within one hour to sign in to SiteWise and reply:\r\n"+deps.PublicOrigin+"/p#s="+raw+"\r\n\r\n"+
					"It works once. If you did not ask for it, ignore this email.\r\n")
		}
		if err != nil {
			deps.Log.Printf("party sign-in link not sent link=%s: %v", l.ID, err)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// postPartySession spends a sign-in token: it signs the person in to their
// own account (made here, with its own organisation, if the address has
// none) and tells the page which item to open.
func postPartySession(w http.ResponseWriter, r *http.Request, deps Deps) {
	guestHeaders(w)
	if !partiesOn(w, deps) {
		return
	}
	if !originOK(r, deps.PublicOrigin) {
		http.Error(w, "origin rejected", http.StatusForbidden)
		return
	}
	if !deps.limits.allow("party-session:"+clientIP(r), partyMissPerIP, limitWindow) {
		tooMany(w)
		return
	}
	var body struct {
		Token       string `json:"token"`
		AcceptTerms bool   `json:"accept_terms"`
	}
	if err := readJSON(w, r, 4096, &body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	token := strings.TrimSpace(body.Token)
	if !tokenPattern.MatchString(token) {
		http.Error(w, msgPartyGone, http.StatusUnauthorized)
		return
	}
	if !body.AcceptTerms {
		http.Error(w, msgAcceptTerms, http.StatusBadRequest)
		return
	}
	session, l, err := deps.Store.ConsumePartySignin(r.Context(), auth.HashToken(token), TermsVersion, time.Now())
	switch {
	case errors.Is(err, store.ErrPartySignIn):
		http.Error(w, "This address already has a SiteWise account that has not confirmed its email. Reset its password, sign in, and the item will be there.", http.StatusConflict)
		return
	case errors.Is(err, store.ErrPartyGone):
		http.Error(w, msgPartyGone, http.StatusUnauthorized)
		return
	case err != nil:
		deps.Log.Printf("party sign-in failed: %v", err)
		http.Error(w, "sign-in failed", http.StatusInternalServerError)
		return
	}
	setSessionCookie(w, deps, session.ID)
	if deps.Broker != nil {
		deps.Broker.Wake(l.OrgID)
	}
	writeJSON(w, http.StatusOK, map[string]string{"project": l.ProjectID, "item": l.ItemID})
}

// partySession is the one check the signed-in party routes pass: the
// person's own member session, and their organisation's grant on the
// project in the path. The host organisation comes from the grant.
func partySession(w http.ResponseWriter, r *http.Request, deps Deps, write bool) (store.Session, store.Grant, bool) {
	if !partiesOn(w, deps) {
		return store.Session{}, store.Grant{}, false
	}
	if write && !originOK(r, deps.PublicOrigin) {
		http.Error(w, "origin rejected", http.StatusForbidden)
		return store.Session{}, store.Grant{}, false
	}
	session, ok := memberSession(w, r, deps)
	if !ok {
		return session, store.Grant{}, false
	}
	if !uuidPattern.MatchString(r.PathValue("id")) || (r.PathValue("item") != "" && !uuidPattern.MatchString(r.PathValue("item"))) {
		http.Error(w, "not found", http.StatusNotFound)
		return session, store.Grant{}, false
	}
	g, err := deps.Store.PartyGrant(r.Context(), session.OrgID, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, "not found", http.StatusNotFound)
		return session, g, false
	}
	if err != nil {
		http.Error(w, "read failed", http.StatusInternalServerError)
		return session, g, false
	}
	if write && !deps.limits.allow("party-write:"+g.Grantee+":"+g.Project, partyWritesHour, time.Hour) {
		tooMany(w)
		return session, g, false
	}
	return session, g, true
}

// partyAuthor is the signed-in person as a response's author: their own
// account's address.
func partyAuthor(ctx context.Context, deps Deps, session store.Session) (store.Author, error) {
	profile, err := deps.Store.Profile(ctx, session.OrgID, session.UserID)
	return store.Author{OrgID: session.OrgID, UserID: session.UserID, Name: profile.Email, Party: true}, err
}

func getPartyProjects(w http.ResponseWriter, r *http.Request, deps Deps) {
	if !partiesOn(w, deps) {
		return
	}
	session, ok := memberSession(w, r, deps)
	if !ok {
		return
	}
	projects, err := deps.Store.PartyProjects(r.Context(), session.OrgID)
	if err != nil {
		http.Error(w, "read failed", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"projects": projects})
}

func getPartyItems(w http.ResponseWriter, r *http.Request, deps Deps) {
	session, g, ok := partySession(w, r, deps, false)
	if !ok {
		return
	}
	items, err := deps.Store.PartyItems(r.Context(), g, todaySydney())
	if err != nil {
		partyError(w, err)
		return
	}
	author, err := partyAuthor(r.Context(), deps, session)
	if err != nil {
		partyError(w, err)
		return
	}
	out := map[string]any{"project": map[string]string{"id": g.Project, "name": g.ProjectName, "host": g.HostName, "level": g.Level},
		"items": items, "today": todaySydney(), "email": author.Name}
	if types := deps.Store.CorrespondenceTypes(); len(types) > 0 {
		out["types"] = types
	}
	writeJSON(w, http.StatusOK, out)
}

// postPartyItem lodges an item from a party. It is received now, numbered,
// and frozen; the host's member who named the party is told.
func postPartyItem(w http.ResponseWriter, r *http.Request, deps Deps) {
	session, g, ok := partySession(w, r, deps, true)
	if !ok {
		return
	}
	var body struct {
		store.PartyRaiseInput
		Claimed string `json:"claimed"`
	}
	if err := readProposalJSON(w, r, deps.MaxBodyBytes, &body); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(body.Claimed) != "" {
		c, found, err := invoices.ParseCents(body.Claimed)
		if err != nil || !found {
			http.Error(w, "The amount claimed is an amount in dollars.", http.StatusUnprocessableEntity)
			return
		}
		body.ClaimedCents = &c
	}
	author, err := partyAuthor(r.Context(), deps, session)
	if err != nil {
		partyError(w, err)
		return
	}
	item, err := deps.Store.PartyRaise(r.Context(), g, author, author.Name, body.PartyRaiseInput, todaySydney())
	if err != nil {
		partyError(w, err)
		return
	}
	tellHost(r.Context(), deps, g, author.Name+" has lodged "+itemLabel(item))
	out, err := deps.Store.PartyItemOf(r.Context(), g, item.ID, todaySydney())
	if err != nil {
		partyError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

// postPartyMessage writes a party's reply; a result only from the item's
// responder.
func postPartyMessage(w http.ResponseWriter, r *http.Request, deps Deps) {
	session, g, ok := partySession(w, r, deps, true)
	if !ok {
		return
	}
	var in store.ItemResponse
	if err := readProposalJSON(w, r, deps.MaxBodyBytes, &in); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	// A party's reply goes to the host; it names no other addresses.
	in.To, in.Cc = nil, nil
	author, err := partyAuthor(r.Context(), deps, session)
	if err != nil {
		partyError(w, err)
		return
	}
	item, err := deps.Store.PartyRespond(r.Context(), g, author, r.PathValue("item"), in, todaySydney())
	if err != nil {
		partyError(w, err)
		return
	}
	tellHost(r.Context(), deps, g, author.Name+" has responded on "+itemLabel(item))
	out, err := deps.Store.PartyItemOf(r.Context(), g, item.ID, todaySydney())
	if err != nil {
		partyError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func postPartyWithdraw(w http.ResponseWriter, r *http.Request, deps Deps) {
	session, g, ok := partySession(w, r, deps, true)
	if !ok {
		return
	}
	var body struct {
		Version int64 `json:"version"`
	}
	if err := readProposalJSON(w, r, deps.MaxBodyBytes, &body); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	item, err := deps.Store.PartyWithdraw(r.Context(), g, r.PathValue("item"), body.Version, todaySydney())
	if err != nil {
		partyError(w, err)
		return
	}
	if author, err := partyAuthor(r.Context(), deps, session); err == nil {
		tellHost(r.Context(), deps, g, author.Name+" has withdrawn "+itemLabel(item))
	}
	out, err := deps.Store.PartyItemOf(r.Context(), g, item.ID, todaySydney())
	if err != nil {
		partyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// getPartyExport is the party's own copy of an item it may read, as a PDF:
// only what it may see is printed.
func getPartyExport(w http.ResponseWriter, r *http.Request, deps Deps) {
	_, g, ok := partySession(w, r, deps, false)
	if !ok {
		return
	}
	p, err := deps.Store.PartyItemOf(r.Context(), g, r.PathValue("item"), todaySydney())
	if err != nil {
		partyError(w, err)
		return
	}
	it := delivery.Item{Content: delivery.Content{Kind: p.Kind, Title: p.Title, Status: p.Status, TargetDate: p.Due, Details: p.Details},
		ID: p.ID, Number: p.Number, With: p.With, LateDays: p.LateDays, DueBasis: p.DueBasis, Messages: p.Messages}
	writeItemPDF(w, it, g.ProjectName, todaySydney())
}

func partyError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		http.Error(w, "not found", http.StatusNotFound)
	case errors.Is(err, store.ErrVersionConflict):
		http.Error(w, "This item changed while you were writing. Reload and try once more.", http.StatusConflict)
	case errors.Is(err, store.ErrInvalidDelivery):
		http.Error(w, strings.TrimPrefix(err.Error(), store.ErrInvalidDelivery.Error()+": "), http.StatusUnprocessableEntity)
	default:
		http.Error(w, "The request could not be completed.", http.StatusInternalServerError)
	}
}

// PartyMailer delivers a notice about an item: a line of what happened and
// a link, never the item's own text or a document.
type PartyMailer interface {
	SendNotice(ctx context.Context, to, subject, body string) error
}

// sendPartyMail sends account mail (a link only, no TR number). With no
// mailer the notice is not sent and the caller logs it.
func sendPartyMail(ctx context.Context, deps Deps, to, subject, body string) error {
	m, ok := deps.AccountMail.(PartyMailer)
	if !ok {
		return errors.New("no mailer for notices")
	}
	return m.SendNotice(ctx, to, mime.QEncoding.Encode("utf-8", headerText(subject)), body)
}

// headerText keeps text that goes into a mail subject to one plain line:
// no control characters, at most 150 characters.
func headerText(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 150 {
		s = string(r[:150])
	}
	return s
}

// notifyOutside links and mails each outside address an item is addressed
// to: one notice per address, a link only. Limits are per member and per
// project a day; an address over the limit is skipped and logged. It
// returns how many notices went.
func notifyOutside(ctx context.Context, deps Deps, session store.Session, project, projectName, hostName string, item delivery.Item, emails []string, what string) int {
	sent := 0
	for _, email := range emails {
		if !deps.limits.allow("party-notice-member:"+session.UserID, partyNoticesMemberDay, 24*time.Hour) ||
			!deps.limits.allow("party-notice-project:"+project, partyNoticesProjectDay, 24*time.Hour) {
			deps.Log.Printf("party notice skipped: daily limit reached project=%s", project)
			break
		}
		raw, _, err := auth.NewToken()
		if err == nil {
			err = deps.Store.CreatePartyLink(ctx, session.OrgID, project, item.ID, email, session.UserID, auth.HashToken(raw), time.Now())
		}
		if err == nil {
			label := itemLabel(item)
			err = sendPartyMail(ctx, deps, email, "SiteWise: "+label+" on "+projectName,
				hostName+" "+what+" "+label+" on "+headerText(projectName)+" in SiteWise.\r\n\r\n"+
					"Open it:\r\n"+deps.PublicOrigin+"/p#t="+raw+"\r\n\r\n"+
					"The link opens that one item, to read. To reply, press Reply on the page and SiteWise sends a sign-in link to this address.\r\n"+
					"If you were not expecting this, ignore this email.\r\n")
		}
		if err != nil {
			deps.Log.Printf("party notice not sent project=%s item=%s: %v", project, item.ID, err)
			continue
		}
		sent++
	}
	return sent
}

// tellHost mails the host's member who named the party that it has acted.
// A link to the project only; the words are on the item.
func tellHost(ctx context.Context, deps Deps, g store.Grant, what string) {
	if deps.Broker != nil {
		deps.Broker.Wake(g.HostOrg)
	}
	to, err := deps.Store.PartyNotify(ctx, g)
	if err != nil || to == "" {
		return
	}
	if !deps.limits.allow("party-tell:"+g.Grantee+":"+g.Project, partyWritesHour, time.Hour) {
		return
	}
	if err := sendPartyMail(ctx, deps, to, "SiteWise: "+what+" on "+g.ProjectName,
		headerText(what)+" on "+headerText(g.ProjectName)+".\r\n\r\nOpen the project's Correspondence:\r\n"+deps.PublicOrigin+"/projects/"+g.Project+"\r\n"); err != nil {
		deps.Log.Printf("host notice not sent project=%s: %v", g.Project, err)
	}
}

// putItemAddressees sets who an item is addressed to and, when notify is
// true, links and mails each outside address: the PM's press of Lodge.
func putItemAddressees(w http.ResponseWriter, r *http.Request, deps Deps) {
	if !partiesOn(w, deps) {
		return
	}
	session, ok := deliverySession(w, r, deps, true)
	if !ok {
		return
	}
	var body struct {
		store.Addressing
		Notify bool `json:"notify"`
	}
	if err := readProposalJSON(w, r, deps.MaxBodyBytes, &body); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	project := r.PathValue("id")
	outside, err := deps.Store.SetAddressees(r.Context(), session.OrgID, project, r.PathValue("item"), session.UserID, body.Addressing)
	if err != nil {
		deliveryError(w, err)
		return
	}
	sent := 0
	if body.Notify && len(outside) > 0 {
		sent = notifyItem(r.Context(), deps, session, project, r.PathValue("item"), outside, "has addressed")
	}
	if deps.Broker != nil {
		deps.Broker.Wake(session.OrgID)
	}
	writeJSON(w, http.StatusOK, map[string]any{"outside": outside, "notified": sent})
}

// notifyItem reads the item and the names a notice carries, then notifies.
func notifyItem(ctx context.Context, deps Deps, session store.Session, project, itemID string, emails []string, what string) int {
	p, err := deps.Store.GetProject(ctx, session.OrgID, project)
	if err != nil {
		return 0
	}
	items, err := deps.Store.ReadDelivery(ctx, session.OrgID, project)
	if err != nil {
		return 0
	}
	host := deps.Store.OrgName(ctx, session.OrgID)
	for _, it := range items {
		if it.ID == itemID {
			return notifyOutside(ctx, deps, session, project, p.Name, host, it, emails, what)
		}
	}
	return 0
}

func getPartners(w http.ResponseWriter, r *http.Request, deps Deps) {
	if !partiesOn(w, deps) {
		return
	}
	session, ok := deliverySession(w, r, deps, false)
	if !ok {
		return
	}
	partners, err := deps.Store.Partners(r.Context(), session.OrgID, r.PathValue("id"))
	if err != nil {
		deliveryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"partners": partners})
}

// putPartner names an organisation a partner at a level, or puts it back to
// a party. Only an owner of the host organisation may.
func putPartner(w http.ResponseWriter, r *http.Request, deps Deps) {
	if !partiesOn(w, deps) {
		return
	}
	if !originOK(r, deps.PublicOrigin) {
		http.Error(w, "origin rejected", http.StatusForbidden)
		return
	}
	session, ok := ownerSession(w, r, deps)
	if !ok {
		return
	}
	if !uuidPattern.MatchString(r.PathValue("id")) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	var body struct {
		Email string `json:"email"`
		Level string `json:"level"`
	}
	if err := readProposalJSON(w, r, deps.MaxBodyBytes, &body); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	p, err := deps.Store.SetPartner(r.Context(), session.OrgID, r.PathValue("id"), session.UserID, body.Email, body.Level)
	if err != nil {
		deliveryError(w, err)
		return
	}
	if deps.Broker != nil {
		deps.Broker.Wake(session.OrgID)
	}
	writeJSON(w, http.StatusOK, p)
}
