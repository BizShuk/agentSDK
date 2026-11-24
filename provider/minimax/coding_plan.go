package minimax

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/bizshuk/agentsdk/provider"
)

const (
	codingPlanKeyPrefix       = "sk-cp-"
	codingPlanRemainsPath     = "/v1/api/openplatform/coding_plan/remains"
	defaultCodingPlanTimeout  = 30 * time.Second
	maxCodingPlanResponseSize = 1 << 20
)

// IsCodingPlanKey reports whether apiKey is a MiniMax subscription key
// (Coding Plan / M Plan, prefixed with "sk-cp-") rather than a Pay-as-you-go
// key ("sk-api-").
func IsCodingPlanKey(apiKey string) bool {
	return strings.HasPrefix(strings.TrimSpace(apiKey), codingPlanKeyPrefix)
}

// CodingPlanQuota is one model bucket returned by
// GET /v1/api/openplatform/coding_plan/remains (for example "general" or "video").
type CodingPlanQuota struct {
	ModelName                       string `json:"model_name"`
	StartTime                       int64  `json:"start_time"`
	EndTime                         int64  `json:"end_time"`
	RemainsTime                     int64  `json:"remains_time"`
	CurrentIntervalTotalCount       int    `json:"current_interval_total_count"`
	CurrentIntervalUsageCount       int    `json:"current_interval_usage_count"`
	CurrentIntervalRemainingPercent int    `json:"current_interval_remaining_percent"`
	CurrentIntervalStatus           int    `json:"current_interval_status"`
	WeeklyStartTime                 int64  `json:"weekly_start_time"`
	WeeklyEndTime                   int64  `json:"weekly_end_time"`
	WeeklyRemainsTime               int64  `json:"weekly_remains_time"`
	CurrentWeeklyTotalCount         int    `json:"current_weekly_total_count"`
	CurrentWeeklyUsageCount         int    `json:"current_weekly_usage_count"`
	CurrentWeeklyRemainingPercent   int    `json:"current_weekly_remaining_percent"`
	CurrentWeeklyStatus             int    `json:"current_weekly_status"`
}

// CodingPlanRemains queries the remaining interval and weekly quotas for a
// MiniMax subscription (sk-cp-) key.
func CodingPlanRemains(ctx context.Context, cfg provider.ResolvedConfig) ([]CodingPlanQuota, error) {
	if cfg.Auth.Token() == "" {
		return nil, fmt.Errorf("minimax coding plan remains: credential is required")
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultCodingPlanTimeout
	}
	client := restClient{
		baseURL: accountBaseURL(cfg.BaseURL),
		client:  &http.Client{Timeout: timeout},
	}
	raw, err := client.call(ctx, cfg.Auth, "coding plan remains", http.MethodGet, codingPlanRemainsPath, maxCodingPlanResponseSize)
	if err != nil {
		return nil, err
	}
	var response struct {
		ModelRemains []CodingPlanQuota `json:"model_remains"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return nil, fmt.Errorf("minimax coding plan remains: decode: %w", err)
	}
	return response.ModelRemains, nil
}
