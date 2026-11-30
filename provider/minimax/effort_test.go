package minimax_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/bizshuk/agentsdk/core"
	"github.com/bizshuk/agentsdk/provider"
	"github.com/bizshuk/agentsdk/provider/minimax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The vendor default is max, which spends most of max_tokens on thinking;
// an unset effort must therefore still go out on the wire as medium.
func TestEffortOnWire(t *testing.T) {
	cases := []struct {
		name   string
		effort provider.Effort
		want   string
	}{
		{"unset defaults to medium", "", "medium"},
		{"explicit high", provider.EFFORT_HIGH, "high"},
		{"explicit max", provider.EFFORT_MAX, "max"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, _, body := newFakeMinimax(t)
			cfg := minimaxConfig(srv.URL, "sk-test")
			cfg.Effort = tc.effort
			p, err := minimax.New(cfg)
			require.NoError(t, err)

			_, err = p.Generate(context.Background(), core.ModelRequest{
				Messages: []core.Message{{Role: core.ROLE_USER, Parts: []core.Part{{Kind: core.PART_KIND_PLAIN_TEXT, Text: "hi"}}}},
			})
			require.NoError(t, err)

			var wire struct {
				OutputConfig struct {
					Effort string `json:"effort"`
				} `json:"output_config"`
			}
			require.NoError(t, json.Unmarshal([]byte(*body), &wire))
			assert.Equal(t, tc.want, wire.OutputConfig.Effort)
		})
	}
}

func TestOptionsEffortRejectsUnknown(t *testing.T) {
	_, err := provider.New("minimax", provider.Options{APIKey: "sk-test", Effort: "bogus"})
	assert.ErrorContains(t, err, "unknown effort")
}
