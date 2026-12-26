package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/bizshuk/agentsdk/core"
)

var flowStart = time.Now()

// flow prints one process-flow line to stderr: elapsed time, stage, message
// and key=value attributes. Multi-line values are printed as an indented block.
func flow(stage, msg string, kv ...any) {
	var line, blocks strings.Builder
	fmt.Fprintf(&line, "%7.3fs %-6s %s", time.Since(flowStart).Seconds(), stage, msg)
	for i := 0; i+1 < len(kv); i += 2 {
		v := fmt.Sprint(kv[i+1])
		if strings.Contains(v, "\n") {
			fmt.Fprintf(&blocks, "         | %s:\n         |   %s\n", kv[i],
				strings.ReplaceAll(v, "\n", "\n         |   "))
			continue
		}
		fmt.Fprintf(&line, " %s=%s", kv[i], v)
	}
	fmt.Fprintf(os.Stderr, "%s\n%s", line.String(), blocks.String())
}

// tracingProvider logs what each model call really sends and returns,
// including reasoning, which StreamEvent leaves out.
type tracingProvider struct {
	core.Provider
	calls    int
	seenMsgs int
}

func (p *tracingProvider) Generate(ctx context.Context, req core.ModelRequest) (core.ModelResult, error) {
	p.calls++
	names := make([]string, len(req.Tools))
	for i, t := range req.Tools {
		names[i] = t.Name
	}
	flow("MODEL", fmt.Sprintf("--> request #%d", p.calls), "messages", len(req.Messages), "tools", names)
	// The transcript is resent in full; print only what this call adds.
	for i := min(p.seenMsgs, len(req.Messages)); i < len(req.Messages); i++ {
		logParts(fmt.Sprintf("    [%d] %s", i, req.Messages[i].Role), req.Messages[i].Parts)
	}
	p.seenMsgs = len(req.Messages)

	start := time.Now()
	res, err := p.Provider.Generate(ctx, req)
	if err != nil {
		flow("MODEL", fmt.Sprintf("<-- error #%d", p.calls), "dur", time.Since(start).Round(time.Millisecond), "err", err)
		return res, err
	}
	flow("MODEL", fmt.Sprintf("<-- response #%d", p.calls), "dur", time.Since(start).Round(time.Millisecond),
		"stop", res.StopReason, "tokens_in", res.Usage.InputTokens, "cache_read", res.Usage.InputCacheReadTokens, "tokens_out", res.Usage.OutputTokens)
	logParts("    assistant", res.NormalizeContent().Parts)
	return res, nil
}

func logParts(prefix string, parts []core.Part) {
	for _, part := range parts {
		msg := prefix + " " + string(part.Kind)
		switch {
		case part.ToolUse != nil:
			flow("MODEL", msg, "tool", part.ToolUse.Name, "id", part.ToolUse.ID, "args", asJSON(part.ToolUse.Args))
		case part.ToolResult != nil:
			flow("MODEL", msg, "tool", part.ToolResult.Name, "id", part.ToolResult.CallID, "ok", part.ToolResult.OK)
		default:
			flow("MODEL", msg, "text", part.Text)
		}
	}
}

// logHook traces the tool boundary: PreToolUse before dispatch,
// PostToolUse with the result the model will read.
func logHook(_ context.Context, ev core.HookEvent) (core.HookDecision, error) {
	switch {
	case ev.ToolResult != nil:
		out := asJSON(ev.ToolResult.Output)
		var text string
		if json.Unmarshal([]byte(out), &text) == nil {
			out = text
		}
		flow("TOOL", "<-- "+ev.ToolName, "ok", ev.ToolResult.OK, "error", ev.ToolResult.Error, "output", out)
	case ev.ToolCall != nil:
		flow("TOOL", "--> "+ev.ToolName, "id", ev.ToolCall.ID, "args", asJSON(ev.ToolCall.Args))
	}
	return core.HookDecision{}, nil
}

// logRun traces run boundaries; model and tool events are covered above.
func logRun(ev core.StreamEvent) {
	switch ev.Kind {
	case core.STREAM_RUN_START:
		flow("RUN", "start", "run_id", ev.RunID)
	case core.STREAM_RUN_END:
		flow("RUN", "end", "run_id", ev.RunID, "status", ev.Status)
	}
}

func asJSON(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(raw)
}
