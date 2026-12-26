package minimax_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bizshuk/agentsdk/core"
	"github.com/bizshuk/agentsdk/provider"
	"github.com/bizshuk/agentsdk/provider/minimax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// cannedAnthropicResponse is the minimal /v1/messages non-stream response
// minimax returns. Wire format matches Anthropic's spec.
const cannedAnthropicResponse = `{
  "id": "msg_test",
  "type": "message",
  "role": "assistant",
  "model": "minimax-M2",
  "stop_reason": "end_turn",
  "content": [
    {"type": "text", "text": "hello from minimax"}
  ],
  "usage": {"input_tokens": 7, "output_tokens": 4}
}`

// newFakeMinimax stands up an httptest server that pretends to be the
// minimax Anthropic-compat endpoint. The handler records the inbound
// request headers and body for assertion, and returns cannedAnthropicResponse.
func newFakeMinimax(t *testing.T) (*httptest.Server, *http.Request, *string) {
	t.Helper()
	var seenBody string
	var seenReq http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenReq = *r
		body, _ := io.ReadAll(r.Body)
		seenBody = string(body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(cannedAnthropicResponse))
	}))
	t.Cleanup(srv.Close)
	return srv, &seenReq, &seenBody
}

func TestNewRequiresAPIKey(t *testing.T) {
	t.Setenv("MINIMAX_API_KEY", "")
	_, err := provider.New("minimax", provider.Options{})
	assert.Error(t, err)
}

func minimaxConfig(baseURL, apiKey string) provider.ResolvedConfig {
	return provider.ResolvedConfig{
		BaseURL: baseURL,
		Auth:    core.Auth{APIKey: apiKey},
	}
}

func TestBearerHeader(t *testing.T) {
	// minimax uses x-api-key, NOT Authorization: Bearer — that's the
	// Anthropic-Messages convention.
	srv, seen, _ := newFakeMinimax(t)
	p, err := minimax.New(minimaxConfig(srv.URL, "sk-test-key"))
	require.NoError(t, err)

	_, err = p.Generate(context.Background(), core.ModelRequest{
		Messages: []core.Message{{Role: core.ROLE_USER, Parts: []core.Part{{Kind: core.PART_KIND_PLAIN_TEXT, Text: "hi"}}}},
	})
	require.NoError(t, err)

	assert.Equal(t, "sk-test-key", seen.Header.Get("x-api-key"))
	assert.Empty(t, seen.Header.Get("Authorization"))
}

func TestGenerateAgainstFakeServer(t *testing.T) {
	srv, _, _ := newFakeMinimax(t)
	p, err := minimax.New(minimaxConfig(srv.URL, "sk-test"))
	require.NoError(t, err)

	mr, err := p.Generate(context.Background(), core.ModelRequest{
		Messages: []core.Message{{Role: core.ROLE_USER, Parts: []core.Part{{Kind: core.PART_KIND_PLAIN_TEXT, Text: "hi"}}}},
	})
	require.NoError(t, err)
	assert.Equal(t, "hello from minimax", mr.Text)
	assert.Equal(t, "end_turn", mr.StopReason)
	assert.Equal(t, 7, mr.Usage.InputTokens)
	assert.Equal(t, 4, mr.Usage.OutputTokens)
	assert.Equal(t, 11, mr.Usage.TotalTokens)
}

// TestGenerateHonoursCallerTimeout pins that Options.Timeout reaches the
// HTTP client: a hardcoded client timeout cut long analysis calls at 120s
// no matter what the caller configured.
func TestGenerateHonoursCallerTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		_, _ = w.Write([]byte(cannedAnthropicResponse))
	}))
	t.Cleanup(srv.Close)

	cfg := minimaxConfig(srv.URL, "sk-test")
	cfg.Timeout = 50 * time.Millisecond
	p, err := minimax.New(cfg)
	require.NoError(t, err)

	_, err = p.Generate(context.Background(), core.ModelRequest{
		Messages: []core.Message{{Role: core.ROLE_USER, Parts: []core.Part{{Kind: core.PART_KIND_PLAIN_TEXT, Text: "hi"}}}},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Client.Timeout exceeded")
}

func TestThinkingRoundTrip(t *testing.T) {
	var requestBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, json.NewDecoder(r.Body).Decode(&requestBody))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id":"msg_1","type":"message","role":"assistant","model":"MiniMax-M3",
			"stop_reason":"end_turn",
			"content":[{"type":"thinking","thinking":"inspect","signature":"sig-out"},{"type":"text","text":"done"}],
			"usage":{"input_tokens":1,"output_tokens":2}
		}`))
	}))
	defer srv.Close()

	p, err := minimax.New(minimaxConfig(srv.URL, "k"))
	require.NoError(t, err)
	result, err := p.Generate(context.Background(), core.ModelRequest{
		Messages: []core.Message{{
			Role: core.ROLE_ASSISTANT,
			Parts: []core.Part{{
				Kind:      core.PART_KIND_REASONING,
				Text:      "previous",
				Reasoning: &core.ReasoningState{Signature: "sig-in"},
			}},
		}},
	})
	require.NoError(t, err)

	messages := requestBody["messages"].([]any)
	content := messages[0].(map[string]any)["content"].([]any)
	assert.Equal(t, "thinking", content[0].(map[string]any)["type"])
	assert.Equal(t, "sig-in", content[0].(map[string]any)["signature"])
	require.Len(t, result.Parts, 2)
	assert.Equal(t, core.PART_KIND_REASONING, result.Parts[0].Kind)
	require.NotNil(t, result.Parts[0].Reasoning)
	assert.Equal(t, "sig-out", result.Parts[0].Reasoning.Signature)
	assert.Equal(t, "done", result.Text)
}

func TestGenerateRejectsResponsesReasoningMetadata(t *testing.T) {
	p, err := minimax.New(minimaxConfig("", "k"))
	require.NoError(t, err)

	_, err = p.Generate(context.Background(), core.ModelRequest{
		Messages: []core.Message{{
			Role: core.ROLE_ASSISTANT,
			Parts: []core.Part{{
				Kind:      core.PART_KIND_REASONING,
				Text:      "inspect",
				Reasoning: &core.ReasoningState{EncryptedContent: "encrypted"},
			}},
		}},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Responses continuation metadata")
}

func TestRequestBodyValidate(t *testing.T) {
	// Missing model.
	err := minimax.RequestBody{}.Validate()
	assert.Error(t, err)

	// Missing max_tokens.
	err = minimax.RequestBody{Model: "minimax-M2"}.Validate()
	assert.Error(t, err)

	// Missing messages.
	err = minimax.RequestBody{Model: "minimax-M2", MaxTokens: 100}.Validate()
	assert.Error(t, err)

	// Bad role.
	err = minimax.RequestBody{
		Model:     "minimax-M2",
		MaxTokens: 100,
		Messages:  []minimax.MessageParam{{Role: "tool", Content: []minimax.ContentParam{{Type: "text", Text: "x"}}}},
	}.Validate()
	assert.Error(t, err)

	// Empty content.
	err = minimax.RequestBody{
		Model:     "minimax-M2",
		MaxTokens: 100,
		Messages:  []minimax.MessageParam{{Role: "user", Content: nil}},
	}.Validate()
	assert.Error(t, err)

	// Happy path.
	err = minimax.RequestBody{
		Model:     "minimax-M2",
		MaxTokens: 100,
		Messages:  []minimax.MessageParam{{Role: "user", Content: []minimax.ContentParam{{Type: "text", Text: "hi"}}}},
	}.Validate()
	assert.NoError(t, err)
}

func TestSystemPromptLifted(t *testing.T) {
	// System messages must end up in the top-level `system` field, not
	// inside the messages array.
	srv, _, seenBody := newFakeMinimax(t)
	p, err := minimax.New(minimaxConfig(srv.URL, "sk-test"))
	require.NoError(t, err)

	_, err = p.Generate(context.Background(), core.ModelRequest{
		Messages: []core.Message{
			{Role: core.ROLE_SYSTEM, Parts: []core.Part{{Kind: core.PART_KIND_PLAIN_TEXT, Text: "be terse"}}},
			{Role: core.ROLE_USER, Parts: []core.Part{{Kind: core.PART_KIND_PLAIN_TEXT, Text: "ping"}}},
		},
	})
	require.NoError(t, err)

	var sent map[string]any
	require.NoError(t, json.Unmarshal([]byte(*seenBody), &sent))
	assert.Equal(t, "be terse", sent["system"])

	msgs, ok := sent["messages"].([]any)
	require.True(t, ok)
	for _, raw := range msgs {
		m := raw.(map[string]any)
		assert.NotEqual(t, "system", m["role"], "system role must not appear inside messages")
	}
}

func TestMaxTokensDefault(t *testing.T) {
	// When req.MaxTokens is 0, we default to 8096 so the API never rejects
	// us with "max_tokens must be specified".
	srv, _, seenBody := newFakeMinimax(t)
	p, err := minimax.New(minimaxConfig(srv.URL, "sk-test"))
	require.NoError(t, err)

	_, err = p.Generate(context.Background(), core.ModelRequest{
		Messages: []core.Message{{Role: core.ROLE_USER, Parts: []core.Part{{Kind: core.PART_KIND_PLAIN_TEXT, Text: "hi"}}}},
	})
	require.NoError(t, err)

	var sent map[string]any
	require.NoError(t, json.Unmarshal([]byte(*seenBody), &sent))
	// JSON numbers decode to float64.
	assert.Equal(t, float64(8096), sent["max_tokens"])
}

func TestMaxTokensExplicit(t *testing.T) {
	// When req.MaxTokens is set, we forward it verbatim.
	srv, _, seenBody := newFakeMinimax(t)
	p, err := minimax.New(minimaxConfig(srv.URL, "sk-test"))
	require.NoError(t, err)

	_, err = p.Generate(context.Background(), core.ModelRequest{
		Options:  core.ModelOptions{MaxTokens: 1024},
		Messages: []core.Message{{Role: core.ROLE_USER, Parts: []core.Part{{Kind: core.PART_KIND_PLAIN_TEXT, Text: "hi"}}}},
	})
	require.NoError(t, err)

	var sent map[string]any
	require.NoError(t, json.Unmarshal([]byte(*seenBody), &sent))
	assert.Equal(t, float64(1024), sent["max_tokens"])
}

func TestImagePartEncodedAsBase64Block(t *testing.T) {
	// A dropped image part is invisible: the request still succeeds and the
	// model answers a vision prompt from the text alone. Pin the block onto
	// the wire so a regression fails here instead of looking like a dumb model.
	srv, _, seenBody := newFakeMinimax(t)
	p, err := minimax.New(minimaxConfig(srv.URL, "sk-test"))
	require.NoError(t, err)

	pixels := []byte{0xFF, 0xD8, 0xFF, 0x00, 0x01}
	_, err = p.Generate(context.Background(), core.ModelRequest{
		Messages: []core.Message{{Role: core.ROLE_USER, Parts: []core.Part{
			{Kind: core.PART_KIND_PLAIN_TEXT, Text: "what is this"},
			{Kind: core.PART_KIND_IMAGE, Image: pixels, ImageMIME: "image/png"},
		}}},
	})
	require.NoError(t, err)

	var sent minimax.RequestBody
	require.NoError(t, json.Unmarshal([]byte(*seenBody), &sent))
	require.Len(t, sent.Messages, 1)
	require.Len(t, sent.Messages[0].Content, 2, "text and image must both survive")

	block := sent.Messages[0].Content[1]
	assert.Equal(t, "image", block.Type)
	require.NotNil(t, block.Source)
	assert.Equal(t, "base64", block.Source.Type)
	assert.Equal(t, "image/png", block.Source.MediaType)
	assert.Equal(t, base64.StdEncoding.EncodeToString(pixels), block.Source.Data)
}

func TestImagePartDefaultsMIME(t *testing.T) {
	// An image part with no MIME must still ship; media_type is required by
	// the Anthropic-compat schema, so guess rather than send an empty string.
	srv, _, seenBody := newFakeMinimax(t)
	p, err := minimax.New(minimaxConfig(srv.URL, "sk-test"))
	require.NoError(t, err)

	_, err = p.Generate(context.Background(), core.ModelRequest{
		Messages: []core.Message{{Role: core.ROLE_USER, Parts: []core.Part{
			{Kind: core.PART_KIND_IMAGE, Image: []byte{0x01}},
		}}},
	})
	require.NoError(t, err)

	var sent minimax.RequestBody
	require.NoError(t, json.Unmarshal([]byte(*seenBody), &sent))
	require.Len(t, sent.Messages[0].Content, 1)
	require.NotNil(t, sent.Messages[0].Content[0].Source)
	assert.Equal(t, minimax.DEFAULT_IMAGE_MIME, sent.Messages[0].Content[0].Source.MediaType)
}

func TestEmptyImagePartOmitted(t *testing.T) {
	// A zero-length image is not a picture; sending an empty base64 source
	// would be rejected by the API and read as a transport bug.
	srv, _, seenBody := newFakeMinimax(t)
	p, err := minimax.New(minimaxConfig(srv.URL, "sk-test"))
	require.NoError(t, err)

	_, err = p.Generate(context.Background(), core.ModelRequest{
		Messages: []core.Message{{Role: core.ROLE_USER, Parts: []core.Part{
			{Kind: core.PART_KIND_PLAIN_TEXT, Text: "hi"},
			{Kind: core.PART_KIND_IMAGE},
		}}},
	})
	require.NoError(t, err)

	var sent minimax.RequestBody
	require.NoError(t, json.Unmarshal([]byte(*seenBody), &sent))
	require.Len(t, sent.Messages[0].Content, 1)
	assert.Equal(t, "text", sent.Messages[0].Content[0].Type)
}

func TestDefaultCatalog(t *testing.T) {
	assert.NotEmpty(t, minimax.DefaultCatalog())
}

func TestStreamAgainstFakeServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"inspect\"}}\n\n")
		_, _ = io.WriteString(w, "data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"signature_delta\",\"signature\":\"sig\"}}\n\n")
		_, _ = io.WriteString(w, "data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"hi\"}}\n\n")
		_, _ = io.WriteString(w, "data: {\"type\":\"message_stop\"}\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)

	p, err := minimax.New(minimaxConfig(srv.URL, "sk-test"))
	require.NoError(t, err)

	ch, err := p.Stream(context.Background(), core.ModelRequest{
		Messages: []core.Message{{Role: core.ROLE_USER, Parts: []core.Part{{Kind: core.PART_KIND_PLAIN_TEXT, Text: "hi"}}}},
	})
	require.NoError(t, err)

	var saw string
	var thinking string
	var signature string
	var done bool
	for c := range ch {
		if c.Done {
			done = true
			continue
		}
		switch c.Kind {
		case core.PART_KIND_REASONING:
			thinking += c.Text
			if c.Reasoning != nil {
				signature += c.Reasoning.Signature
			}
		case core.PART_KIND_PLAIN_TEXT:
			saw += c.Text
		}
	}
	assert.True(t, done)
	assert.True(t, strings.Contains(saw, "hi"))
	assert.Equal(t, "inspect", thinking)
	assert.Equal(t, "sig", signature)
}

func TestGenerateCountsCachedInput(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"hi"}],"usage":{"input_tokens":8,"output_tokens":3,"cache_read_input_tokens":128,"cache_creation_input_tokens":16}}`))
	}))
	t.Cleanup(srv.Close)
	p, err := minimax.New(minimaxConfig(srv.URL, "sk-test"))
	require.NoError(t, err)

	mr, err := p.Generate(context.Background(), core.ModelRequest{
		Messages: []core.Message{{Role: core.ROLE_USER, Parts: []core.Part{{Kind: core.PART_KIND_PLAIN_TEXT, Text: "hi"}}}},
	})
	require.NoError(t, err)
	assert.Equal(t, core.TokenUsage{
		InputTokens:          152,
		OutputTokens:         3,
		InputCacheReadTokens: 128,
		TotalTokens:          155,
	}, mr.Usage)
}
