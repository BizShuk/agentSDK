package provider_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bizshuk/agentsdk/core"
	"github.com/bizshuk/agentsdk/provider"
	_ "github.com/bizshuk/agentsdk/provider/all"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// captureOptions returns the generation controls one adapter puts on the
// wire. The server answers 400 after recording the body: only the request
// matters here.
func captureOptions(t *testing.T, name, model string, base, call core.ModelOptions, stream bool) map[string]any {
	t.Helper()
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var got map[string]any
		_ = json.Unmarshal(raw, &got)
		if got["model"] != nil {
			body = got
		}
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()
	t.Setenv("ANTIGRAVITY_PROJECT_ID", "test")
	adapter, err := provider.New(name, provider.Options{
		Model: model, APIKey: "test", BaseURL: srv.URL, ModelOptions: base,
	})
	require.NoError(t, err)
	req := core.ModelRequest{
		Messages: []core.Message{{Role: core.ROLE_USER, Parts: []core.Part{{Kind: core.PART_KIND_PLAIN_TEXT, Text: "hi"}}}},
		Options:  call,
	}
	if stream {
		if ch, err := adapter.Stream(context.Background(), req); err == nil {
			for range ch {
			}
		}
	} else {
		_, _ = adapter.Generate(context.Background(), req)
	}
	require.NotNil(t, body, "no model request reached the server")
	if inner, ok := body["request"].(map[string]any); ok { // Cloud Code envelope
		body, _ = inner["generationConfig"].(map[string]any)
	}
	out := map[string]any{}
	for _, key := range []string{
		"max_tokens", "temperature", "top_p", "stop", "stop_sequences", "reasoning_effort",
		"reasoning", "output_config", "thinking", "maxOutputTokens", "topP", "stopSequences",
	} {
		if v, ok := body[key]; ok {
			out[key] = v
		}
	}
	return out
}

func TestModelOptionsOnWire(t *testing.T) {
	temperature, topP, thinking := 0.0, 0.5, false
	all := core.ModelOptions{
		MaxTokens: 99, Temperature: &temperature, TopP: &topP,
		StopSequences: []string{"END"}, Thinking: &thinking, Effort: core.EFFORT_MAX,
	}
	type m = map[string]any
	stop := []any{"END"}
	cases := []struct {
		provider, model string
		unset, given    m
	}{
		{"minimax", "MiniMax-M3", m{"max_tokens": 8096.0, "output_config": m{"effort": "low"}, "thinking": m{"type": "disabled"}},
			m{"max_tokens": 99.0, "output_config": m{"effort": "max"}, "thinking": m{"type": "disabled"}}},
		{"minimax", "MiniMax-M3.1-Flash", m{"max_tokens": 8096.0, "output_config": m{"effort": "low"}},
			m{"max_tokens": 99.0, "output_config": m{"effort": "max"}}},
		{"anthropic", "claude-opus-5-5", m{"max_tokens": 4096.0},
			m{"max_tokens": 99.0, "stop_sequences": stop, "output_config": m{"effort": "max"}}},
		{"anthropic", "claude-haiku-4-5", m{"max_tokens": 4096.0},
			m{"max_tokens": 99.0, "stop_sequences": stop, "temperature": 0.0, "top_p": 0.5}},
		{"codex", "gpt-5.5", m{}, m{"reasoning": m{"effort": "max"}}},
		{"google", "gemini-3.6-flash", m{},
			m{"max_tokens": 99.0, "temperature": 0.0, "top_p": 0.5, "stop": stop, "reasoning_effort": "high"}},
		{"grok", "grok-4.7", m{},
			m{"max_tokens": 99.0, "temperature": 0.0, "top_p": 0.5, "reasoning_effort": "xhigh"}},
		{"ollama", "gemma4:e2b", m{},
			m{"max_tokens": 99.0, "temperature": 0.0, "top_p": 0.5, "stop": stop, "reasoning_effort": "max"}},
		{"antigravity", "gemini-2.5-flash", m{},
			m{"maxOutputTokens": 99.0, "temperature": 0.0, "topP": 0.5, "stopSequences": stop}},
	}
	for _, tc := range cases {
		for _, stream := range []bool{false, true} {
			t.Run(tc.provider+"/"+tc.model, func(t *testing.T) {
				none := core.ModelOptions{}
				assert.Equal(t, tc.unset, captureOptions(t, tc.provider, tc.model, none, none, stream), "unset")
				assert.Equal(t, tc.given, captureOptions(t, tc.provider, tc.model, all, none, stream), "construction")
				assert.Equal(t, tc.given, captureOptions(t, tc.provider, tc.model, core.ModelOptions{MaxTokens: 1}, all, stream), "per call wins")
			})
		}
	}
}

func TestMiniMaxDefaultModel(t *testing.T) {
	var got struct {
		Model string `json:"model"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()
	adapter, err := provider.New("minimax", provider.Options{APIKey: "test", BaseURL: srv.URL})
	require.NoError(t, err)
	_, _ = adapter.Generate(context.Background(), core.ModelRequest{
		Messages: []core.Message{{Role: core.ROLE_USER, Parts: []core.Part{{Kind: core.PART_KIND_PLAIN_TEXT, Text: "hi"}}}},
	})
	assert.Equal(t, "MiniMax-M3.1-Flash", got.Model)
}

func TestModelOptionsRejectUnknownEffort(t *testing.T) {
	_, err := provider.New("minimax", provider.Options{
		APIKey: "test", ModelOptions: core.ModelOptions{Effort: "bogus"},
	})
	assert.ErrorContains(t, err, "unknown effort")
}
