package minimax_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bizshuk/agentsdk/core"
	"github.com/bizshuk/agentsdk/provider"
	"github.com/bizshuk/agentsdk/provider/minimax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsCodingPlanKey(t *testing.T) {
	assert.True(t, minimax.IsCodingPlanKey("sk-cp-abc123"))
	assert.True(t, minimax.IsCodingPlanKey("  sk-cp-abc123  "))
	assert.False(t, minimax.IsCodingPlanKey("sk-api-abc123"))
	assert.False(t, minimax.IsCodingPlanKey(""))
}

func TestCodingPlanRemains(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Equal(t, "/v1/api/openplatform/coding_plan/remains", r.URL.Path)
		assert.Equal(t, "Bearer sk-cp-test", r.Header.Get("Authorization"))
		_, _ = w.Write([]byte(`{"model_remains":[{"model_name":"general","current_interval_remaining_percent":89,"current_weekly_remaining_percent":92},{"model_name":"video","current_interval_total_count":3,"current_interval_usage_count":2,"current_weekly_total_count":21,"current_weekly_usage_count":20}],"base_resp":{"status_code":0,"status_msg":"success"}}`))
	}))
	t.Cleanup(server.Close)

	quotas, err := minimax.CodingPlanRemains(context.Background(), provider.ResolvedConfig{
		BaseURL: server.URL + "/anthropic",
		Auth:    core.Auth{Bearer: "sk-cp-test"},
	})
	require.NoError(t, err)
	require.Len(t, quotas, 2)
	assert.Equal(t, "general", quotas[0].ModelName)
	assert.Equal(t, 89, quotas[0].CurrentIntervalRemainingPercent)
	assert.Equal(t, "video", quotas[1].ModelName)
	assert.Equal(t, 3, quotas[1].CurrentIntervalTotalCount)
	assert.Equal(t, 2, quotas[1].CurrentIntervalUsageCount)
	assert.Equal(t, 21, quotas[1].CurrentWeeklyTotalCount)
}

func TestCodingPlanRemainsRequiresCredential(t *testing.T) {
	_, err := minimax.CodingPlanRemains(context.Background(), provider.ResolvedConfig{BaseURL: "http://127.0.0.1:1"})
	assert.ErrorContains(t, err, "credential is required")
}
