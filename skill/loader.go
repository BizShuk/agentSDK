package skill

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/bizshuk/agentsdk/core"
)

// LOAD_TOOL_NAME is the registry name of the skill-body loading tool.
const LOAD_TOOL_NAME = "load_skill"

// Loader implements core.Tool ("load_skill"): the second stage of
// progressive disclosure, returning the body of a skill the model picked
// from the SystemPrompt index.
type Loader struct {
	reg *Registry
}

// NewLoader builds a Loader over reg.
func NewLoader(reg *Registry) *Loader { return &Loader{reg: reg} }

// Name implements core.Tool.
func (l *Loader) Name() string { return LOAD_TOOL_NAME }

// Spec implements core.Tool.
func (l *Loader) Spec() core.ToolSpec {
	return core.ToolSpec{
		Name:        LOAD_TOOL_NAME,
		Description: "Load the full instructions of one skill from the Available skills list. Call this before following a skill.",
		Parameters: &core.JSONSchema{
			Type:       "object",
			Properties: map[string]*core.JSONSchema{"name": {Type: "string"}},
			Required:   []string{"name"},
		},
		Risk: core.RISK_LEVEL_LOW,
	}
}

type loadArgs struct {
	Name string `json:"name"`
}

// Call implements core.Tool. Expected failures are encoded into ToolResult
// so the model can correct the name.
func (l *Loader) Call(_ context.Context, raw json.RawMessage) (core.ToolResult, error) {
	fail := func(msg string) (core.ToolResult, error) {
		return core.ToolResult{Name: LOAD_TOOL_NAME, OK: false, Error: msg}, nil
	}
	var args loadArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return fail(fmt.Sprintf("bad load_skill args: %v", err))
	}
	if args.Name == "" {
		return fail("load_skill requires name")
	}
	body, err := l.reg.Body(args.Name)
	if err != nil {
		return fail(err.Error())
	}
	return core.ToolResult{Name: LOAD_TOOL_NAME, OK: true, Output: body}, nil
}
