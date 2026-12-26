// Command skill-agent shows the full skill lifecycle against a real model:
// the skill index in the system prompt, load_skill reading one SKILL.md body,
// and call_skill running that skill's bundled run.sh. All three come from the
// SDK's skills config; this sample only adds tracing. Every step is logged to
// stderr; the final answer goes to stdout.
//
// Run from this directory:
//
//	export MINIMAX_API_KEY=...
//	go run .                            # built-in demo prompt
//	go run . "Give me text stats for: hello world"
package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/bizshuk/agentsdk/agent"
	"github.com/bizshuk/agentsdk/agent/cli"
	"github.com/bizshuk/agentsdk/core"
	"github.com/bizshuk/agentsdk/middleware/hook"
	_ "github.com/bizshuk/agentsdk/provider/minimax"
	"github.com/bizshuk/agentsdk/utils/agentconfig"
)

const (
	CONFIG_PATH    = "skill-agent.yaml"
	DEFAULT_PROMPT = "Give me text statistics for this sentence: The quick brown fox jumps over the lazy dog"
)

// skillAgent seeds the user prompt and prints the final answer.
type skillAgent struct {
	*agent.Agent
	prompt string
}

func (s skillAgent) Bootstrap(ctx context.Context, host *agent.Host) (*agent.Engine, core.State, error) {
	engine, state, err := s.Agent.Bootstrap(ctx, host)
	if err != nil {
		return engine, state, err
	}
	for _, sk := range s.Parts().Skills.Skills() {
		flow("INIT", "skill discovered", "name", sk.Name, "path", sk.Path)
	}
	state.Messages = append(state.Messages, core.Message{
		Role:  core.ROLE_USER,
		Parts: []core.Part{{Kind: core.PART_KIND_PLAIN_TEXT, Text: s.prompt}},
		Ts:    time.Now().UTC(),
	})
	return engine, state, nil
}

func (s skillAgent) OnComplete(_ context.Context, final core.State) error {
	fmt.Println(agent.LastAssistantText(final))
	return nil
}

func main() {
	a, err := newSkillAgent(strings.Join(os.Args[1:], " "))
	if err != nil {
		fmt.Fprintln(os.Stderr, "skill-agent:", err)
		os.Exit(1)
	}
	cli.Main(a, agent.WithTimeout(5*time.Minute))
}

func newSkillAgent(prompt string) (skillAgent, error) {
	if prompt == "" {
		prompt = DEFAULT_PROMPT
	}
	cfg, err := agentconfig.LoadFile(CONFIG_PATH)
	if err != nil {
		return skillAgent{}, fmt.Errorf("load config: %w", err)
	}

	a, err := agent.New(cfg,
		agent.WithSink(agent.SinkFunc(logRun)),
		agent.WithHooks(
			hook.Rule{Event: core.HOOK_PRE_TOOL_USE, Handlers: []hook.Handler{hook.Func(logHook)}},
			hook.Rule{Event: core.HOOK_POST_TOOL_USE, Handlers: []hook.Handler{hook.Func(logHook)}},
		),
		agent.WithCustomize(func(e *agent.Engine) error {
			e.Model = &tracingProvider{Provider: e.Model}
			return nil
		}),
	)
	if err != nil {
		return skillAgent{}, err
	}
	return skillAgent{Agent: a, prompt: prompt}, nil
}
