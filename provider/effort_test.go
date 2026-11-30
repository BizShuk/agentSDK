package provider_test

import (
	"testing"

	"github.com/bizshuk/agentsdk/provider"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseEffort(t *testing.T) {
	for _, in := range []string{"low", "medium", "high", "xhigh", "max"} {
		got, err := provider.ParseEffort(in)
		require.NoError(t, err)
		assert.Equal(t, provider.Effort(in), got)
	}
	got, err := provider.ParseEffort(" HIGH ")
	require.NoError(t, err)
	assert.Equal(t, provider.EFFORT_HIGH, got)

	got, err = provider.ParseEffort("")
	require.NoError(t, err)
	assert.Equal(t, provider.EFFORT_MEDIUM, got, "empty must resolve to the SDK default")

	_, err = provider.ParseEffort("none")
	assert.Error(t, err)
}
