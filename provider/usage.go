package provider

import (
	"context"
	"sync/atomic"

	"github.com/bizshuk/agentsdk/core"
)

// DEFAULT_OPERATION labels a chat call whose context carries no operation.
const DEFAULT_OPERATION = "chat"

// UsageRecord is the billing record of one completed chat call.
type UsageRecord struct {
	Provider  string
	Model     string
	Operation string
	// Tags are low-cardinality labels attached by the caller (e.g.
	// prompt_version). Never put user ids or request ids here.
	Tags  map[string]string
	Usage core.TokenUsage
	Cost  core.Cost
}

// UsageRecorder receives every completed chat call made through an adapter
// built by New. Implementations must not block: RecordUsage runs on the
// caller's goroutine right after the model returns.
type UsageRecorder interface {
	RecordUsage(ctx context.Context, r UsageRecord)
}

type recorderBox struct{ r UsageRecorder }

var usageRecorder atomic.Pointer[recorderBox]

// SetUsageRecorder installs the process-wide recorder. A service calls it
// once at startup; nil disables recording.
func SetUsageRecorder(r UsageRecorder) {
	if r == nil {
		usageRecorder.Store(nil)
		return
	}
	usageRecorder.Store(&recorderBox{r: r})
}

type operationKey struct{}

type usageTagsKey struct{}

// WithOperation labels the chat calls made with ctx by business action
// (snake_case, bounded set, e.g. "observe", "translate").
func WithOperation(ctx context.Context, operation string) context.Context {
	return context.WithValue(ctx, operationKey{}, operation)
}

// WithUsageTags attaches low-cardinality labels to the chat calls made with ctx.
func WithUsageTags(ctx context.Context, tags map[string]string) context.Context {
	return context.WithValue(ctx, usageTagsKey{}, tags)
}

func recordUsage(ctx context.Context, providerName, model string, usage core.TokenUsage, cost core.Cost) {
	box := usageRecorder.Load()
	if box == nil {
		return
	}
	if usage.InputTokens == 0 && usage.OutputTokens == 0 {
		return
	}
	operation, _ := ctx.Value(operationKey{}).(string)
	if operation == "" {
		operation = DEFAULT_OPERATION
	}
	tags, _ := ctx.Value(usageTagsKey{}).(map[string]string)
	box.r.RecordUsage(ctx, UsageRecord{
		Provider:  providerName,
		Model:     model,
		Operation: operation,
		Tags:      tags,
		Usage:     usage,
		Cost:      cost,
	})
}
