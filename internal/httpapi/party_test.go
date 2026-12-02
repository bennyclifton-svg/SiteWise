package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"regexp"
	"strings"
	"testing"

	"sitewise/internal/auth"
	"sitewise/internal/delivery"
	"sitewise/internal/httpapi"
)

// People from outside the host organisation
// (docs/plans/2026-12-02-correspondence-remaining-slices.md, steps D and E,
// and its section 5). The journey: the host lodges an item with an outside
// address; the link opens that one item to read; a second link, mailed only
// to that address, signs the person in to their own organisation; they see
// only what is addressed to them, answer it, and lodge an item of their
// own. Every refusal the security review names is asserted here.

func withParties(sink *auth.Sink) func(*httpapi.Options) {
	return func(o *httpapi.Options) { o.Parties, o.ResetMail = true, sink }
}

var (
	itemLinkPattern = regexp.MustCompile(`/p#t=([0-9a-f]{64})`)
	signinPattern   = regexp.MustCompile(`/p#s=([0-9a-f]{64})`)
)

// lastMail is the newest message the sink holds for an address.
func lastMail(t *testing.T, sink *auth.Sink, to string) string {
	t.Helper()
	for i := len(sink.Messages) - 1; i >= 0; i-- {
		if sink.Messages[i].To == to {
			return sink.Messages[i].Body
		}
	}
	t.Fatalf("no mail for %s", to)
	return ""
}

// visitor is a browser with no session: a person outside every organisation.
func (a *app) visitor(t *testing.T) *member {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &member{app: a, client: &http.Client{Jar: jar}}
}

func body(v any) []byte { raw, _ := json.Marshal(v); return raw }

type partyItem struct {
	ID       string             `json:"id"`
	Kind     string             `json:"kind"`
	Label    string             `json:"label"`
	Title    string             `json:"title"`
	Status   string             `json:"status"`
	Version  int64              `json:"version"`
	With     string             `json:"with"`
	Roles    []string           `json:"roles"`
	Waiting  bool               `json:"waiting"`
	Details  map[string]any     `json:"details"`
	Messages []delivery.Message `json:"messages"`
}

func TestPartyJourney(t *testing.T) {
	sink := &auth.Sink{}
	a := newApp(t, withProfile(t), withParties(sink))
	host := a.member(t, newUUID(t))
	project := host.createProject(t, "Party journey")
	other := host.createProject(t, "Not theirs")
	base := "/api/projects/" + project + "/delivery"
	bob := "bob-" + newUUID(t) + "@builder.test"

	// The host raises a letter to Bob, keeps an EOT claim to itself, and
	// has an item on another project.
	letterAdd := host.ops(t, project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "letter", "title": "Hoarding licence", "direction": "out", "received_on": "2026-12-01", "body": "Please confirm the hoarding licence is in place."}))
	host.ops(t, project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "eot_claim", "title": "Kept inside", "received_on": "2026-12-01", "cause": "Not for Bob."}))
	host.ops(t, other, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "letter", "title": "Another project", "direction": "out", "received_on": "2026-12-01"}))
	var view struct {
		Items   []delivery.Item `json:"items"`
		Parties bool            `json:"parties"`
	}
	host.getJSON(t, base, &view)
	if !view.Parties {
		t.Fatal("the register does not say parties are on")
	}
	var letter, secret delivery.Item
	for _, it := range view.Items {
		if it.Kind == "letter" {
			letter = it
		} else {
			secret = it
		}
	}

	// Lodge: one notice to Bob with a link and none of the item's words.
	var lodged struct {
		Outside  []string `json:"outside"`
		Notified int      `json:"notified"`
	}
	host.call(t, http.MethodPut, base+"/"+letter.ID+"/addressees", body(map[string]any{"to": []string{bob}, "responder": bob, "notify": true}), http.StatusOK, &lodged)
	if lodged.Notified != 1 || len(lodged.Outside) != 1 {
		t.Fatalf("lodged %+v", lodged)
	}
	notice := lastMail(t, sink, bob)
	if strings.Contains(notice, "hoarding licence is in place") || !strings.Contains(notice, "LTR-1") {
		t.Fatalf("the notice carries the item's words, or not its number: %q", notice)
	}
	token := itemLinkPattern.FindStringSubmatch(notice)
	if token == nil {
		t.Fatalf("no item link in %q", notice)
	}
	// Once lodged, the item's words are frozen and it stays on the register.
	host.ops(t, project, "delivery", http.StatusUnprocessableEntity, op("delivery.edit", map[string]any{"item": "LTR-1", "body": "Changed after lodging."}))
	host.ops(t, project, "delivery", http.StatusUnprocessableEntity, op("delivery.edit", map[string]any{"item": "LTR-1", "retired": true}))
	host.ops(t, project, "delivery", http.StatusOK, op("delivery.edit", map[string]any{"item": "LTR-1", "target_date": "2026-12-20"}))

	// The link opens that one item, read-only. It cannot reach anything else.
	v := a.visitor(t)
	if got := v.status(t, http.MethodGet, "/api/party/link", nil); got != http.StatusUnauthorized {
		t.Fatalf("link page with no cookie = %d", got)
	}
	if got := v.status(t, http.MethodPost, "/api/party/link", body(map[string]string{"token": strings.Repeat("0", 64)})); got != http.StatusUnauthorized {
		t.Fatalf("a wrong token = %d", got)
	}
	v.call(t, http.MethodPost, "/api/party/link", body(map[string]string{"token": token[1]}), http.StatusNoContent, nil)
	var linked struct {
		Item    partyItem `json:"item"`
		Project string    `json:"project"`
		Email   string    `json:"email"`
	}
	v.call(t, http.MethodGet, "/api/party/link", nil, http.StatusOK, &linked)
	if linked.Item.Label != "LTR-1" || linked.Email != bob || linked.Item.Details["body"] != "Please confirm the hoarding licence is in place." {
		t.Fatalf("link item %+v", linked)
	}
	for _, path := range []string{"/api/party/projects", "/api/party/projects/" + project + "/items", base, "/api/projects"} {
		if got := v.status(t, http.MethodGet, path, nil); got != http.StatusUnauthorized {
			t.Errorf("GET %s with only the link cookie = %d", path, got)
		}
	}
	if got := v.status(t, http.MethodPost, "/api/party/projects/"+project+"/items/"+letter.ID+"/messages", body(map[string]any{"body": "x"})); got != http.StatusUnauthorized {
		t.Fatalf("a reply with only the link cookie = %d", got)
	}
	// The host sees the link was opened.
	host.getJSON(t, base, &view)
	for _, it := range view.Items {
		if it.ID == letter.ID && (len(it.Addressees) == 0 || it.Addressees[0].Opened == "" || !it.Addressees[0].Outside) {
			t.Fatalf("addressees %+v", it.Addressees)
		}
	}

	// Reply asks for a sign-in link; it goes to Bob's address and to no other.
	before := len(sink.Messages)
	v.call(t, http.MethodPost, "/api/party/link/signin", []byte(`{}`), http.StatusNoContent, nil)
	if len(sink.Messages) != before+1 || sink.Messages[before].To != bob {
		t.Fatalf("sign-in mail went to %+v", sink.Messages[before:])
	}
	signin := signinPattern.FindStringSubmatch(lastMail(t, sink, bob))
	if signin == nil {
		t.Fatal("no sign-in link")
	}
	// Terms first; then the token works once.
	if got := v.status(t, http.MethodPost, "/api/party/session", body(map[string]any{"token": signin[1]})); got != http.StatusBadRequest {
		t.Fatalf("sign-in without the terms = %d", got)
	}
	var landed struct{ Project, Item string }
	v.call(t, http.MethodPost, "/api/party/session", body(map[string]any{"token": signin[1], "accept_terms": true}), http.StatusOK, &landed)
	if landed.Project != project || landed.Item != letter.ID {
		t.Fatalf("landed on %+v", landed)
	}
	if got := a.visitor(t).status(t, http.MethodPost, "/api/party/session", body(map[string]any{"token": signin[1], "accept_terms": true})); got != http.StatusUnauthorized {
		t.Fatalf("a spent sign-in token = %d", got)
	}
	// Bob's organisation is its own: remove it when the test ends.
	var partners struct {
		Partners []struct{ OrgID, Name, Level string } `json:"partners"`
	}
	host.getJSON(t, "/api/projects/"+project+"/partners", &partners)
	if len(partners.Partners) != 1 || partners.Partners[0].Level != "party" || partners.Partners[0].OrgID == host.orgID {
		t.Fatalf("partners %+v", partners)
	}
	bobOrg := partners.Partners[0].OrgID
	t.Cleanup(func() { _ = a.store.DeleteOrg(context.Background(), bobOrg) })

	// Signed in, Bob sees the one item addressed to him, waiting on him.
	var mine struct {
		Items []partyItem `json:"items"`
		Email string      `json:"email"`
	}
	v.getJSON(t, "/api/party/projects/"+project+"/items", &mine)
	if len(mine.Items) != 1 || mine.Items[0].ID != letter.ID || !mine.Items[0].Waiting || mine.Items[0].With != "You" || mine.Email != bob {
		t.Fatalf("Bob's list %+v", mine)
	}
	// Nothing else: not the other project, not the host's own routes, not
	// the item kept inside, by any route.
	refused := map[string]string{
		"/api/party/projects/" + other + "/items": http.MethodGet,
		base: http.MethodGet,
		"/api/projects/" + project + "/delivery/" + letter.ID + "/export":      http.MethodGet,
		"/api/projects/" + project + "/documents":                              http.MethodGet,
		"/api/projects/" + project + "/partners":                               http.MethodGet,
		"/api/party/projects/" + project + "/items/" + secret.ID + "/export":   http.MethodGet,
		"/api/party/projects/" + project + "/items/" + newUUID(t) + "/export":  http.MethodGet,
		"/api/party/projects/" + newUUID(t) + "/items":                         http.MethodGet,
		"/api/party/projects/" + project + "/items/" + secret.ID + "/messages": http.MethodPost,
		"/api/party/projects/" + project + "/items/" + secret.ID + "/withdraw": http.MethodPost,
		"/api/projects/" + project + "/delivery/" + letter.ID + "/messages":    http.MethodPost,
		"/api/projects/" + project + "/delivery/" + letter.ID + "/addressees":  http.MethodPut,
	}
	for path, method := range refused {
		payload := []byte(nil)
		if method != http.MethodGet {
			payload = body(map[string]any{"body": "x", "version": 1})
		}
		if strings.HasSuffix(path, "/withdraw") {
			payload = body(map[string]any{"version": 1})
		}
		if got := v.status(t, method, path, payload); got != http.StatusNotFound {
			t.Errorf("%s %s as a party = %d, want 404", method, path, got)
		}
	}
	// He cannot withdraw what he did not lodge, and a stale version is refused.
	if got := v.status(t, http.MethodPost, "/api/party/projects/"+project+"/items/"+letter.ID+"/withdraw", body(map[string]any{"version": mine.Items[0].Version})); got != http.StatusUnprocessableEntity {
		t.Fatalf("withdrawing the host's item = %d", got)
	}
	if got := v.status(t, http.MethodPost, "/api/party/projects/"+project+"/items/"+letter.ID+"/messages", body(map[string]any{"version": mine.Items[0].Version - 1, "body": "Yes.", "result": map[string]any{"outcome": "answered"}})); got != http.StatusConflict {
		t.Fatalf("a stale formal response = %d", got)
	}
	// As the responder, his answer decides the letter. The host sees it as
	// the party's, and is told by mail.
	var answered partyItem
	v.call(t, http.MethodPost, "/api/party/projects/"+project+"/items/"+letter.ID+"/messages", body(map[string]any{"version": mine.Items[0].Version, "body": "The licence is in place until March.", "result": map[string]any{"outcome": "answered"}}), http.StatusCreated, &answered)
	if answered.Status != "answered" || len(answered.Messages) != 1 || answered.Messages[0].Side != "party" || answered.Messages[0].Author != bob {
		t.Fatalf("answered %+v", answered)
	}
	host.getJSON(t, base, &view)
	for _, it := range view.Items {
		if it.ID == letter.ID && (it.Status != "answered" || delivery.Letter(it.Content).Answer != "The licence is in place until March." || len(it.Messages) != 1) {
			t.Fatalf("the host's letter %s %+v", it.Status, it.Messages)
		}
	}

	// Bob lodges an EOT claim: received today, numbered, his, and frozen.
	var raised partyItem
	v.call(t, http.MethodPost, "/api/party/projects/"+project+"/items", body(map[string]any{"kind": "eot_claim", "title": "Rain, week 49", "words": "Rain stopped the pour.", "days_claimed": 3}), http.StatusCreated, &raised)
	if raised.Label != "EOT-2" || raised.Status != "open" || len(raised.Roles) != 1 || raised.Roles[0] != "raiser" || raised.Details["raised_by"] != bob {
		t.Fatalf("raised %+v", raised)
	}
	if got := v.status(t, http.MethodPost, "/api/party/projects/"+project+"/items", body(map[string]any{"kind": "instruction", "title": "Not theirs to give"})); got != http.StatusUnprocessableEntity {
		t.Fatalf("a party issued an instruction: %d", got)
	}
	// A party gives no result on its own claim.
	if got := v.status(t, http.MethodPost, "/api/party/projects/"+project+"/items/"+raised.ID+"/messages", body(map[string]any{"version": raised.Version, "result": map[string]any{"outcome": "granted", "days_granted": 3}})); got != http.StatusUnprocessableEntity {
		t.Fatalf("a raiser granted its own claim: %d", got)
	}
	host.ops(t, project, "delivery", http.StatusUnprocessableEntity, op("delivery.edit", map[string]any{"item": "EOT-2", "cause": "Rewritten by the host."}))
	// The host assesses it; with nobody named the response goes to Bob, who
	// sees it and is mailed a link.
	host.getJSON(t, base, &view)
	var claim delivery.Item
	for _, it := range view.Items {
		if it.ID == raised.ID {
			claim = it
		}
	}
	before = len(sink.Messages)
	host.call(t, http.MethodPost, base+"/"+claim.ID+"/messages", body(map[string]any{"version": claim.Version, "body": "Two days were critical.", "result": map[string]any{"outcome": "granted_in_part", "days_granted": 2}}), http.StatusCreated, nil)
	// A note kept inside the host is not Bob's to read.
	host.call(t, http.MethodPost, base+"/"+claim.ID+"/messages", body(map[string]any{"body": "Internal: check the diary.", "to": []string{"someone@host-internal.test"}}), http.StatusCreated, nil)
	v.getJSON(t, "/api/party/projects/"+project+"/items", &mine)
	for _, it := range mine.Items {
		if it.ID != raised.ID {
			continue
		}
		if it.Status != "assessed" || len(it.Messages) != 1 || !it.Messages[0].Formal || !it.Waiting {
			t.Fatalf("Bob's claim after assessment: %s waiting=%v %+v", it.Status, it.Waiting, it.Messages)
		}
	}
	if !strings.Contains(lastMail(t, sink, bob), "EOT-2") || len(sink.Messages) <= before {
		t.Fatal("Bob was not told of the result")
	}
	// His own copy, as a PDF.
	resp := v.do(t, http.MethodGet, "/api/party/projects/"+project+"/items/"+raised.ID+"/export", nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/pdf" {
		t.Fatalf("party export = %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	// The host settles it; Bob's follow-up reopens it.
	host.ops(t, project, "delivery", http.StatusOK, op("delivery.edit", map[string]any{"item": "EOT-2", "status": "closed"}))
	var reopened partyItem
	v.call(t, http.MethodPost, "/api/party/projects/"+project+"/items/"+raised.ID+"/messages", body(map[string]any{"body": "The third day was critical too."}), http.StatusCreated, &reopened)
	if reopened.Status != "assessed" {
		t.Fatalf("a follow-up left it %s", reopened.Status)
	}
	// He withdraws it: the way a frozen item is corrected.
	var withdrawn partyItem
	v.call(t, http.MethodPost, "/api/party/projects/"+project+"/items/"+raised.ID+"/withdraw", body(map[string]any{"version": reopened.Version}), http.StatusOK, &withdrawn)
	if withdrawn.Status != "withdrawn" {
		t.Fatalf("withdrawn %+v", withdrawn)
	}

	// The host cannot take the letter away from Bob once he has signed in:
	// clearing who it is addressed to leaves his place on it.
	host.call(t, http.MethodPut, base+"/"+letter.ID+"/addressees", body(map[string]any{"to": []string{}, "notify": false}), http.StatusOK, nil)
	v.getJSON(t, "/api/party/projects/"+project+"/items", &mine)
	if len(mine.Items) != 2 {
		t.Fatalf("Bob lost an item the host un-addressed: %d left", len(mine.Items))
	}
	// And a lodged item is never deleted: Undo of the add that made the
	// letter is refused, and the letter is still there.
	host.undo(t, project, letterAdd.ChangeID, http.StatusUnprocessableEntity)
	host.getJSON(t, base, &view)
	found := false
	for _, it := range view.Items {
		found = found || it.ID == letter.ID
	}
	if !found {
		t.Fatal("Undo deleted a lodged item")
	}

	// Another organisation with no grant reads nothing.
	stranger := a.member(t, newUUID(t))
	for _, path := range []string{"/api/party/projects/" + project + "/items", "/api/party/projects/" + project + "/items/" + letter.ID + "/export"} {
		if got := stranger.status(t, http.MethodGet, path, nil); got != http.StatusNotFound {
			t.Errorf("GET %s with no grant = %d", path, got)
		}
	}
	var none struct {
		Projects []any `json:"projects"`
	}
	stranger.getJSON(t, "/api/party/projects", &none)
	if len(none.Projects) != 0 {
		t.Fatalf("a stranger's party projects: %+v", none)
	}
	// A project another organisation holds a record on is not deleted.
	if got := host.status(t, http.MethodDelete, "/api/projects/"+project, nil); got != http.StatusConflict {
		t.Fatalf("deleting a project with a party = %d", got)
	}
	if got := host.status(t, http.MethodDelete, "/api/projects/"+other, nil); got != http.StatusOK && got != http.StatusNoContent {
		t.Fatalf("deleting a project with no party = %d", got)
	}
	if a.jevHits.Load() != 0 {
		t.Fatal("a party route called Jev")
	}
}

// With the switch off (the default) nothing of this exists.
func TestPartiesOffByDefault(t *testing.T) {
	a := newApp(t, withProfile(t))
	host := a.member(t, newUUID(t))
	project := host.createProject(t, "Parties off")
	host.ops(t, project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "letter", "title": "Hoarding", "received_on": "2026-12-01"}))
	var view struct {
		Items   []delivery.Item `json:"items"`
		Parties bool            `json:"parties"`
	}
	host.getJSON(t, "/api/projects/"+project+"/delivery", &view)
	if view.Parties {
		t.Fatal("parties read as on")
	}
	item := view.Items[0].ID
	for path, method := range map[string]string{
		"/api/party/link": http.MethodGet, "/api/party/projects": http.MethodGet, "/api/party/projects/" + project + "/items": http.MethodGet,
		"/api/projects/" + project + "/partners": http.MethodGet, "/api/party/session": http.MethodPost, "/api/party/link/signin": http.MethodPost,
		"/api/projects/" + project + "/delivery/" + item + "/addressees": http.MethodPut,
	} {
		payload := []byte(nil)
		if method != http.MethodGet {
			payload = body(map[string]any{"to": []string{"x@outside.test"}, "notify": true, "token": strings.Repeat("0", 64), "accept_terms": true})
		}
		if got := host.status(t, method, path, payload); got != http.StatusNotFound {
			t.Errorf("%s %s with parties off = %d, want 404", method, path, got)
		}
	}
}

// An address that already has a confirmed account is claimed when the item
// is lodged, with no sign-in step; an address whose account has a password
// but never confirmed the address is not signed in by the link; and a
// partner reads at its level.
func TestPartyKnownAccountsAndPartners(t *testing.T) {
	sink := &auth.Sink{}
	a := newApp(t, withProfile(t), withParties(sink))
	host := a.member(t, newUUID(t))
	project := host.createProject(t, "Partners")
	base := "/api/projects/" + project + "/delivery"
	carol := a.member(t, newUUID(t))
	var team struct {
		Members []struct{ Email string } `json:"members"`
	}
	carol.getJSON(t, "/api/team", &team)
	carolEmail := team.Members[0].Email

	host.ops(t, project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "letter", "title": "To Carol", "direction": "out", "received_on": "2026-12-01"}))
	host.ops(t, project, "delivery", http.StatusOK, op("delivery.add", map[string]any{"kind": "letter", "title": "Not to Carol", "direction": "out", "received_on": "2026-12-01"}))
	var view struct {
		Items []delivery.Item `json:"items"`
	}
	host.getJSON(t, base, &view)
	var toCarol, notCarol delivery.Item
	for _, it := range view.Items {
		if it.Title == "To Carol" {
			toCarol = it
		} else {
			notCarol = it
		}
	}
	// Before anything is addressed to her she has no grant.
	if got := carol.status(t, http.MethodGet, "/api/party/projects/"+project+"/items", nil); got != http.StatusNotFound {
		t.Fatalf("before lodging = %d", got)
	}
	host.call(t, http.MethodPut, base+"/"+toCarol.ID+"/addressees", body(map[string]any{"to": []string{carolEmail}, "notify": true}), http.StatusOK, nil)
	var mine struct {
		Items []partyItem `json:"items"`
	}
	carol.getJSON(t, "/api/party/projects/"+project+"/items", &mine)
	if len(mine.Items) != 1 || mine.Items[0].ID != toCarol.ID {
		t.Fatalf("Carol's list %+v", mine.Items)
	}
	// A reply addressed to nobody named is the host's own note: a party
	// does not read it, a register partner does.
	host.call(t, http.MethodPost, base+"/"+notCarol.ID+"/messages", body(map[string]any{"body": "A note on the other letter."}), http.StatusCreated, nil)
	// The host's owner names Carol's organisation a register partner: she
	// now reads every item and response, and still no member route.
	host.call(t, http.MethodPut, "/api/projects/"+project+"/partners", body(map[string]any{"email": carolEmail, "level": "register"}), http.StatusOK, nil)
	carol.getJSON(t, "/api/party/projects/"+project+"/items", &mine)
	if len(mine.Items) != 2 {
		t.Fatalf("a register partner's list has %d items", len(mine.Items))
	}
	for _, it := range mine.Items {
		if it.ID == notCarol.ID && len(it.Messages) != 1 {
			t.Fatalf("a register partner does not read the response: %+v", it.Messages)
		}
	}
	if got := carol.status(t, http.MethodGet, base, nil); got != http.StatusNotFound {
		t.Fatalf("a partner on a member route = %d", got)
	}
	// A partner is not the item's responder: it still gives no result.
	if got := carol.status(t, http.MethodPost, "/api/party/projects/"+project+"/items/"+notCarol.ID+"/messages", body(map[string]any{"version": notCarol.Version, "body": "x", "result": map[string]any{"outcome": "answered"}})); got != http.StatusUnprocessableEntity {
		t.Fatalf("a partner gave a result: %d", got)
	}
	// Back to a party: only what is addressed to her.
	host.call(t, http.MethodPut, "/api/projects/"+project+"/partners", body(map[string]any{"email": carolEmail, "level": "party"}), http.StatusOK, nil)
	carol.getJSON(t, "/api/party/projects/"+project+"/items", &mine)
	if len(mine.Items) != 1 {
		t.Fatalf("back to a party: %d items", len(mine.Items))
	}
	// A level above party is never given to an address nobody has proved,
	// and never by someone who is not an owner of the host.
	if got := host.status(t, http.MethodPut, "/api/projects/"+project+"/partners", body(map[string]any{"email": "nobody-" + newUUID(t) + "@nowhere.test", "level": "project"})); got != http.StatusUnprocessableEntity {
		t.Fatalf("a partner with no account = %d", got)
	}
	if got := carol.status(t, http.MethodPut, "/api/projects/"+project+"/partners", body(map[string]any{"email": carolEmail, "level": "project"})); got != http.StatusNotFound {
		t.Fatalf("a party raised its own level: %d", got)
	}

	// Dave signed up with a password and never confirmed his address. The
	// item link opens the item, but its sign-in link does not sign that
	// account in: someone else may have made it.
	dave := "dave-" + newUUID(t) + "@builder.test"
	d := a.visitor(t)
	d.call(t, http.MethodPost, "/api/signup", body(map[string]any{"email": dave, "password": "correct horse battery staple", "accept_terms": true}), http.StatusNoContent, nil)
	if acct, err := a.store.AccountByEmail(context.Background(), dave); err == nil {
		t.Cleanup(func() { _ = a.store.DeleteOrg(context.Background(), acct.OrgID) })
	}
	host.call(t, http.MethodPut, base+"/"+notCarol.ID+"/addressees", body(map[string]any{"to": []string{dave}, "notify": true}), http.StatusOK, nil)
	link := itemLinkPattern.FindStringSubmatch(lastMail(t, sink, dave))
	if link == nil {
		t.Fatal("no item link for Dave")
	}
	v := a.visitor(t)
	v.call(t, http.MethodPost, "/api/party/link", body(map[string]string{"token": link[1]}), http.StatusNoContent, nil)
	v.call(t, http.MethodPost, "/api/party/link/signin", []byte(`{}`), http.StatusNoContent, nil)
	signin := signinPattern.FindStringSubmatch(lastMail(t, sink, dave))
	if signin == nil {
		t.Fatal("no sign-in link for Dave")
	}
	if got := v.status(t, http.MethodPost, "/api/party/session", body(map[string]any{"token": signin[1], "accept_terms": true})); got != http.StatusConflict {
		t.Fatalf("an unconfirmed password account was signed in by the link: %d", got)
	}
	// And the unconfirmed account itself was not granted anything.
	if got := d.status(t, http.MethodGet, "/api/party/projects/"+project+"/items", nil); got != http.StatusNotFound {
		t.Fatalf("an unconfirmed account reads as a party: %d", got)
	}
}
