package builtin

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/bizshuk/agentsdk/core"
	"github.com/bizshuk/agentsdk/skill"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCallSkill_Call(t *testing.T) {
	dir := t.TempDir()
	scripts := map[string]string{
		"echo":  "#!/bin/sh\nprintf 'got '; cat\n",
		"fails": "#!/bin/sh\necho broken >&2\nexit 3\n",
		"slow":  "#!/bin/sh\nsleep 5\n",
		"plain": "",
	}
	for name, script := range scripts {
		writeFile(t, filepath.Join(dir, name, "SKILL.md"), "body")
		if script != "" {
			require.NoError(t, os.WriteFile(filepath.Join(dir, name, skill.SCRIPT_NAME), []byte(script), 0o700))
		}
	}
	reg := skill.NewRegistry()
	require.NoError(t, reg.DiscoverSkills(dir))
	require.True(t, reg.HasScripts())
	caller := NewCallSkill(reg)
	assert.Equal(t, core.RISK_LEVEL_HIGH, caller.Spec().Risk)
	assert.Contains(t, caller.Spec().Description, "echo, fails, slow")

	tests := []struct {
		name, args string
		timeout    time.Duration
		ok         bool
		output     any
		errText    string
	}{
		{"input reaches stdin, not a shell", `{"name":"echo","input":"$(id); x"}`, time.Minute, true, "got $(id); x", ""},
		{"script failure keeps stderr", `{"name":"fails","input":""}`, time.Minute, false, nil, "exit status 3: broken"},
		{"timeout", `{"name":"slow","input":""}`, 50 * time.Millisecond, false, nil, "timed out after 50ms"},
		{"skill without script", `{"name":"plain","input":""}`, time.Minute, false, nil, "skill plain has no run.sh"},
		{"path as name", `{"name":"../echo","input":""}`, time.Minute, false, nil, "skill not found"},
		{"missing name", `{}`, time.Minute, false, nil, "requires name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			caller.timeout = tt.timeout
			res, err := caller.Call(context.Background(), json.RawMessage(tt.args))
			require.NoError(t, err)
			assert.Equal(t, tt.ok, res.OK, res.Error)
			assert.Equal(t, tt.output, res.Output)
			assert.Contains(t, res.Error, tt.errText)
		})
	}
}
