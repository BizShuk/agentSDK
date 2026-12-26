package minimax

import (
	"encoding/json"

	"github.com/bizshuk/agentsdk/core"
)

// Wire-format types for the Anthropic-Messages-compatible API exposed by
// minimax at https://api.minimax.io/anthropic/v1/messages. The shape is
// identical to Anthropic's /v1/messages endpoint, so we keep the same
// field names and JSON tags Anthropic uses:
//
//   - `system` is a TOP-LEVEL field, not a message with role=system.
//   - `messages` content is always an array of blocks (never a bare string).
//   - `tool_use` blocks carry their arguments as a JSON object under `input`.
//
// We do NOT use anthropic-sdk-go here because minimax is a thin
// Anthropic-compat surface — a stdlib HTTP wrapper is enough and avoids
// pulling in a second SDK dependency for one provider.

// OutputConfig carries the reasoning depth. M3 accepts but ignores it;
// unknown values are rejected with error 2013.
type OutputConfig struct {
	Effort string `json:"effort,omitempty"`
}

// RequestBody is the POST /v1/messages wire shape we send.
type RequestBody struct {
	Model     string           `json:"model"`
	MaxTokens int              `json:"max_tokens"`
	Messages  []MessageParam   `json:"messages"`
	Tools     []ToolUnionParam `json:"tools,omitempty"`
	System    string           `json:"system,omitempty"`
	Stream    bool             `json:"stream,omitempty"`

	OutputConfig *OutputConfig   `json:"output_config,omitempty"`
	Thinking     *ThinkingConfig `json:"thinking,omitempty"`
}

// Response is the POST /v1/messages non-stream response shape.
type Response struct {
	ID         string         `json:"id"`
	Type       string         `json:"type"`
	Role       string         `json:"role"`
	Model      string         `json:"model"`
	StopReason string         `json:"stop_reason"`
	Content    []ContentBlock `json:"content"`
	Usage      Usage          `json:"usage"`
}

// ContentBlock is one element of response.content (text / tool_use / thinking).
type ContentBlock struct {
	Type      string          `json:"type"` // "text" | "tool_use" | "thinking"
	Text      string          `json:"text,omitempty"`
	Thinking  string          `json:"thinking,omitempty"`
	Signature string          `json:"signature,omitempty"`
	ID        string          `json:"id,omitempty"`    // tool_use id
	Name      string          `json:"name,omitempty"`  // tool_use name
	Input     json.RawMessage `json:"input,omitempty"` // tool_use args
}

// MessageParam is one element of request.messages.
type MessageParam struct {
	Role    string         `json:"role"` // "user" | "assistant"
	Content []ContentParam `json:"content"`
}

// ContentParam is one block of a message (text / image / tool_use / tool_result).
type ContentParam struct {
	Type      string          `json:"type"` // "text" | "image" | "tool_use" | "tool_result"
	Text      string          `json:"text,omitempty"`
	Source    *ImageSource    `json:"source,omitempty"`
	Thinking  string          `json:"thinking,omitempty"`
	Signature string          `json:"signature,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	ToolUseID string          `json:"tool_use_id,omitempty"`
	Content   json.RawMessage `json:"content,omitempty"`
	IsError   bool            `json:"is_error,omitempty"`
}

// ImageSource carries the payload of an `image` content block. Anthropic's
// format is a discriminated union on `type`; minimax accepts the base64
// variant, which is the only one an adapter can produce from core.Part's
// in-memory bytes without first hosting the image somewhere.
type ImageSource struct {
	Type      string `json:"type"`       // always "base64" here
	MediaType string `json:"media_type"` // e.g. "image/jpeg"
	Data      string `json:"data"`       // standard base64, no data: prefix
}

// ToolUnionParam is a single tool entry in request.tools. We keep it as
// a flat object (no OfTool wrapper) since minimax does not use the SDK's
// tagged-union encoding.
type ToolUnionParam struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema,omitempty"`
}

// Usage is the token accounting minimax returns. InputTokens excludes the
// two cache counts.
type Usage struct {
	InputTokens              int `json:"input_tokens"`
	OutputTokens             int `json:"output_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
}

// merge overlays the non-zero counts of a later stream event.
func (u Usage) merge(update Usage) Usage {
	if update.InputTokens != 0 {
		u.InputTokens = update.InputTokens
	}
	if update.OutputTokens != 0 {
		u.OutputTokens = update.OutputTokens
	}
	if update.CacheCreationInputTokens != 0 {
		u.CacheCreationInputTokens = update.CacheCreationInputTokens
	}
	if update.CacheReadInputTokens != 0 {
		u.CacheReadInputTokens = update.CacheReadInputTokens
	}
	return u
}

// tokenUsage converts to the canonical form, whose InputTokens includes
// cached input.
func (u Usage) tokenUsage() core.TokenUsage {
	input := u.InputTokens + u.CacheCreationInputTokens + u.CacheReadInputTokens
	return core.TokenUsage{
		InputTokens:          input,
		OutputTokens:         u.OutputTokens,
		InputCacheReadTokens: u.CacheReadInputTokens,
		TotalTokens:          input + u.OutputTokens,
	}
}

// ThinkingConfig switches reasoning on ("adaptive") or off ("disabled").
type ThinkingConfig struct {
	Type string `json:"type"`
}
