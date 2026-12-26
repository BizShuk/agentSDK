package builtin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/bizshuk/agentsdk/core"
	"github.com/bizshuk/agentsdk/skill"
)

const (
	// NAME_CALL_SKILL is the registry name of the skill-script tool.
	NAME_CALL_SKILL = "call_skill"

	// DEFAULT_SCRIPT_TIMEOUT bounds one script run.
	DEFAULT_SCRIPT_TIMEOUT = 30 * time.Second

	// SCRIPT_WAIT_DELAY bounds the wait for children that outlive a killed
	// script while still holding its output pipes.
	SCRIPT_WAIT_DELAY = time.Second
)

// CallSkill implements core.Tool ("call_skill"): it runs the script bundled
// with a skill. The model picks the skill and its stdin; the binary and argv
// are fixed. High risk like Bash, so an approval gate applies when wired.
type CallSkill struct {
	reg     *skill.Registry
	timeout time.Duration
}

// NewCallSkill builds a CallSkill over reg.
func NewCallSkill(reg *skill.Registry) *CallSkill {
	return &CallSkill{reg: reg, timeout: DEFAULT_SCRIPT_TIMEOUT}
}

// Name implements core.Tool.
func (c *CallSkill) Name() string { return NAME_CALL_SKILL }

// Spec implements core.Tool.
func (c *CallSkill) Spec() core.ToolSpec {
	return core.ToolSpec{
		Name: NAME_CALL_SKILL,
		Description: "Run the script bundled with a skill and return its output. " +
			"Call load_skill first and follow its instructions. Skills with a script: " +
			strings.Join(c.reg.Scripted(), ", "),
		Parameters: &core.JSONSchema{
			Type: "object",
			Properties: map[string]*core.JSONSchema{
				"name":  {Type: "string"},
				"input": {Type: "string"},
			},
			Required: []string{"name", "input"},
		},
		Risk: core.RISK_LEVEL_HIGH,
	}
}

type callSkillArgs struct {
	Name  string `json:"name"`
	Input string `json:"input"` // passed to the script on stdin
}

// Call implements core.Tool. Expected failures are encoded into ToolResult
// so the model sees the script's own error text.
func (c *CallSkill) Call(ctx context.Context, raw json.RawMessage) (core.ToolResult, error) {
	fail := func(msg string) (core.ToolResult, error) {
		return core.ToolResult{Name: NAME_CALL_SKILL, OK: false, Error: msg}, nil
	}
	var args callSkillArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return fail(fmt.Sprintf("bad call_skill args: %v", err))
	}
	if args.Name == "" {
		return fail("call_skill requires name")
	}
	script, err := c.reg.Script(args.Name)
	if err != nil {
		return fail(err.Error())
	}
	// exec needs an absolute path: a bare relative one may resolve via PATH.
	script, err = filepath.Abs(script)
	if err != nil {
		return fail(fmt.Sprintf("skill %s: %v", args.Name, err))
	}

	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, script)
	cmd.Stdin = strings.NewReader(args.Input)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = SCRIPT_WAIT_DELAY
	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fail(fmt.Sprintf("skill %s: timed out after %s", args.Name, c.timeout))
		}
		return fail(fmt.Sprintf("skill %s: %v: %s", args.Name, err, strings.TrimSpace(stderr.String())))
	}
	return core.ToolResult{Name: NAME_CALL_SKILL, OK: true, Output: strings.TrimSpace(stdout.String())}, nil
}
