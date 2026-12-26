package builtin

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/bizshuk/agentsdk/core"
	"github.com/bizshuk/agentsdk/skill"
)

// NAME_LOAD_SKILL is the registry name of the skill-body loading tool.
const NAME_LOAD_SKILL = "load_skill"

// LoadSkill implements core.Tool ("load_skill"): the second stage of
// progressive disclosure, returning the body of a skill the model picked
// from the SystemPrompt index.
type LoadSkill struct {
	reg *skill.Registry
}

// NewLoadSkill builds a LoadSkill over reg.
func NewLoadSkill(reg *skill.Registry) *LoadSkill { return &LoadSkill{reg: reg} }

// Name implements core.Tool.
func (l *LoadSkill) Name() string { return NAME_LOAD_SKILL }

// Spec implements core.Tool.
func (l *LoadSkill) Spec() core.ToolSpec {
	return core.ToolSpec{
		Name:        NAME_LOAD_SKILL,
		Description: "Load the full instructions of one skill from the Available skills list. Call this before following a skill.",
		Parameters: &core.JSONSchema{
			Type:       "object",
			Properties: map[string]*core.JSONSchema{"name": {Type: "string"}},
			Required:   []string{"name"},
		},
		Risk: core.RISK_LEVEL_LOW,
	}
}

type loadSkillArgs struct {
	Name string `json:"name"`
}

// Call implements core.Tool. Expected failures are encoded into ToolResult
// so the model can correct the name.
func (l *LoadSkill) Call(_ context.Context, raw json.RawMessage) (core.ToolResult, error) {
	fail := func(msg string) (core.ToolResult, error) {
		return core.ToolResult{Name: NAME_LOAD_SKILL, OK: false, Error: msg}, nil
	}
	var args loadSkillArgs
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
	return core.ToolResult{Name: NAME_LOAD_SKILL, OK: true, Output: body}, nil
}
