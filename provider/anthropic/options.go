package anthropic

import (
	"strings"

	"github.com/bizshuk/agentsdk/core"
)

// supportedOptions drops or lowers the options the model would reject with a
// 400. Models from 4.7 on removed the sampling controls; models before 4.6
// have no effort control, except Opus 4.5. Unknown ids are treated as current.
func supportedOptions(options core.ModelOptions, model string) core.ModelOptions {
	switch {
	case hasAnyPrefix(model, "claude-opus-4-6", "claude-sonnet-4-6"):
		if options.Effort == core.EFFORT_XHIGH {
			options.Effort = core.EFFORT_HIGH // xhigh arrived with Opus 4.7
		}
	case hasAnyPrefix(model, "claude-opus-4-5"):
		options.Effort = options.Effort.AtMost(core.EFFORT_HIGH)
	case hasAnyPrefix(model, "claude-3", "claude-sonnet-4-5", "claude-haiku-4-5",
		"claude-opus-4-1", "claude-opus-4-0", "claude-sonnet-4-0",
		"claude-opus-4-2025", "claude-sonnet-4-2025"):
		options.Effort = ""
	default:
		options.Temperature = nil
		options.TopP = nil
	}
	return options
}

func hasAnyPrefix(s string, prefixes ...string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}
