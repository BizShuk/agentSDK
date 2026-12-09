package provider

import (
	"context"
	"testing"

	"github.com/bizshuk/agentsdk/core"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type usageCollector struct{ got []UsageRecord }

func (c *usageCollector) RecordUsage(_ context.Context, r UsageRecord) { c.got = append(c.got, r) }

func TestAccountingReportsUsageWithContextLabels(t *testing.T) {
	c := &usageCollector{}
	SetUsageRecorder(c)
	t.Cleanup(func() { SetUsageRecorder(nil) })

	wrapped := withAccounting("meta", "muse", accountingAdapterStub{
		result: core.ModelResult{Usage: core.TokenUsage{InputTokens: 2, OutputTokens: 3}},
		chunks: []core.ModelChunk{{Done: true, Usage: core.TokenUsage{InputTokens: 4, OutputTokens: 1}}},
	}, accountingSnapshot())

	ctx := WithUsageTags(WithOperation(context.Background(), "observe"), map[string]string{"prompt_version": "v6"})
	_, err := wrapped.Generate(ctx, core.ModelRequest{})
	require.NoError(t, err)
	stream, err := wrapped.Stream(context.Background(), core.ModelRequest{})
	require.NoError(t, err)
	for range stream {
	}

	require.Len(t, c.got, 2)
	first := c.got[0]
	assert.Equal(t, "meta", first.Provider)
	assert.Equal(t, "muse", first.Model)
	assert.Equal(t, "observe", first.Operation)
	assert.Equal(t, map[string]string{"prompt_version": "v6"}, first.Tags)
	assert.Equal(t, core.TokenUsage{InputTokens: 2, OutputTokens: 3}, first.Usage)
	assert.Equal(t, "0.0080000000", first.Cost.AmountUSD)
	assert.Equal(t, DEFAULT_OPERATION, c.got[1].Operation)
}

func TestNoRecorderIsNoop(t *testing.T) {
	SetUsageRecorder(nil)
	wrapped := withAccounting("meta", "muse", accountingAdapterStub{result: core.ModelResult{
		Usage: core.TokenUsage{InputTokens: 1},
	}}, accountingSnapshot())
	_, err := wrapped.Generate(context.Background(), core.ModelRequest{})
	require.NoError(t, err)
}
