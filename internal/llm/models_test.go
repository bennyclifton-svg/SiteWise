package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// listJSON is the shape OpenRouter's list has, cut to what is read.
const listJSON = `{"data":[
 {"id":"zeta/plain","name":"Zeta: Plain","context_length":64000,
  "architecture":{"input_modalities":["text"],"output_modalities":["text"]},
  "pricing":{"prompt":"0.0000001","completion":"0.0000005"},
  "supported_parameters":["tools","structured_outputs"],"endpoints":["/api/v1/chat/completions","/api/v1/messages"]},
 {"id":"acme/thinker","name":"Acme: Thinker","context_length":200000,
  "architecture":{"input_modalities":["text","image"],"output_modalities":["text"]},
  "pricing":{"prompt":"0.000002","completion":"0.00001"},
  "supported_parameters":["tools","structured_outputs","reasoning"],"endpoints":["/api/v1/messages"],
  "reasoning":{"mandatory":true}},
 {"id":"acme/thinker:batch","name":"Acme: Thinker (batch)","context_length":200000,
  "architecture":{"input_modalities":["text"],"output_modalities":["text"]},
  "pricing":{"prompt":"0.000001","completion":"0.000005"},
  "supported_parameters":["tools","structured_outputs"],"endpoints":["/api/v1/batches"]},
 {"id":"acme/no-tools","name":"Acme: No tools","context_length":8000,
  "architecture":{"input_modalities":["text"],"output_modalities":["text"]},
  "pricing":{"prompt":"0.000001","completion":"0.000005"},
  "supported_parameters":["structured_outputs"],"endpoints":["/api/v1/messages"]},
 {"id":"acme/no-schema","name":"Acme: No schema","context_length":8000,
  "architecture":{"input_modalities":["text"],"output_modalities":["text"]},
  "pricing":{"prompt":"0.000001","completion":"0.000005"},
  "supported_parameters":["tools"],"endpoints":["/api/v1/messages"]},
 {"id":"acme/unpriced","name":"Acme: Unpriced","context_length":8000,
  "architecture":{"input_modalities":["text"],"output_modalities":["text"]},
  "pricing":{"prompt":"","completion":""},
  "supported_parameters":["tools","structured_outputs"],"endpoints":["/api/v1/messages"]},
 {"id":"<script>/x","name":"Bad id","context_length":8000,
  "architecture":{"input_modalities":["text"],"output_modalities":["text"]},
  "pricing":{"prompt":"0","completion":"0"},
  "supported_parameters":["tools","structured_outputs"],"endpoints":["/api/v1/messages"]}
]}`

func TestParseModelsKeepsOnlyUsableModels(t *testing.T) {
	models, err := parseModels([]byte(listJSON))
	if err != nil || len(models) != 2 {
		t.Fatalf("models %+v err %v", models, err)
	}
	// Sorted by name.
	a, z := models[0], models[1]
	if a.ID != "acme/thinker" || a.Maker != "acme" || !a.Images || !a.MustReason || a.InPerM != 2 || a.OutPerM != 10 || a.Context != 200000 {
		t.Fatalf("%+v", a)
	}
	if z.ID != "zeta/plain" || z.Images || z.MustReason || z.InPerM != 0.1 || z.OutPerM != 0.5 {
		t.Fatalf("%+v", z)
	}
	if _, err := parseModels([]byte(`{"data":[]}`)); err == nil {
		t.Fatal("an empty list must be an error, so the last good list is kept")
	}
	if _, err := parseModels([]byte(`<html>`)); err == nil {
		t.Fatal("a page that is not the list must be an error")
	}
}

// router stands in for OpenRouter: the list, and one streamed message.
type router struct {
	mu     sync.Mutex
	lists  int
	fail   bool
	auth   string
	bodies []map[string]any
}

func (r *router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch req.URL.Path {
	case "/v1/models":
		r.lists++
		if r.fail {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		_, _ = io.WriteString(w, listJSON)
	case "/v1/messages":
		r.auth = req.Header.Get("Authorization")
		var body map[string]any
		_ = json.NewDecoder(req.Body).Decode(&body)
		r.bodies = append(r.bodies, body)
		w.Header().Set("Content-Type", "text/event-stream")
		for _, e := range []string{
			`{"type":"message_start","message":{"id":"m","type":"message","role":"assistant","model":"x","content":[],"stop_reason":null,"usage":{"input_tokens":5,"output_tokens":0}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"{\"ok\":true}"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}`,
			`{"type":"message_stop"}`,
		} {
			var kind struct{ Type string }
			_ = json.Unmarshal([]byte(e), &kind)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind.Type, e)
		}
	default:
		http.NotFound(w, req)
	}
}

func TestCatalogueKeepsItsListWhenARefreshFails(t *testing.T) {
	r := &router{}
	srv := httptest.NewServer(r)
	defer srv.Close()
	c := NewCatalogue(srv.URL)
	if _, ok := c.Find("zeta/plain"); ok || c.Loaded() {
		t.Fatal("nothing is known before the first read")
	}
	if models, err := c.Models(context.Background()); err != nil || len(models) != 2 {
		t.Fatalf("%v %v", models, err)
	}
	if _, err := c.Models(context.Background()); err != nil || r.lists != 1 {
		t.Fatalf("a second read must answer from memory: %d fetches, %v", r.lists, err)
	}
	r.mu.Lock()
	r.fail = true
	r.mu.Unlock()
	if err := c.Refresh(context.Background()); err == nil {
		t.Fatal("a failed fetch must be an error")
	}
	if m, ok := c.Find("acme/thinker"); !ok || !m.MustReason {
		t.Fatal("the last good list was lost")
	}
}

func TestOpenRouterCallsCarryTheKeyTheDataRuleAndReasoning(t *testing.T) {
	r := &router{}
	srv := httptest.NewServer(r)
	defer srv.Close()
	c := New(Options{OpenRouterKey: "sk-or-test", APIKey: "sk-ant-unused", BaseURL: srv.URL})
	if c.Models() == nil {
		t.Fatal("a client on OpenRouter has a list")
	}
	if _, err := c.Models().Models(context.Background()); err != nil {
		t.Fatal(err)
	}
	schema := map[string]any{"type": "object", "properties": map[string]any{"ok": map[string]any{"type": "boolean"}}}
	for _, model := range []string{"zeta/plain", "acme/thinker"} {
		res, err := c.Ask(context.Background(), Request{Name: "t", Model: model, System: "s", Parts: []Part{{Text: "q"}}, Schema: schema, MaxTokens: 50})
		if err != nil || res.Text != `{"ok":true}` || res.StopReason != "end_turn" {
			t.Fatalf("%s: %+v %v", model, res, err)
		}
	}
	if r.auth != "Bearer sk-or-test" {
		t.Fatalf("authorization %q", strings.Replace(r.auth, "sk-", "sk…", 1))
	}
	kinds := []string{}
	for _, b := range r.bodies {
		provider, _ := b["provider"].(map[string]any)
		if provider["data_collection"] != "deny" {
			t.Fatalf("every call must carry the data rule: %v", b["provider"])
		}
		thinking, _ := b["thinking"].(map[string]any)
		kinds = append(kinds, fmt.Sprint(b["model"], " ", thinking["type"]))
	}
	// Reasoning stays off except for the model that refuses without it.
	if got := strings.Join(kinds, ", "); got != "zeta/plain disabled, acme/thinker adaptive" {
		t.Fatal(got)
	}
	if direct := New(Options{APIKey: "sk-ant-test"}); direct.Models() != nil {
		t.Fatal("a client that calls Anthropic directly offers no list")
	}
}
