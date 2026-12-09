package core

import (
	"fmt"
	"slices"
	"strings"
)

// ModelOptions is the provider-neutral set of generation controls. Every
// field is optional: the zero value means "not given", and the provider's
// own default applies.
//
// Each adapter sends the subset its API and the selected model accept and
// leaves the rest off the wire, so one value works across providers. The
// per-adapter support table lives in docs/providers.md.
type ModelOptions struct {
	MaxTokens     int      `json:"max_tokens,omitempty"`
	Temperature   *float64 `json:"temperature,omitempty"`
	TopP          *float64 `json:"top_p,omitempty"`
	StopSequences []string `json:"stop_sequences,omitempty"`

	// Thinking turns reasoning on or off on models that have a switch.
	Thinking *bool `json:"thinking,omitempty"`

	// Effort is how deeply a reasoning model thinks. Thinking tokens
	// usually count toward MaxTokens, so raise both together.
	Effort Effort `json:"effort,omitempty"`
}

// Merge returns o with every field given in override replaced.
func (o ModelOptions) Merge(override ModelOptions) ModelOptions {
	if override.MaxTokens > 0 {
		o.MaxTokens = override.MaxTokens
	}
	if override.Temperature != nil {
		o.Temperature = override.Temperature
	}
	if override.TopP != nil {
		o.TopP = override.TopP
	}
	if len(override.StopSequences) > 0 {
		o.StopSequences = override.StopSequences
	}
	if override.Thinking != nil {
		o.Thinking = override.Thinking
	}
	if override.Effort != "" {
		o.Effort = override.Effort
	}
	return o
}

// Effort is a provider-neutral reasoning depth.
type Effort string

const (
	EFFORT_LOW    Effort = "low"
	EFFORT_MEDIUM Effort = "medium"
	EFFORT_HIGH   Effort = "high"
	EFFORT_XHIGH  Effort = "xhigh"
	EFFORT_MAX    Effort = "max"
)

// EFFORTS lists every accepted value, lowest first.
var EFFORTS = []Effort{EFFORT_LOW, EFFORT_MEDIUM, EFFORT_HIGH, EFFORT_XHIGH, EFFORT_MAX}

// ParseEffort normalises s; empty stays empty (provider default).
func ParseEffort(s string) (Effort, error) {
	e := Effort(strings.ToLower(strings.TrimSpace(s)))
	if e == "" || slices.Contains(EFFORTS, e) {
		return e, nil
	}
	return "", fmt.Errorf("unknown effort %q (want low | medium | high | xhigh | max)", s)
}

// AtMost lowers e to ceiling when it is deeper than the model supports.
func (e Effort) AtMost(ceiling Effort) Effort {
	if slices.Index(EFFORTS, e) > slices.Index(EFFORTS, ceiling) {
		return ceiling
	}
	return e
}
