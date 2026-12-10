package usagemetric

import (
	"context"
	"testing"

	"github.com/bizshuk/agentsdk/core"
	"github.com/bizshuk/agentsdk/provider"
	gosdkmetric "github.com/bizshuk/gosdk/v2/metric"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type chanSender chan gosdkmetric.LLMTokenUsage

func (c chanSender) SendLLMTokenUsage(_ context.Context, u gosdkmetric.LLMTokenUsage) error {
	c <- u
	return nil
}

func (c chanSender) SendMultiContext(_ context.Context, _ []gosdkmetric.Metric) error {
	return nil
}

func TestConvertSubtractsCacheReadAndParsesCost(t *testing.T) {
	got := Convert("vidnote", provider.UsageRecord{
		Provider: "anthropic", Model: "claude-sonnet-5-5", Operation: "observe",
		Usage: core.TokenUsage{InputTokens: 100, OutputTokens: 20, InputCacheReadTokens: 30},
		Cost:  core.Cost{AmountUSD: "0.0125000000", Status: core.COST_STATUS_ESTIMATED},
	})
	assert.Equal(t, int64(70), got.InputTokens)
	assert.Equal(t, int64(30), got.CacheReadTokens)
	assert.Equal(t, int64(20), got.OutputTokens)
	assert.InDelta(t, 0.0125, got.CostUSD, 1e-12)
}

func TestConvertUnpricedSendsNoCost(t *testing.T) {
	got := Convert("x", provider.UsageRecord{Cost: core.Cost{AmountUSD: "0.0000000000", Status: core.COST_STATUS_UNPRICED}})
	assert.Zero(t, got.CostUSD)
}

func TestRecordUsagePushes(t *testing.T) {
	ch := make(chanSender, 1)
	r := &Recorder{Service: "stts", Sender: ch}
	r.RecordUsage(context.Background(), provider.UsageRecord{Provider: "minimax", Model: "m", Operation: "chat",
		Usage: core.TokenUsage{InputTokens: 5, OutputTokens: 1}})
	got := <-ch
	require.Equal(t, "stts", got.Service)
	assert.Equal(t, int64(5), got.InputTokens)
}
