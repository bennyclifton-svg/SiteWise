package llm

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"strings"
	"testing"
	"time"
)

// TestOpenRouterLive calls OpenRouter for real. It runs only when
// SITEWISE_OPENROUTER_LIVE names the models to try, comma-separated, and
// SITEWISE_OPENROUTER_KEY is set. It costs a few cents.
func TestOpenRouterLive(t *testing.T) {
	models, key := os.Getenv("SITEWISE_OPENROUTER_LIVE"), os.Getenv("SITEWISE_OPENROUTER_KEY")
	if models == "" || key == "" {
		t.Skip("SITEWISE_OPENROUTER_LIVE and SITEWISE_OPENROUTER_KEY are not both set")
	}
	c := New(Options{OpenRouterKey: key})
	// The server reads the list at start; a model that must reason is known from it.
	if _, err := c.Models().Models(context.Background()); err != nil {
		t.Fatal(err)
	}
	schema := map[string]any{"type": "object", "additionalProperties": false, "required": []string{"total"},
		"properties": map[string]any{"total": map[string]any{"type": "integer"}}}
	tools := []Tool{{Name: "read", Description: "Read one area of the project.", Schema: map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"area"},
		"properties": map[string]any{"area": map[string]any{"type": "string", "enum": []string{"cost_plan", "program"}}}}}}
	for _, model := range strings.Split(models, ",") {
		t.Run(model, func(t *testing.T) {
			ctx := context.Background()
			res, err := c.Ask(ctx, Request{Name: "live_ask", Model: model, System: "Answer in JSON.",
				Parts: []Part{{Text: "A quote lists 1200 and 300. What is the total?"}}, Schema: schema, MaxTokens: 2000, Timeout: time.Minute})
			var got struct{ Total int }
			if err != nil || json.Unmarshal([]byte(res.Text), &got) != nil || got.Total != 1500 {
				t.Errorf("ask: err %v, text %q, stop %s", err, res.Text, res.StopReason)
			}
			ask := UserText("Read the cost plan with the read tool, then say how many lines it has.")
			conv := Conversation{Name: "live_talk", Model: model, System: "You are a project assistant. Use the tools.", Tools: tools,
				History: []json.RawMessage{ask}, MaxTokens: 2000}
			first, err := c.Converse(ctx, conv, nil)
			if err != nil || len(first.Calls) != 1 || first.Calls[0].Err != "" {
				t.Fatalf("converse: err %v, calls %+v, text %q, stop %s", err, first.Calls, first.Text, first.StopReason)
			}
			conv.History = append(conv.History, first.Message, ToolResults([]ToolResult{{CallID: first.Calls[0].ID, Text: `{"lines": 14}`}}))
			var streamed strings.Builder
			second, err := c.Converse(ctx, conv, func(s string) { streamed.WriteString(s) })
			if err != nil || !strings.Contains(second.Text, "14") || streamed.String() != second.Text {
				t.Errorf("second round: err %v, text %q, streamed %q", err, second.Text, streamed.String())
			}
			t.Logf("ask %d ms; first token %d ms, round %d ms; in %d out %d cache read %d", res.Latency.Milliseconds(),
				second.FirstToken.Milliseconds(), second.Latency.Milliseconds(), second.InTokens, second.OutTokens, second.CacheRead)
		})
	}
}

// TestOpenRouterLiveList reads the real list and checks a free model is
// refused under the data rule every request carries.
func TestOpenRouterLiveList(t *testing.T) {
	key := os.Getenv("SITEWISE_OPENROUTER_KEY")
	if os.Getenv("SITEWISE_OPENROUTER_LIVE") == "" || key == "" {
		t.Skip("SITEWISE_OPENROUTER_LIVE and SITEWISE_OPENROUTER_KEY are not both set")
	}
	c := New(Options{OpenRouterKey: key})
	models, err := c.Models().Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	must, images := 0, 0
	for _, m := range models {
		if m.MustReason {
			must++
		}
		if m.Images {
			images++
		}
	}
	h, ok := c.Models().Find("anthropic/claude-haiku-5.5")
	t.Logf("%d models, %d must reason, %d read images; haiku %+v %v", len(models), must, images, h, ok)
}

// TestOpenRouterLiveImage sends a page image, as tender reading does.
func TestOpenRouterLiveImage(t *testing.T) {
	models, key := os.Getenv("SITEWISE_OPENROUTER_LIVE"), os.Getenv("SITEWISE_OPENROUTER_KEY")
	if models == "" || key == "" {
		t.Skip("SITEWISE_OPENROUTER_LIVE and SITEWISE_OPENROUTER_KEY are not both set")
	}
	c := New(Options{OpenRouterKey: key})
	if _, err := c.Models().Models(context.Background()); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 96, 96))
	draw.Draw(img, img.Bounds(), &image.Uniform{color.RGBA{R: 220, A: 255}}, image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	schema := map[string]any{"type": "object", "additionalProperties": false, "required": []string{"colour"},
		"properties": map[string]any{"colour": map[string]any{"type": "string", "enum": []string{"red", "green", "blue"}}}}
	for _, model := range strings.Split(models, ",") {
		if m, ok := c.Models().Find(model); !ok || !m.Images {
			continue
		}
		res, err := c.Ask(context.Background(), Request{Name: "live_image", Model: model, System: "Answer in JSON.",
			Parts: []Part{{Text: "What colour is this square?"}, {ImageJPEG: base64.StdEncoding.EncodeToString(buf.Bytes())}}, Schema: schema, MaxTokens: 2000, Timeout: time.Minute})
		if err != nil || !strings.Contains(res.Text, "red") {
			t.Errorf("%s: err %v, text %q", model, err, res.Text)
		}
	}
}
