package typesafe_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bizshuk/agentsdk/core"
	"github.com/bizshuk/agentsdk/provider"
	_ "github.com/bizshuk/agentsdk/provider/typesafe"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTypeSafeRequiresCredential(t *testing.T) {
	_, err := provider.NewDecider("typesafe", provider.Options{
		LookupEnv: func(string) string { return "" },
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "credential")
}

func TestTypeSafeDecideRoundTrip(t *testing.T) {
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
			"model": "jev-latest",
			"answers": {
				"is_repeat": {"type": "noul", "noul": 0.91}
			},
			"usage": {"input_tokens": 33, "output_tokens": 0}
		}`))
	}))
	defer srv.Close()

	decider, err := provider.NewDecider("typesafe", provider.Options{
		APIKey:  "ts-secret",
		BaseURL: srv.URL,
	})
	require.NoError(t, err)

	res, err := decider.Decide(context.Background(), provider.DecisionRequest{
		State: "I asked three times",
		Questions: map[string]provider.Question{
			"is_repeat": {
				Type:         provider.QUESTION_TYPE_NOUL,
				Instructions: "Repeat contact?",
				True:         "Prior contact mentioned",
				False:        "First contact",
			},
		},
	})
	require.NoError(t, err)

	assert.Equal(t, "/v1/systemone", gotPath)
	assert.Equal(t, "Bearer ts-secret", gotAuth)
	assert.Equal(t, "jev-latest", gotBody["model"])
	assert.Equal(t, "jev-latest", res.Model)
	assert.Equal(t, int64(33), res.Usage.InputTokens)
	assert.Equal(t, core.COST_STATUS_UNPRICED, res.Cost.Status)
	assert.InDelta(t, 0.91, res.Answers["is_repeat"].Confidence, 1e-9)
}
