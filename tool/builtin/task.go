package builtin

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/bizshuk/agentsdk/core"
	"github.com/bizshuk/agentsdk/skill"
)

const (
	// NAME_TASK is the registry name of the delegation tool.
	NAME_TASK = "task"

	// DEFAULT_TASK_MAX_DEPTH allows one level of delegation and refuses
	// recursive spawn — the safe default every surveyed client uses.
	DEFAULT_TASK_MAX_DEPTH = 1
)

// TaskRunFunc executes one delegated task and returns the subagent's final
// text. Injected from the composition root.
type TaskRunFunc func(ctx context.Context, def skill.SubAgent, prompt string) (string, error)

// Task implements core.Tool ("task").
type Task struct {
	RunFn    TaskRunFunc
	MaxDepth int // <= 0 → DEFAULT_TASK_MAX_DEPTH

	defs map[string]skill.SubAgent
}

// NewTask builds a Task over the given definitions.
func NewTask(run TaskRunFunc, defs ...skill.SubAgent) *Task {
	m := make(map[string]skill.SubAgent, len(defs))
	for _, d := range defs {
		m[d.Name] = d
	}
	return &Task{RunFn: run, defs: m}
}

// Defs lists definitions sorted by name.
func (t *Task) Defs() []skill.SubAgent {
	out := make([]skill.SubAgent, 0, len(t.defs))
	for _, d := range t.defs {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Name implements core.Tool.
func (t *Task) Name() string { return NAME_TASK }

// Spec implements core.Tool — returns the full ToolSpec including Parameters.
func (t *Task) Spec() core.ToolSpec {
	var sb strings.Builder
	sb.WriteString("Delegate a self-contained task to a subagent. Available agents:\n")
	for _, d := range t.Defs() {
		fmt.Fprintf(&sb, "- %s: %s\n", d.Name, d.Description)
	}
	return core.ToolSpec{
		Name:        NAME_TASK,
		Description: strings.TrimSpace(sb.String()),
		Parameters: &core.JSONSchema{
			Type: "object",
			Properties: map[string]*core.JSONSchema{
				"agent":  {Type: "string"},
				"prompt": {Type: "string"},
			},
			Required: []string{"agent", "prompt"},
		},
		Risk: core.RISK_LEVEL_LOW,
	}
}

// taskArgs is the wire shape of one delegation call.
type taskArgs struct {
	Agent  string `json:"agent"`
	Prompt string `json:"prompt"`
}

// Call implements core.Tool. Expected failures are encoded into ToolResult so
// the model always sees why delegation was rejected.
func (t *Task) Call(ctx context.Context, raw json.RawMessage) (core.ToolResult, error) {
	fail := func(msg string) (core.ToolResult, error) {
		return core.ToolResult{Name: NAME_TASK, OK: false, Error: msg}, nil
	}
	var args taskArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return fail(fmt.Sprintf("bad task args: %v", err))
	}
	if args.Agent == "" || args.Prompt == "" {
		return fail("task requires both agent and prompt")
	}
	def, ok := t.defs[args.Agent]
	if !ok {
		return fail(fmt.Sprintf("unknown agent: %s", args.Agent))
	}
	maxDepth := t.MaxDepth
	if maxDepth <= 0 {
		maxDepth = DEFAULT_TASK_MAX_DEPTH
	}
	depth := TaskDepth(ctx)
	if depth >= maxDepth {
		return fail(fmt.Sprintf("subagent depth limit reached (%d)", maxDepth))
	}
	if t.RunFn == nil {
		return fail("no subagent runner wired")
	}
	out, err := t.RunFn(WithTaskDepth(ctx, depth+1), def, args.Prompt)
	if err != nil {
		return fail(fmt.Sprintf("subagent %s: %v", def.Name, err))
	}
	return core.ToolResult{Name: NAME_TASK, OK: true, Output: out}, nil
}

type depthKey struct{}

// TaskDepth reports the current delegation depth (0 = top-level agent).
func TaskDepth(ctx context.Context) int {
	if v, ok := ctx.Value(depthKey{}).(int); ok {
		return v
	}
	return 0
}

// WithTaskDepth returns a context carrying the given delegation depth.
func WithTaskDepth(ctx context.Context, depth int) context.Context {
	return context.WithValue(ctx, depthKey{}, depth)
}
