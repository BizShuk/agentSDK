package skill

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const defMarkdown = `---
name: reviewer
description: Reviews diffs for bugs
provider: anthropic
model: claude-sonnet-5
tools: [Read, Grep]
---

You are a meticulous code reviewer.`

func TestParseDef(t *testing.T) {
	d := ParseDef("fallback", defMarkdown)
	assert.Equal(t, "reviewer", d.Name)
	assert.Equal(t, "Reviews diffs for bugs", d.Description)
	assert.Equal(t, "anthropic", d.Provider)
	assert.Equal(t, "claude-sonnet-5", d.Model)
	assert.Equal(t, []string{"Read", "Grep"}, d.Tools)
	assert.Equal(t, "You are a meticulous code reviewer.", d.Prompt)

	plain := ParseDef("explore", "just a prompt body")
	assert.Equal(t, "explore", plain.Name)
	assert.Equal(t, "just a prompt body", plain.Prompt)
}

func TestDiscoverDefs(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "reviewer.md"), []byte(defMarkdown), 0o640))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "explore.md"), []byte("go explore"), 0o640))

	defs, err := DiscoverDefs(dir)
	require.NoError(t, err)
	require.Len(t, defs, 2)
	assert.Equal(t, "explore", defs[0].Name, "sorted by name")
	assert.Equal(t, "reviewer", defs[1].Name)

	none, err := DiscoverDefs(filepath.Join(dir, "missing"))
	require.NoError(t, err)
	assert.Nil(t, none)
}
