package systemone_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/bizshuk/agentsdk/provider"
	"github.com/bizshuk/agentsdk/provider/protocol/systemone"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEncodeRequest(t *testing.T) {
	t.Parallel()

	t.Run("encodes state, default model, and all question types", func(t *testing.T) {
		raw, err := systemone.EncodeRequest(provider.DecisionRequest{
			State: "I want a refund or I cancel",
			Questions: map[string]provider.Question{
				"department": {
					Type:         provider.QUESTION_TYPE_CHOICE,
					Instructions: "Which department?",
					Choices: map[string]string{
						"billing": "Refunds and charges",
						"other":   "Anything else",
					},
				},
				"severity": {
					Type:         provider.QUESTION_TYPE_SCORE,
					Instructions: "How urgent?",
					Levels:       []string{"low", "medium", "high"},
				},
				"churn_threat": {
					Type:         provider.QUESTION_TYPE_NOUL,
					Instructions: "Threatening to cancel?",
					True:         "Mentions cancellation",
					False:        "No cancellation threat",
				},
			},
		}, "jev-latest")
		require.NoError(t, err)

		var got map[string]any
		require.NoError(t, json.Unmarshal(raw, &got))
		assert.Equal(t, "jev-latest", got["model"])
		assert.Equal(t, "I want a refund or I cancel", got["state"])

		questions := got["questions"].(map[string]any)
		noul := questions["churn_threat"].(map[string]any)
		assert.Equal(t, "noul", noul["type"])
		assert.Equal(t, map[string]any{
			"true":  "Mentions cancellation",
			"false": "No cancellation threat",
		}, noul["criteria"])
	})

	t.Run("omits model when empty for laya auto-routing", func(t *testing.T) {
		raw, err := systemone.EncodeRequest(provider.DecisionRequest{
			State: "hello",
			Questions: map[string]provider.Question{
				"ok": {Type: provider.QUESTION_TYPE_NOUL, Instructions: "ok?"},
			},
		}, "")
		require.NoError(t, err)

		var got map[string]any
		require.NoError(t, json.Unmarshal(raw, &got))
		_, hasModel := got["model"]
		assert.False(t, hasModel)
	})

	t.Run("rejects media input", func(t *testing.T) {
		_, err := systemone.EncodeRequest(provider.DecisionRequest{
			State: "hello",
			Media: []provider.DecisionMedia{{Kind: "image", Data: []byte("png"), MIMEType: "image/png"}},
			Questions: map[string]provider.Question{
				"ok": {Type: provider.QUESTION_TYPE_NOUL, Instructions: "ok?"},
			},
		}, "jev-latest")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "media input is not supported")
	})
}

func TestDecodeResponseGoldenJevAndLayaMatch(t *testing.T) {
	t.Parallel()

	// Jev returns noul without confidence, plus choice and score.
	jevJSON := []byte(`{
		"model": "jev-latest",
		"answers": {
			"department": {
				"type": "choice",
				"choice": "billing",
				"probabilities": {"billing": 0.9958, "other": 0.0042},
				"confidence": 0.97
			},
			"churn_threat": {
				"type": "noul",
				"noul": 0.0611
			},
			"severity": {
				"type": "score",
				"score": 1.8,
				"probabilities": {"0": 0.02, "1": 0.16, "2": 0.82},
				"legend": {"0": "low", "1": "medium", "2": "high"},
				"confidence": 0.67
			}
		},
		"usage": {"input_tokens": 100, "output_tokens": 0}
	}`)

	// Laya adds answer_confidence and routing.
	layaJSON := []byte(`{
		"model": "jev-latest",
		"answers": {
			"department": {
				"type": "choice",
				"choice": "billing",
				"probabilities": {"billing": 0.9958, "other": 0.0042},
				"confidence": 0.97,
				"answer_confidence": 0.9958
			},
			"churn_threat": {
				"type": "noul",
				"noul": 0.0611,
				"answer_confidence": 0.9389
			},
			"severity": {
				"type": "score",
				"score": 1.8,
				"probabilities": {"0": 0.02, "1": 0.16, "2": 0.82},
				"legend": {"0": "low", "1": "medium", "2": "high"},
				"confidence": 0.67,
				"answer_confidence": 0.82
			}
		},
		"usage": {"input_tokens": 100, "output_tokens": 0},
		"routing": {"model": "english", "reason": "Latin script"}
	}`)

	jevRes, err := systemone.DecodeResponse(jevJSON)
	require.NoError(t, err)
	layaRes, err := systemone.DecodeResponse(layaJSON)
	require.NoError(t, err)

	assert.Equal(t, jevRes, layaRes)
	assert.Equal(t, "jev-latest", jevRes.Model)
	assert.Equal(t, int64(100), jevRes.Usage.InputTokens)

	assert.InDelta(t, 0.9958, jevRes.Answers["department"].Confidence, 1e-9)
	assert.InDelta(t, 0.9389, jevRes.Answers["churn_threat"].Confidence, 1e-9)
	assert.InDelta(t, 0.0611, jevRes.Answers["churn_threat"].Probabilities["true"], 1e-9)
	assert.InDelta(t, 0.9389, jevRes.Answers["churn_threat"].Probabilities["false"], 1e-9)
	assert.InDelta(t, 0.82, jevRes.Answers["severity"].Confidence, 1e-9)
	assert.Equal(t, map[string]string{"0": "low", "1": "medium", "2": "high"}, jevRes.Answers["severity"].Legend)
}

func TestDecodeAPIErrorBoundsAndAvoidsPromptEcho(t *testing.T) {
	t.Parallel()

	t.Run("400 string detail", func(t *testing.T) {
		longMsg := strings.Repeat("x", 600)
		raw, _ := json.Marshal(map[string]string{"detail": longMsg})
		err := systemone.DecodeAPIError("typesafe", "decide", 400, "req-1", raw)
		var apiErr *provider.APIError
		require.ErrorAs(t, err, &apiErr)
		assert.Equal(t, 400, apiErr.StatusCode)
		assert.Equal(t, "req-1", apiErr.RequestID)
		assert.Len(t, []rune(apiErr.Message), systemone.MAX_ERROR_MESSAGE_RUNES)
	})

	t.Run("422 detail array strips prompt input", func(t *testing.T) {
		raw := []byte(`{
			"detail": [{
				"type": "value_error",
				"loc": ["body", "questions", "q1"],
				"msg": "at least 2 choices required",
				"input": "SECRET_USER_PROMPT_SHOULD_NOT_ECHO"
			}]
		}`)
		err := systemone.DecodeAPIError("laya", "decide", 422, "", raw)
		var apiErr *provider.APIError
		require.ErrorAs(t, err, &apiErr)
		assert.Equal(t, 422, apiErr.StatusCode)
		assert.Contains(t, apiErr.Message, "body.questions.q1: at least 2 choices required")
		assert.NotContains(t, apiErr.Message, "SECRET_USER_PROMPT_SHOULD_NOT_ECHO")
		assert.NotContains(t, string(apiErr.Details), "SECRET_USER_PROMPT_SHOULD_NOT_ECHO")
	})
}
