package anthropic

// Translation helpers between core.Message / core.ToolSpec and the
// Anthropic wire format (and back). The split keeps provider.go focused
// on the Provider struct + interface methods; dto.go holds the type
// definitions; this file owns the marshalling logic.

import (
	"encoding/base64"
	"encoding/json"
	"fmt"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/bizshuk/agentsdk/core"
)

// toMessageParams converts core messages into the wire-format MessageParam.
// The role mapping strips ROLE_SYSTEM (it goes to RequestBody.System).
func toMessageParams(msgs []core.Message) ([]MessageParam, error) {
	out := make([]MessageParam, 0, len(msgs))
	for _, m := range msgs {
		role := "user"
		if m.Role == core.ROLE_ASSISTANT {
			role = "assistant"
		}
		var blocks []ContentParam
		for _, c := range m.Parts {
			switch c.Kind {
			case core.PART_KIND_PLAIN_TEXT:
				if c.Text != "" {
					blocks = append(blocks, ContentParam{Type: "text", Text: c.Text})
				}
			case core.PART_KIND_REASONING:
				if c.Text != "" || c.Reasoning != nil {
					if c.Reasoning != nil && (c.Reasoning.ID != "" || c.Reasoning.EncryptedContent != "") {
						return nil, fmt.Errorf("anthropic: reasoning part carries Responses continuation metadata; encode it into an Anthropic signature before calling the adapter")
					}
					block := ContentParam{Type: "thinking", Thinking: c.Text}
					if c.Reasoning != nil {
						block.Signature = c.Reasoning.Signature
					}
					blocks = append(blocks, block)
				}
			case core.PART_KIND_IMAGE:
				// core.Part.Image holds raw decoded bytes; the wire wants
				// base64. Dropping the part instead would leave the model
				// answering a vision prompt blind, which reads as a bad
				// model rather than a missing capability.
				if len(c.Image) > 0 {
					mime := c.ImageMIME
					if mime == "" {
						mime = "image/jpeg"
					}
					blocks = append(blocks, ContentParam{
						Type: "image",
						Source: &ImageSource{
							Type:      "base64",
							MediaType: mime,
							Data:      base64.StdEncoding.EncodeToString(c.Image),
						},
					})
				}
			case core.PART_KIND_TOOL_USE:
				if c.ToolUse != nil {
					input, _ := json.Marshal(c.ToolUse.Args)
					blocks = append(blocks, ContentParam{
						Type:  "tool_use",
						ID:    c.ToolUse.ID,
						Name:  c.ToolUse.Name,
						Input: input,
					})
				}
			case core.PART_KIND_TOOL_RESULT:
				if c.ToolResult != nil {
					payload, _ := json.Marshal(c.ToolResult.Output)
					blocks = append(blocks, ContentParam{
						Type:      "tool_result",
						ToolUseID: c.ToolResult.CallID,
						Content:   payload,
						IsError:   c.ToolResult.Error != "",
					})
				}
			}
		}
		out = append(out, MessageParam{Role: role, Content: blocks})
	}
	return out, nil
}

// toToolParams converts core tool specs into wire-format tool params. The
// JSON Schema body is forwarded verbatim so callers can hand us either a
// json.RawMessage or a structured object.
func toToolParams(specs []core.ToolSpec) []ToolUnionParam {
	out := make([]ToolUnionParam, 0, len(specs))
	for _, s := range specs {
		schema := ToolInputSchema{Type: "object"}
		if raw, ok := s.Parameters.(json.RawMessage); ok && len(raw) > 0 {
			schema.Properties = raw
		} else if s.Parameters != nil {
			if m, err := json.Marshal(s.Parameters); err == nil {
				schema.Properties = m
			}
		}
		out = append(out, ToolUnionParam{
			OfTool: &ToolParam{
				Name:        s.Name,
				Description: s.Description,
				InputSchema: schema,
			},
		})
	}
	return out
}

// toSDKParams walks the wire-format body and produces the SDK's
// MessageNewParams. Splitting the conversion this way keeps SDK imports
// out of dto.go and lets us swap to a non-SDK transport later.
func toSDKParams(body RequestBody) (anthropic.MessageNewParams, error) {
	var params anthropic.MessageNewParams
	params.Model = anthropic.Model(body.Model)
	params.MaxTokens = int64(body.MaxTokens)
	params.StopSequences = body.StopSequences
	if body.Temperature != nil {
		params.Temperature = anthropic.Float(*body.Temperature)
	}
	if body.TopP != nil {
		params.TopP = anthropic.Float(*body.TopP)
	}
	if body.OutputConfig != nil {
		params.OutputConfig.Effort = anthropic.OutputConfigEffort(body.OutputConfig.Effort)
	}
	if body.System != "" {
		params.System = []anthropic.TextBlockParam{{Text: body.System}}
	}
	for _, mp := range body.Messages {
		var blocks []anthropic.ContentBlockParamUnion
		for _, cp := range mp.Content {
			switch cp.Type {
			case "text":
				if cp.Text != "" {
					blocks = append(blocks, anthropic.NewTextBlock(cp.Text))
				}
			case "thinking":
				blocks = append(blocks, anthropic.NewThinkingBlock(cp.Signature, cp.Thinking))
			case "tool_use":
				var args map[string]any
				_ = json.Unmarshal(cp.Input, &args)
				blocks = append(blocks, anthropic.NewToolUseBlock(cp.ID, args, cp.Name))
			case "tool_result":
				outStr := stringifyJSON(cp.Content)
				isErr := cp.IsError
				blocks = append(blocks, anthropic.NewToolResultBlock(cp.ToolUseID, outStr, isErr))
			}
		}
		params.Messages = append(params.Messages, anthropic.MessageParam{
			Role:    anthropic.MessageParamRole(mp.Role),
			Content: blocks,
		})
	}
	for _, t := range body.Tools {
		if t.OfTool == nil {
			continue
		}
		props := t.OfTool.InputSchema.Properties
		params.Tools = append(params.Tools, anthropic.ToolUnionParam{
			OfTool: &anthropic.ToolParam{
				Name:        t.OfTool.Name,
				Description: anthropic.String(t.OfTool.Description),
				InputSchema: anthropic.ToolInputSchemaParam{
					Properties: props,
				},
			},
		})
	}
	return params, nil
}

// fromSDKResponse walks the SDK's Message response and folds it into a
// core.ModelResult. We deliberately keep the SDK import in this file
// only — downstream of this call the runtime sees no Anthropic types.
func fromSDKResponse(resp *anthropic.Message) core.ModelResult {
	inputTokens := int(
		resp.Usage.InputTokens +
			resp.Usage.CacheCreationInputTokens +
			resp.Usage.CacheReadInputTokens,
	)
	outputTokens := int(resp.Usage.OutputTokens)
	out := core.ModelResult{
		StopReason: string(resp.StopReason),
		Usage: core.TokenUsage{
			InputTokens:          inputTokens,
			OutputTokens:         outputTokens,
			InputCacheReadTokens: int(resp.Usage.CacheReadInputTokens),
			WebSearchCount:       int(resp.Usage.ServerToolUse.WebSearchRequests),
			TotalTokens:          inputTokens + outputTokens,
		},
	}
	for _, block := range resp.Content {
		switch block.Type {
		case "text":
			out.Parts = append(out.Parts, core.Part{
				Kind: core.PART_KIND_PLAIN_TEXT,
				Text: block.Text,
			})
		case "thinking":
			out.Parts = append(out.Parts, core.Part{
				Kind: core.PART_KIND_REASONING,
				Text: block.Thinking,
				Reasoning: &core.ReasoningState{
					Signature: block.Signature,
				},
			})
		case "tool_use":
			if block.ID != "" {
				var argsMap map[string]any
				_ = json.Unmarshal(block.Input, &argsMap)
				call := core.ToolCall{
					ID:   block.ID,
					Name: block.Name,
					Args: argsMap,
				}
				out.Parts = append(out.Parts, core.Part{
					Kind:    core.PART_KIND_TOOL_USE,
					ToolUse: &call,
				})
			}
		}
	}
	return out.NormalizeContent()
}

// stringifyJSON best-effort converts a JSON payload to the string form
// Anthropic expects inside tool_result blocks. Strings pass through; any
// other JSON value is re-marshalled so the API receives valid JSON.
func stringifyJSON(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return string(raw)
	}
	if x, ok := v.(string); ok {
		return x
	}
	out, _ := json.Marshal(v)
	return string(out)
}

// maxTokensOrDefault returns options.MaxTokens, or 4096 when unset. The
// Anthropic API rejects requests with max_tokens=0; 4096 is the smallest
// value that satisfies Sonnet's hard requirement.
func maxTokensOrDefault(options core.ModelOptions) int {
	if options.MaxTokens > 0 {
		return options.MaxTokens
	}
	return 4096
}
