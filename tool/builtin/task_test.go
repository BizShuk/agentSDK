package builtin

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/bizshuk/agentsdk/skill"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var reviewerDef = skill.SubAgent{Name: "reviewer", Description: "Reviews diffs for bugs"}

func TestTask_Call(t *testing.T) {
	var gotDepth int
	var gotDef skill.SubAgent
	task := NewTask(func(ctx context.Context, def skill.SubAgent, prompt string) (string, error) {
		gotDepth = TaskDepth(ctx)
		gotDef = def
		return "sub result: " + prompt, nil
	}, reviewerDef)

	args, _ := json.Marshal(map[string]string{"agent": "reviewer", "prompt": "check auth"})
	res, err := task.Call(context.Background(), args)
	require.NoError(t, err)
	assert.True(t, res.OK)
	assert.Equal(t, "sub result: check auth", res.Output)
	assert.Equal(t, 1, gotDepth, "child runs at depth 1")
	assert.Equal(t, "reviewer", gotDef.Name)
}

func TestTask_FailuresEncodedInResult(t *testing.T) {
	task := NewTask(func(_ context.Context, _ skill.SubAgent, _ string) (string, error) {
		return "", errors.New("boom")
	}, reviewerDef)

	tests := []struct {
		name    string
		ctx     context.Context
		args    string
		wantErr string
	}{
		{"unknown agent", context.Background(), `{"agent":"ghost","prompt":"x"}`, "unknown agent"},
		{"missing fields", context.Background(), `{"agent":"reviewer"}`, "requires both"},
		{"bad json", context.Background(), `{`, "bad task args"},
		{"depth limit", WithTaskDepth(context.Background(), 1), `{"agent":"reviewer","prompt":"x"}`, "depth limit"},
		{"runner error", context.Background(), `{"agent":"reviewer","prompt":"x"}`, "boom"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := task.Call(tt.ctx, json.RawMessage(tt.args))
			require.NoError(t, err, "failures must be encoded in the result, not the error")
			assert.False(t, res.OK)
			assert.Contains(t, res.Error, tt.wantErr)
		})
	}
}

func TestTask_SchemaAndDescription(t *testing.T) {
	task := NewTask(nil, reviewerDef)
	spec := task.Spec()
	assert.Equal(t, NAME_TASK, spec.Name)
	assert.Contains(t, spec.Description, "reviewer: Reviews diffs for bugs")
}
