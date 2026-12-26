package skill

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoaderCall(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "demo"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "demo", "SKILL.md"),
		[]byte("---\nname: demo\ndescription: d\n---\nfollow me\n"), 0o600))
	reg := NewRegistry()
	require.NoError(t, reg.DiscoverSkills(dir))

	tests := []struct {
		name, args string
		ok         bool
		output     any
		errText    string
	}{
		{"loads body without frontmatter", `{"name":"demo"}`, true, "follow me", ""},
		{"unknown skill", `{"name":"nope"}`, false, nil, "skill not found: nope"},
		{"missing name", `{}`, false, nil, "requires name"},
		{"malformed args", `[]`, false, nil, "bad load_skill args"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := NewLoader(reg).Call(context.Background(), json.RawMessage(tt.args))
			require.NoError(t, err)
			assert.Equal(t, tt.ok, res.OK)
			assert.Equal(t, tt.output, res.Output)
			assert.Contains(t, res.Error, tt.errText)
		})
	}
}
