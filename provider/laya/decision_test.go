package laya_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bizshuk/agentsdk/core"
	"github.com/bizshuk/agentsdk/provider"
	_ "github.com/bizshuk/agentsdk/provider/laya"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLayaDecideKeylessAutoRoutingAndFreeCost(t *testing.T) {
	var (
		gotPath string
		gotAuth string
		gotBody map[string]any
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		require.NoError(t, json.NewDecoder(r.Body).Decode(&gotBody))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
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
					"noul": 0.88,
					"answer_confidence": 0.88
				}
			},
			"usage": {"input_tokens": 25, "output_tokens": 0},
			"routing": {"model": "english", "reason": "Latin script"}
		}`))
	}))
	defer srv.Close()

	decider, err := provider.NewDecider("laya", provider.Options{
		BaseURL:   srv.URL,
		LookupEnv: func(string) string { return "" },
	})
	require.NoError(t, err)

	res, err := decider.Decide(context.Background(), provider.DecisionRequest{
		State: "I want a refund or I cancel",
		Questions: map[string]provider.Question{
			"department": {
				Type: provider.QUESTION_TYPE_CHOICE,
				Choices: map[string]string{
					"billing": "Refunds and billing",
					"other":   "Other",
				},
			},
			"churn_threat": {
				Type:         provider.QUESTION_TYPE_NOUL,
				Instructions: "Is the customer threatening to cancel?",
			},
		},
	})
	require.NoError(t, err)

	assert.Equal(t, "/v1/systemone", gotPath)
	assert.Empty(t, gotAuth)
	_, hasModel := gotBody["model"]
	assert.False(t, hasModel, "empty model leaves routing to laya server")

	assert.Equal(t, core.FreeCost(), res.Cost)
	assert.Equal(t, int64(25), res.Usage.InputTokens)
	assert.Equal(t, "billing", res.Answers["department"].Choice)
	assert.InDelta(t, 0.9958, res.Answers["department"].Confidence, 1e-9)
	assert.InDelta(t, 0.88, res.Answers["churn_threat"].Confidence, 1e-9)
}

func TestLayaDecideExplicitModelAndError(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, json.NewDecoder(r.Body).Decode(&gotBody))
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"detail":"invalid choice"}`))
	}))
	defer srv.Close()

	decider, err := provider.NewDecider("laya", provider.Options{
		Model:     "fin",
		BaseURL:   srv.URL,
		LookupEnv: func(string) string { return "" },
	})
	require.NoError(t, err)

	_, err = decider.Decide(context.Background(), provider.DecisionRequest{
		State: "test",
		Questions: map[string]provider.Question{
			"q": {Type: provider.QUESTION_TYPE_NOUL},
		},
	})
	require.Error(t, err)
	assert.Equal(t, "fin", gotBody["model"])

	var apiErr *provider.APIError
	require.ErrorAs(t, err, &apiErr)
	assert.Equal(t, 400, apiErr.StatusCode)
	assert.Equal(t, "invalid choice", apiErr.Message)
}
