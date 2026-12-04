package httpapi_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"sitewise/internal/httpapi"
	"sitewise/internal/llm"
	psample "sitewise/internal/proposals/sample"
	tsample "sitewise/internal/tender/sample"
)

const pickList = `{"data":[
 {"id":"acme/eyes","name":"Acme: Eyes","context_length":200000,
  "architecture":{"input_modalities":["text","image"],"output_modalities":["text"]},
  "pricing":{"prompt":"0.000002","completion":"0.00001"},
  "supported_parameters":["tools","structured_outputs"],"endpoints":["/api/v1/messages"]},
 {"id":"zeta/words","name":"Zeta: Words","context_length":64000,
  "architecture":{"input_modalities":["text"],"output_modalities":["text"]},
  "pricing":{"prompt":"0.0000001","completion":"0.0000005"},
  "supported_parameters":["tools","structured_outputs"],"endpoints":["/api/v1/messages"]}
]}`

// withModels gives the server a list to pick from, served by a stand-in.
func withModels(t *testing.T) func(*httpapi.Options) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, pickList) }))
	t.Cleanup(srv.Close)
	return func(o *httpapi.Options) { o.Models = llm.NewCatalogue(srv.URL) }
}

// modelAsker records the model each tender pass was sent to.
type modelAsker struct {
	mu     sync.Mutex
	models []string
}

func (a *modelAsker) Ask(ctx context.Context, req llm.Request) (llm.Response, error) {
	a.mu.Lock()
	a.models = append(a.models, req.Model)
	a.mu.Unlock()
	return tsample.Model{}.Ask(ctx, req)
}

type pickView struct {
	Model struct {
		Choice        bool   `json:"choice"`
		ChatModel     string `json:"chat_model"`
		TenderModel   string `json:"tender_model"`
		DefaultTender string `json:"default_tender_model"`
		Enabled       bool   `json:"enabled"`
	} `json:"model"`
}

func TestAccountModelPicks(t *testing.T) {
	a := newApp(t, withTender(tsample.Model{}, tinyRender), withModels(t))
	m := a.member(t, newUUID(t))
	var account pickView
	m.getJSON(t, "/api/account", &account)
	if !account.Model.Choice || account.Model.ChatModel != "" || account.Model.DefaultTender != "claude-haiku-5-5" {
		t.Fatalf("%+v", account.Model)
	}
	var list struct {
		Models []llm.Model `json:"models"`
	}
	m.getJSON(t, "/api/account/models", &list)
	if len(list.Models) != 2 || list.Models[0].ID != "acme/eyes" || !list.Models[0].Images || list.Models[1].InPerM != 0.1 {
		t.Fatalf("%+v", list.Models)
	}
	put := func(who *member, body string, want int) {
		t.Helper()
		who.call(t, http.MethodPut, "/api/account/model", []byte(body), want, nil)
	}
	put(m, `{"chat_model":"zeta/words","tender_model":"acme/eyes"}`, http.StatusOK)
	m.getJSON(t, "/api/account", &account)
	if account.Model.ChatModel != "zeta/words" || account.Model.TenderModel != "acme/eyes" || account.Model.Enabled {
		t.Fatalf("a pick must not turn the switch: %+v", account.Model)
	}
	// One pick leaves the other; "" puts one back to the default.
	put(m, `{"chat_model":""}`, http.StatusOK)
	m.getJSON(t, "/api/account", &account)
	if account.Model.ChatModel != "" || account.Model.TenderModel != "acme/eyes" {
		t.Fatalf("%+v", account.Model)
	}
	put(m, `{"chat_model":"nobody/nothing"}`, http.StatusBadRequest)
	put(m, `{"chat_model":"zeta/words'; DROP TABLE orgs;--"}`, http.StatusBadRequest)
	// Tender reading sends page images; a model that cannot see is refused,
	// and the chat pick sent with it is not saved either.
	put(m, `{"chat_model":"zeta/words","tender_model":"zeta/words"}`, http.StatusBadRequest)
	m.getJSON(t, "/api/account", &account)
	if account.Model.ChatModel != "" || account.Model.TenderModel != "acme/eyes" {
		t.Fatalf("a refused write changed a pick: %+v", account.Model)
	}
	// Another org keeps its own.
	other := a.member(t, newUUID(t))
	other.getJSON(t, "/api/account", &account)
	if account.Model.ChatModel != "" || account.Model.TenderModel != "" {
		t.Fatalf("another org took the pick: %+v", account.Model)
	}
	anon := &member{app: a, client: &http.Client{}}
	if got := anon.status(t, http.MethodGet, "/api/account/models", nil); got != http.StatusUnauthorized {
		t.Fatalf("signed out: %d", got)
	}
	// A server that calls one provider directly offers no choice.
	plain := newApp(t, withTender(tsample.Model{}, tinyRender))
	p := plain.member(t, newUUID(t))
	p.getJSON(t, "/api/account", &account)
	if account.Model.Choice {
		t.Fatal("a server with no list offers a choice")
	}
	if got := p.status(t, http.MethodGet, "/api/account/models", nil); got != http.StatusNotFound {
		t.Fatalf("no list: %d", got)
	}
	put(p, `{"chat_model":"acme/eyes"}`, http.StatusConflict)
}

func TestTenderIsReadByTheOrgsPickedModel(t *testing.T) {
	ask := &modelAsker{}
	_, m, _, base, labels := tenderSetup(t, withTender(ask, tinyRender), withModels(t))
	m.modelSwitch(t, true, http.StatusOK)
	m.call(t, http.MethodPut, "/api/account/model", []byte(`{"tender_model":"acme/eyes"}`), http.StatusOK, nil)
	sub := m.dropTender(t, base, "Invented Planning Pty Ltd", labels, psample.Line{Label: "Zebra crossing study", Cents: 50000})
	m.waitTender(t, base, sub, "read")
	ask.mu.Lock()
	defer ask.mu.Unlock()
	if len(ask.models) == 0 {
		t.Fatal("no pass ran")
	}
	for _, model := range ask.models {
		if model != "acme/eyes" {
			t.Fatalf("read by %q", model)
		}
	}
}
