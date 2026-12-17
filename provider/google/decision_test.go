package google_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bizshuk/agentsdk/core"
	"github.com/bizshuk/agentsdk/provider"
	"github.com/bizshuk/agentsdk/provider/google"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGoogleDecideRoundTripAndWireShape(t *testing.T) {
	var (
		gotPath   string
		gotAPIKey string
		gotBody   map[string]any
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAPIKey = r.Header.Get("x-goog-api-key")
		require.NoError(t, json.NewDecoder(r.Body).Decode(&gotBody))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"answers": {
				"is_damaged": {
					"type": "noul",
					"noul": 0.96,
					"confidence": 0.90
				},
				"severity": {
					"type": "score",
					"score": 1.8,
					"confidence": 0.67,
					"probabilities": {"0": 0.02, "1": 0.16, "2": 0.82},
					"legend": {"0": "low", "1": "medium", "2": "high"}
				}
			},
			"usage": {
				"total_input_tokens": 152,
				"total_output_tokens": 0,
				"total_tokens": 152
			}
		}`))
	}))
	defer srv.Close()

	decider, err := provider.NewDecider("google", provider.Options{
		APIKey:  "test-google-key",
		BaseURL: srv.URL + "/v1beta",
	})
	require.NoError(t, err)

	res, err := decider.Decide(context.Background(), provider.DecisionRequest{
		State: "The mug arrived cracked",
		Questions: map[string]provider.Question{
			"is_damaged": {
				Type:         provider.QUESTION_TYPE_NOUL,
				Instructions: "Did the item arrive damaged?",
				True:         "Product arrived broken or cracked",
				False:        "Product is intact",
			},
			"severity": {
				Type:   provider.QUESTION_TYPE_SCORE,
				Levels: []string{"low", "medium", "high"},
			},
		},
	})
	require.NoError(t, err)

	assert.Equal(t, "/v1beta/decisions", gotPath)
	assert.Equal(t, "test-google-key", gotAPIKey)
	assert.Equal(t, "gemini-decision-2", gotBody["model"])
	assert.Equal(t, "The mug arrived cracked", gotBody["input"])

	questions := gotBody["questions"].(map[string]any)
	noulQ := questions["is_damaged"].(map[string]any)
	assert.Equal(t, map[string]any{
		"true_description":  "Product arrived broken or cracked",
		"false_description": "Product is intact",
	}, noulQ["criteria"])

	assert.Equal(t, "gemini-decision-2", res.Model)
	assert.Equal(t, int64(152), res.Usage.InputTokens)
	assert.Equal(t, core.COST_STATUS_UNPRICED, res.Cost.Status)
	assert.InDelta(t, 0.96, res.Answers["is_damaged"].Noul, 1e-9)
	assert.InDelta(t, 0.96, res.Answers["is_damaged"].Confidence, 1e-9)
	assert.InDelta(t, 0.82, res.Answers["severity"].Confidence, 1e-9)
}

func TestGoogleDecideMultimodalInputBlocks(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, json.NewDecoder(r.Body).Decode(&gotBody))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"answers": {"has_crack": {"type": "noul", "noul": 0.91}},
			"usage": {"total_input_tokens": 300}
		}`))
	}))
	defer srv.Close()

	decider, err := google.NewDecider(provider.ResolvedConfig{
		BaseURL: srv.URL + "/v1beta",
		Auth:    core.Auth{APIKey: "k"},
	})
	require.NoError(t, err)

	_, err = decider.Decide(context.Background(), provider.DecisionRequest{
		State: "Check this photo",
		Media: []provider.DecisionMedia{
			{Data: []byte("imgbytes"), MIMEType: "image/png"},
			{Kind: "document", URI: "https://example.test/receipt.pdf", MIMEType: "application/pdf"},
		},
		Questions: map[string]provider.Question{
			"has_crack": {Type: provider.QUESTION_TYPE_NOUL, Instructions: "Is there a crack?"},
		},
	})
	require.NoError(t, err)

	blocks, ok := gotBody["input"].([]any)
	require.True(t, ok)
	require.Len(t, blocks, 3)
	assert.Equal(t, map[string]any{"type": "text", "text": "Check this photo"}, blocks[0])
	assert.Equal(t, "image", blocks[1].(map[string]any)["type"])
	assert.Equal(t, "image/png", blocks[1].(map[string]any)["mime_type"])
	assert.NotEmpty(t, blocks[1].(map[string]any)["data"])
	assert.Equal(t, "document", blocks[2].(map[string]any)["type"])
	assert.Equal(t, "https://example.test/receipt.pdf", blocks[2].(map[string]any)["uri"])
}

func TestGoogleDecidePromptFeedbackBlockReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"prompt_feedback": {
				"block_reason": "SAFETY",
				"block_reason_message": "blocked by policy"
			}
		}`))
	}))
	defer srv.Close()

	decider, err := google.NewDecider(provider.ResolvedConfig{
		BaseURL: srv.URL + "/v1beta",
		Auth:    core.Auth{APIKey: "k"},
	})
	require.NoError(t, err)

	_, err = decider.Decide(context.Background(), provider.DecisionRequest{
		State: "unsafe content",
		Questions: map[string]provider.Question{
			"ok": {Type: provider.QUESTION_TYPE_NOUL},
		},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "SAFETY")
	assert.Contains(t, err.Error(), "blocked by policy")
}

func TestRegistryNewDeciderUsesDecisionBaseURLEnv(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"answers":{"ok":{"type":"noul","noul":0.8}}}`))
	}))
	defer srv.Close()

	decider, err := provider.NewDecider("google", provider.Options{
		LookupEnv: func(k string) string {
			switch k {
			case google.APIKeyEnvVar:
				return "k"
			case google.DecisionBaseURLEnvVar:
				return srv.URL + "/v1beta"
			default:
				return ""
			}
		},
	})
	require.NoError(t, err)
	res, err := decider.Decide(context.Background(), provider.DecisionRequest{
		State: "ping",
		Questions: map[string]provider.Question{
			"ok": {Type: provider.QUESTION_TYPE_NOUL},
		},
	})
	require.NoError(t, err)
	assert.InDelta(t, 0.8, res.Answers["ok"].Confidence, 1e-9)
}
