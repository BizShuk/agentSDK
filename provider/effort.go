package provider

import (
	"fmt"
	"strings"
)

// Effort is how hard a reasoning model thinks before answering. Thinking
// tokens count toward max_tokens, so a higher effort needs a higher
// max_tokens budget for the same visible output.
//
// Only adapters whose wire format exposes a reasoning depth honour it
// (minimax: output_config.effort); the others ignore it.
type Effort string

const (
	EFFORT_LOW    Effort = "low"
	EFFORT_MEDIUM Effort = "medium"
	EFFORT_HIGH   Effort = "high"
	EFFORT_XHIGH  Effort = "xhigh"
	EFFORT_MAX    Effort = "max"
)

// DEFAULT_EFFORT is what adapters send when the caller leaves Effort empty.
// The vendor default (minimax: max) spends most of the output budget on
// thinking; medium keeps long-context jobs inside a sane max_tokens.
const DEFAULT_EFFORT = EFFORT_MEDIUM

// EFFORTS lists every accepted value, lowest first.
var EFFORTS = []Effort{EFFORT_LOW, EFFORT_MEDIUM, EFFORT_HIGH, EFFORT_XHIGH, EFFORT_MAX}

// ParseEffort normalises s; empty yields DEFAULT_EFFORT.
func ParseEffort(s string) (Effort, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return DEFAULT_EFFORT, nil
	}
	for _, e := range EFFORTS {
		if string(e) == s {
			return e, nil
		}
	}
	return "", fmt.Errorf("provider: unknown effort %q (want low | medium | high | xhigh | max)", s)
}
