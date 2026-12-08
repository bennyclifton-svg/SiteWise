// Package llm is the one client for the one LLM that AGENTS.md rule 1
// allows. It carries what it is given and returns what the model wrote. It
// knows nothing about tenders or chat.
package llm

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

var (
	// ErrOff: no key is configured.
	ErrOff = errors.New("llm: off")
	// ErrBusy: too many calls have just failed; try later.
	ErrBusy = errors.New("llm: unavailable")
	// ErrRefused: the model declined the request.
	ErrRefused = errors.New("llm: declined")
)

// Part is one block of the user message: text, or a JPEG.
type Part struct {
	Text      string
	ImageJPEG string // base64, no newlines; when set, Text is ignored
}

// Request is one call. It has no field for a user, an org or a project, so
// none can be sent.
type Request struct {
	Name      string // for the log, e.g. "tender_pass"
	Model     string
	System    string
	Parts     []Part
	Schema    map[string]any // JSON schema the answer must follow
	MaxTokens int64
	Timeout   time.Duration // zero means two minutes
	// Think lets the model reason first. The client sets it for a model
	// that refuses to answer without.
	Think bool
}

// Response is the model's answer.
type Response struct {
	Text       string
	StopReason string // "end_turn", "max_tokens", ...
	InTokens   int64
	OutTokens  int64
	Latency    time.Duration
}

// Asker is what callers depend on, so tests and benches can stand in.
type Asker interface {
	Ask(ctx context.Context, req Request) (Response, error)
}

// OpenRouterURL is where OpenRouter answers in Anthropic's message format.
const OpenRouterURL = "https://openrouter.ai/api"

type Options struct {
	APIKey string
	// OpenRouterKey, when set, sends every call through OpenRouter instead
	// of straight to Anthropic, and APIKey is not used. Model ids are then
	// OpenRouter's ("anthropic/claude-haiku-5.5").
	OpenRouterKey string
	// BaseURL overrides where calls go; tests point it at a stand-in.
	BaseURL       string
	Logger        *slog.Logger
	MaxConcurrent int // zero means 4
}

type Client struct {
	// models is OpenRouter's list; nil when calls go straight to Anthropic.
	models    *Catalogue
	send      func(context.Context, Request) (Response, error)
	talk      func(context.Context, Conversation, func(string)) (Turn, error)
	slots     chan struct{}
	log       *slog.Logger
	now       func() time.Time
	mu        sync.Mutex
	fails     int
	openUntil time.Time
}

// New returns a client. With no key every Ask returns ErrOff.
func New(opts Options) *Client {
	var send func(context.Context, Request) (Response, error)
	if opts.OpenRouterKey != "" {
		base := opts.BaseURL
		if base == "" {
			base = OpenRouterURL
		}
		// OpenRouter takes its key as a bearer token.
		// Project text goes only to providers that do not keep it to train on.
		client := anthropic.NewClient(option.WithBaseURL(base), option.WithAuthToken(opts.OpenRouterKey), option.WithMaxRetries(1),
			option.WithJSONSet("provider", map[string]any{"data_collection": "deny"}))
		c := newWithSend(opts, sdkSend(client))
		c.talk = sdkTalk(client)
		c.models = NewCatalogue(base)
		return c
	}
	if opts.APIKey != "" {
		client := anthropic.NewClient(option.WithAPIKey(opts.APIKey), option.WithMaxRetries(1))
		c := newWithSend(opts, sdkSend(client))
		c.talk = sdkTalk(client)
		return c
	}
	return newWithSend(opts, send)
}

func newWithSend(opts Options, send func(context.Context, Request) (Response, error)) *Client {
	n := opts.MaxConcurrent
	if n <= 0 {
		n = 4
	}
	log := opts.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Client{send: send, slots: make(chan struct{}, n), log: log, now: time.Now}
}

// On reports whether a key is configured.
func (c *Client) On() bool { return c != nil && (c.send != nil || c.talk != nil) }

// Models is the list an org chooses from, or nil when calls go straight to
// Anthropic and there is nothing to choose.
func (c *Client) Models() *Catalogue {
	if c == nil {
		return nil
	}
	return c.models
}

// mustThink reports whether the model refuses a request with reasoning
// off. It answers from the list already in memory, and from Anthropic's
// own rule for the models that cannot have thinking switched off, which
// holds whether or not the list has been read (or exists at all, when calls
// go straight to Anthropic).
func (c *Client) mustThink(model string) bool {
	if AlwaysThinks(model) {
		return true
	}
	m, ok := c.models.Find(model)
	return ok && m.MustReason
}

// alwaysThinking are the model ids, under Anthropic's spelling and
// OpenRouter's, that answer a request with thinking "disabled" with an
// error at every effort: Claude Opus 5.5, and the Fable and Mythos 5 line
// (Anthropic's model notes, 8 December 2026). Sonnet 5.5 is not here: it
// takes "between_tools" (thinkingOff).
var alwaysThinking = []string{
	"claude-opus-5-5", "anthropic/claude-opus-5.5",
	"claude-fable-5", "anthropic/claude-fable-5",
	"claude-mythos-5", "anthropic/claude-mythos-5",
}

// AlwaysThinks reports whether model cannot have thinking switched off.
func AlwaysThinks(model string) bool {
	for _, p := range alwaysThinking {
		if model == p || strings.HasPrefix(model, p+"-") || strings.HasPrefix(model, p+".") || strings.HasPrefix(model, p+":") {
			return true
		}
	}
	return false
}

func (c *Client) Ask(ctx context.Context, req Request) (Response, error) {
	if c == nil || c.send == nil {
		return Response{}, ErrOff
	}
	release, err := c.enter(ctx)
	if err != nil {
		return Response{}, err
	}
	defer release()
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	began := c.now()
	req.Think = req.Think || c.mustThink(req.Model)
	res, err := c.send(ctx, req)
	res.Latency = c.now().Sub(began)
	c.settle(err)
	class := "ok"
	if err != nil {
		class = errorClass(err)
	}
	// Never log the request or the answer: they hold a firm's prices.
	c.log.Info("llm call", "name", req.Name, "model", req.Model, "class", class, "stop", res.StopReason,
		"latency_ms", res.Latency.Milliseconds(), "in_tokens", res.InTokens, "out_tokens", res.OutTokens)
	return res, err
}

// enter refuses while the breaker is open, then waits for a slot. Ask and
// Converse share both, so chat and the tender pass cannot together exceed
// the limit.
func (c *Client) enter(ctx context.Context) (release func(), err error) {
	c.mu.Lock()
	open := c.now().Before(c.openUntil)
	c.mu.Unlock()
	if open {
		return nil, ErrBusy
	}
	select {
	case c.slots <- struct{}{}:
		return func() { <-c.slots }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// settle counts a call's result towards the breaker: five failures in a row
// open it for a minute. A refusal is an answer, not a failure.
func (c *Client) settle(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err == nil || errors.Is(err, ErrRefused) {
		c.fails = 0
		return
	}
	c.fails++
	if c.fails >= 5 {
		c.openUntil, c.fails = c.now().Add(time.Minute), 0
	}
}

func errorClass(err error) string {
	var apiErr *anthropic.Error
	switch {
	case errors.Is(err, ErrRefused):
		return "refused"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.As(err, &apiErr):
		return "http_" + http.StatusText(apiErr.StatusCode)
	}
	return "transport"
}

// Retryable reports whether a later attempt could succeed.
func Retryable(err error) bool {
	if err == nil || errors.Is(err, ErrOff) || errors.Is(err, ErrRefused) {
		return false
	}
	var apiErr *anthropic.Error
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode == 408 || apiErr.StatusCode == 429 || apiErr.StatusCode >= 500
	}
	return true
}

func sdkSend(client anthropic.Client) func(context.Context, Request) (Response, error) {
	return func(ctx context.Context, req Request) (Response, error) {
		blocks := make([]anthropic.ContentBlockParamUnion, 0, len(req.Parts))
		for _, p := range req.Parts {
			if p.ImageJPEG != "" {
				blocks = append(blocks, anthropic.NewImageBlockBase64("image/jpeg", p.ImageJPEG))
				continue
			}
			blocks = append(blocks, anthropic.NewTextBlock(p.Text))
		}
		params := anthropic.MessageNewParams{
			Model:     anthropic.Model(req.Model),
			MaxTokens: req.MaxTokens,
			System:    []anthropic.TextBlockParam{{Text: req.System}},
			Messages:  []anthropic.MessageParam{anthropic.NewUserMessage(blocks...)},
			// Thinking off and low effort were the fastest set-up that held
			// accuracy in the trial (design section 14).
			Thinking: thinking(req.Model, req.Think),
			OutputConfig: anthropic.OutputConfigParam{
				Effort: anthropic.OutputConfigEffortLow,
				Format: anthropic.JSONOutputFormatParam{Schema: req.Schema},
			},
		}
		// Streamed, so a long answer does not hit an HTTP timeout.
		stream := client.Messages.NewStreaming(ctx, params)
		msg := anthropic.Message{}
		for stream.Next() {
			if err := msg.Accumulate(stream.Current()); err != nil {
				return Response{}, err
			}
		}
		if err := stream.Err(); err != nil {
			return Response{}, err
		}
		out := Response{StopReason: string(msg.StopReason), InTokens: msg.Usage.InputTokens, OutTokens: msg.Usage.OutputTokens}
		if msg.StopReason == anthropic.StopReasonRefusal {
			return out, ErrRefused
		}
		for _, block := range msg.Content {
			if t, ok := block.AsAny().(anthropic.TextBlock); ok {
				out.Text += t.Text
			}
		}
		return out, nil
	}
}
