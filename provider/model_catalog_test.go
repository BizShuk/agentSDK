package provider

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func specIDs(specs []ModelSpec) []string {
	ids := make([]string, 0, len(specs))
	for _, spec := range specs {
		ids = append(ids, spec.ID)
	}
	return ids
}

func TestOverlayLive(t *testing.T) {
	static := []ModelSpec{
		{ID: "chat-old", Capabilities: []Capability{CAPABILITY_CHAT}},
		{ID: "chat-kept", Capabilities: []Capability{CAPABILITY_CHAT}, Family: "kept"},
		{ID: "tts-meta"},
		{ID: "video-1", Capabilities: []Capability{CAPABILITY_VIDEO}},
		{ID: "image-1", Capabilities: []Capability{CAPABILITY_IMAGE}},
	}

	t.Run("live ids come first and omitted static ids stay", func(t *testing.T) {
		live := []ModelSpec{
			{ID: "chat-kept", Capabilities: []Capability{CAPABILITY_CHAT}, Family: "kept"},
			{ID: "chat-new"},
		}
		out := overlayLive(live, static, CAPABILITY_CHAT)
		assert.Equal(t, []string{"chat-kept", "chat-new", "chat-old", "video-1", "image-1"}, specIDs(out))
		assert.Equal(t, []Capability{CAPABILITY_CHAT}, out[1].Capabilities, "unknown live id inherits the surface")
	})

	t.Run("same capability from live does not drop the bundled model", func(t *testing.T) {
		live := []ModelSpec{{ID: "image-2", Capabilities: []Capability{CAPABILITY_IMAGE}}}
		out := overlayLive(live, static, CAPABILITY_CHAT)
		assert.Equal(t, []string{"image-2", "chat-old", "chat-kept", "video-1", "image-1"}, specIDs(out))
	})

	t.Run("known id without capabilities stays without", func(t *testing.T) {
		live := []ModelSpec{{ID: "tts-meta"}}
		out := overlayLive(live, static, CAPABILITY_CHAT)
		require.NotEmpty(t, out)
		assert.Empty(t, out[0].Capabilities)
	})

	t.Run("bare live id keeps the bundled spec", func(t *testing.T) {
		live := []ModelSpec{{ID: "video-1"}}
		out := overlayLive(live, static, CAPABILITY_CHAT)
		require.NotEmpty(t, out)
		assert.Equal(t, []Capability{CAPABILITY_VIDEO}, out[0].Capabilities)
	})
}

func TestEntryListModelsFallsBackToStatic(t *testing.T) {
	entry := Entry{
		Name:    "catalog-only-test",
		Catalog: func() []ModelSpec { return []ModelSpec{{ID: "bundled"}} },
	}
	catalog := entry.ListModels(context.Background(), Options{})
	assert.Equal(t, CATALOG_SOURCE_STATIC, catalog.Source)
	assert.NoError(t, catalog.LiveErr)
	assert.Equal(t, []string{"bundled"}, specIDs(catalog.Specs))
}
