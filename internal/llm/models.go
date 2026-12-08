package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Model is one model an org may choose, as OpenRouter lists it.
type Model struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Maker is the part of the id before the slash, for grouping.
	Maker   string `json:"maker"`
	Context int64  `json:"context"`
	// Prices are OpenRouter's, in US dollars per million tokens.
	InPerM  float64 `json:"in_per_m"`
	OutPerM float64 `json:"out_per_m"`
	// CacheReadPerM and CacheWritePerM are OpenRouter's cached-input
	// prices, nil when it states none (Rates counts those at InPerM).
	CacheReadPerM  *float64 `json:"-"`
	CacheWritePerM *float64 `json:"-"`
	// Images: the model reads page images, which tender reading sends.
	Images bool `json:"images"`
	// MustReason: the model refuses a request that turns reasoning off.
	MustReason bool `json:"-"`
}

// Catalogue is OpenRouter's list of the models that can do both things
// SiteWise asks of a model: call tools (chat) and answer to a JSON schema
// (tender reading). It is read once and kept; no model call waits on it.
type Catalogue struct {
	url  string
	http *http.Client
	ttl  time.Duration
	now  func() time.Time

	mu         sync.Mutex
	models     []Model
	byID       map[string]Model
	at         time.Time
	refreshing bool
}

// NewCatalogue reads the list from base ("" means OpenRouter).
func NewCatalogue(base string) *Catalogue {
	if base == "" {
		base = OpenRouterURL
	}
	return &Catalogue{
		url:  strings.TrimRight(base, "/") + "/v1/models?supported_parameters=tools,structured_outputs",
		http: &http.Client{Timeout: 10 * time.Second},
		ttl:  time.Hour,
		now:  time.Now,
	}
}

// Models returns the list. The first call fetches it; later calls answer
// from memory and, once the list is an hour old, refresh it behind the
// answer. A failed refresh keeps the list it had.
func (c *Catalogue) Models(ctx context.Context) ([]Model, error) {
	if c == nil {
		return nil, ErrOff
	}
	c.mu.Lock()
	models, stale := c.models, c.now().Sub(c.at) > c.ttl
	if models != nil && stale && !c.refreshing {
		c.refreshing = true
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			_ = c.Refresh(ctx)
			c.mu.Lock()
			c.refreshing = false
			c.mu.Unlock()
		}()
	}
	c.mu.Unlock()
	if models != nil {
		return models, nil
	}
	if err := c.Refresh(ctx); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.models, nil
}

// Loaded reports whether the list has been read at least once.
func (c *Catalogue) Loaded() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.models != nil
}

// Find answers from memory only, so a model call never waits on the list.
func (c *Catalogue) Find(id string) (Model, bool) {
	if c == nil {
		return Model{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	m, ok := c.byID[id]
	return m, ok
}

// Refresh fetches the list now.
func (c *Catalogue) Refresh(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("llm: model list: %s", res.Status)
	}
	// The list is a few megabytes; anything far larger is not the list.
	body, err := io.ReadAll(io.LimitReader(res.Body, 32<<20))
	if err != nil {
		return err
	}
	models, err := parseModels(body)
	if err != nil {
		return err
	}
	byID := make(map[string]Model, len(models))
	for _, m := range models {
		byID[m.ID] = m
	}
	c.mu.Lock()
	c.models, c.byID, c.at = models, byID, c.now()
	c.mu.Unlock()
	return nil
}

func parseModels(body []byte) ([]Model, error) {
	var wire struct {
		Data []struct {
			ID            string `json:"id"`
			Name          string `json:"name"`
			ContextLength int64  `json:"context_length"`
			Architecture  struct {
				Input  []string `json:"input_modalities"`
				Output []string `json:"output_modalities"`
			} `json:"architecture"`
			Pricing struct {
				Prompt     string `json:"prompt"`
				Completion string `json:"completion"`
				CacheRead  string `json:"input_cache_read"`
				CacheWrite string `json:"input_cache_write"`
			} `json:"pricing"`
			Supported []string `json:"supported_parameters"`
			Endpoints []string `json:"endpoints"`
			Reasoning *struct {
				Mandatory bool `json:"mandatory"`
			} `json:"reasoning"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &wire); err != nil {
		return nil, fmt.Errorf("llm: model list: %w", err)
	}
	models := make([]Model, 0, len(wire.Data))
	for _, w := range wire.Data {
		maker, _, ok := strings.Cut(w.ID, "/")
		// The filter in the URL is OpenRouter's; these checks are ours, so a
		// model that cannot do the work is never offered whatever came back.
		// The messages endpoint is the one this client speaks, and a batch
		// model does not have it.
		if !ok || !modelID(w.ID) || !slices.Contains(w.Supported, "tools") || !slices.Contains(w.Supported, "structured_outputs") ||
			!slices.Contains(w.Endpoints, "/api/v1/messages") || !slices.Contains(w.Architecture.Output, "text") {
			continue
		}
		in, errIn := strconv.ParseFloat(w.Pricing.Prompt, 64)
		out, errOut := strconv.ParseFloat(w.Pricing.Completion, 64)
		if errIn != nil || errOut != nil || in < 0 || out < 0 {
			// A model with no stated price is not one to choose blind.
			continue
		}
		name := w.Name
		if name == "" {
			name = w.ID
		}
		models = append(models, Model{
			ID: w.ID, Name: name, Maker: maker, Context: w.ContextLength,
			InPerM: perMillion(in), OutPerM: perMillion(out),
			Images:        slices.Contains(w.Architecture.Input, "image"),
			MustReason:    w.Reasoning != nil && w.Reasoning.Mandatory,
			CacheReadPerM: statedPrice(w.Pricing.CacheRead), CacheWritePerM: statedPrice(w.Pricing.CacheWrite),
		})
	}
	if len(models) == 0 {
		return nil, fmt.Errorf("llm: model list: no usable model")
	}
	sort.Slice(models, func(i, j int) bool { return strings.ToLower(models[i].Name) < strings.ToLower(models[j].Name) })
	return models, nil
}

// statedPrice is a stated price per token in dollars per million, or nil
// when none is stated.
func statedPrice(perToken string) *float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(perToken), 64)
	if err != nil || v < 0 {
		return nil
	}
	m := perMillion(v)
	return &m
}

// perMillion turns a price per token into dollars per million, to the cent
// of a cent, so 0.0000001 shows as 0.1 and not 0.09999999.
func perMillion(perToken float64) float64 {
	v, _ := strconv.ParseFloat(strconv.FormatFloat(perToken*1e6, 'f', 4, 64), 64)
	return v
}

// modelID reports whether id is shaped like an OpenRouter model id.
func modelID(id string) bool {
	if len(id) > 120 || strings.Count(id, "/") != 1 || strings.HasPrefix(id, "/") || strings.HasSuffix(id, "/") {
		return false
	}
	for _, r := range id {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("/-._:", r)
		if !ok {
			return false
		}
	}
	return true
}

// ModelID reports whether id could name a model through OpenRouter.
func ModelID(id string) bool { return modelID(id) }
