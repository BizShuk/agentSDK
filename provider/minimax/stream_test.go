package minimax_test

import (
	"context"
	"strings"
	"testing"

	"github.com/bizshuk/agentsdk/core"
	"github.com/bizshuk/agentsdk/provider/minimax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseStreamCarriesTerminalUsage(t *testing.T) {
	raw := strings.Join([]string{
		`data: {"type":"message_start","message":{"usage":{"input_tokens":8}}}`,
		``,
		`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}`,
		``,
		`data: {"type":"message_stop"}`,
		``,
	}, "\n") + "\n"

	chunks := minimax.ParseStream(context.Background(), strings.NewReader(raw))
	var got []core.ModelChunk
	for chunk := range chunks {
		got = append(got, chunk)
	}

	require.Len(t, got, 1)
	assert.True(t, got[0].Done)
	assert.Equal(t, core.TokenUsage{
		InputTokens:  8,
		OutputTokens: 3,
		TotalTokens:  11,
	}, got[0].Usage)
}

// Upstream input_tokens excludes cached tokens, while core.TokenUsage counts
// them in InputTokens.
func TestParseStreamCountsCachedInput(t *testing.T) {
	tests := []struct {
		name  string
		start string
		delta string
	}{
		{
			name:  "reported at start",
			start: `{"input_tokens":8,"cache_read_input_tokens":128,"cache_creation_input_tokens":16}`,
			delta: `{"output_tokens":3}`,
		},
		{
			name:  "reported in delta",
			start: `{"input_tokens":0}`,
			delta: `{"input_tokens":8,"cache_read_input_tokens":128,"cache_creation_input_tokens":16,"output_tokens":3}`,
		},
		{
			name:  "delta repeats input without cache",
			start: `{"input_tokens":8,"cache_read_input_tokens":128,"cache_creation_input_tokens":16}`,
			delta: `{"input_tokens":8,"output_tokens":3}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw := `data: {"type":"message_start","message":{"usage":` + tt.start + "}}\n\n" +
				`data: {"type":"message_delta","usage":` + tt.delta + "}\n\n"

			var last core.ModelChunk
			for chunk := range minimax.ParseStream(context.Background(), strings.NewReader(raw)) {
				last = chunk
			}

			assert.True(t, last.Done)
			assert.Equal(t, core.TokenUsage{
				InputTokens:          152,
				OutputTokens:         3,
				InputCacheReadTokens: 128,
				TotalTokens:          155,
			}, last.Usage)
		})
	}
}
