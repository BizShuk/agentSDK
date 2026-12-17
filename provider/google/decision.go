package google

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/bizshuk/agentsdk/core"
	"github.com/bizshuk/agentsdk/provider"
)

const (
	decisionsPath                = "/decisions"
	maxDecisionResponseBytes     = int64(16 << 20)
	maxDecisionErrorBytes        = int64(1 << 20)
	maxDecisionErrorMessageRunes = 512
)

// DecisionProvider implements provider.Decider against Google's native
// /v1beta/decisions endpoint.
type DecisionProvider struct {
	baseURL string
	auth    core.Auth
	model   string
	client  *http.Client
}

// NewDecider returns a Google decision client from registry-resolved config.
func NewDecider(cfg provider.ResolvedConfig) (*DecisionProvider, error) {
	baseURL := strings.TrimSpace(cfg.BaseURL)
	if baseURL == "" {
		baseURL = DefaultDecisionBaseURL
	}
	model := strings.TrimPrefix(strings.TrimSpace(cfg.Model), "models/")
	if model == "" {
		model = DefaultDecisionModel
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	return &DecisionProvider{
		baseURL: strings.TrimRight(baseURL, "/"),
		auth:    cfg.Auth,
		model:   model,
		client:  &http.Client{Timeout: timeout},
	}, nil
}

type decisionWireRequest struct {
	Model     string                      `json:"model"`
	Input     any                         `json:"input"`
	Questions map[string]decisionQuestion `json:"questions"`
}

type decisionInputBlock struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	MIMEType string `json:"mime_type,omitempty"`
	Data     string `json:"data,omitempty"`
	URI      string `json:"uri,omitempty"`
}

type decisionQuestion struct {
	Type         provider.QuestionType `json:"type"`
	Instructions string                `json:"instructions,omitempty"`
	Criteria     any                   `json:"criteria,omitempty"`
}

type decisionWireResponse struct {
	Model          string                        `json:"model"`
	Answers        map[string]decisionWireAnswer `json:"answers"`
	Usage          decisionWireUsage             `json:"usage"`
	PromptFeedback *decisionPromptFeedback       `json:"prompt_feedback"`
}

type decisionWireAnswer struct {
	Type          provider.QuestionType `json:"type"`
	Choice        string                `json:"choice"`
	Score         float64               `json:"score"`
	Noul          float64               `json:"noul"`
	Probabilities map[string]float64    `json:"probabilities"`
	Legend        map[string]string     `json:"legend"`
}

type decisionWireUsage struct {
	TotalInputTokens int64 `json:"total_input_tokens"`
}

type decisionPromptFeedback struct {
	BlockReason        string `json:"block_reason"`
	BlockReasonMessage string `json:"block_reason_message"`
}

// Decide evaluates typed questions against text and optional multimodal input
// in a single forward pass.
func (p *DecisionProvider) Decide(
	ctx context.Context,
	req provider.DecisionRequest,
) (provider.DecisionResult, error) {
	if err := req.Validate(); err != nil {
		return provider.DecisionResult{}, err
	}
	model := strings.TrimPrefix(strings.TrimSpace(req.Model), "models/")
	if model == "" {
		model = p.model
	}
	payload, err := encodeDecisionRequest(req, model)
	if err != nil {
		return provider.DecisionResult{}, fmt.Errorf("google: decision: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		p.baseURL+decisionsPath,
		bytes.NewReader(payload),
	)
	if err != nil {
		return provider.DecisionResult{}, fmt.Errorf("google: decision request: %w", err)
	}
	applyDecisionHeaders(httpReq, p.auth.Merge(req.Auth))

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return provider.DecisionResult{}, fmt.Errorf("google: decision http: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode/100 != 2 {
		errBody, readErr := io.ReadAll(io.LimitReader(resp.Body, maxDecisionErrorBytes))
		if readErr != nil {
			return provider.DecisionResult{}, fmt.Errorf("google: decision: %w", readErr)
		}
		return provider.DecisionResult{}, decodeDecisionAPIError(
			resp.StatusCode,
			resp.Header.Get("X-Goog-Request-ID"),
			errBody,
		)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxDecisionResponseBytes+1))
	if err != nil {
		return provider.DecisionResult{}, fmt.Errorf("google: decision read: %w", err)
	}
	if int64(len(raw)) > maxDecisionResponseBytes {
		return provider.DecisionResult{}, fmt.Errorf(
			"google: decision response exceeds %d bytes", maxDecisionResponseBytes,
		)
	}
	return decodeDecisionResponse(raw, model)
}

func applyDecisionHeaders(req *http.Request, auth core.Auth) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if token := auth.Token(); token != "" {
		req.Header.Set("x-goog-api-key", token)
	}
	for key, value := range auth.Headers {
		if value != "" {
			req.Header.Set(key, value)
		}
	}
}

func encodeDecisionRequest(req provider.DecisionRequest, model string) ([]byte, error) {
	input, err := encodeDecisionInput(req)
	if err != nil {
		return nil, err
	}
	questions := make(map[string]decisionQuestion, len(req.Questions))
	for key, q := range req.Questions {
		dq := decisionQuestion{
			Type:         q.Type,
			Instructions: q.Instructions,
		}
		switch q.Type {
		case provider.QUESTION_TYPE_CHOICE:
			dq.Criteria = q.Choices
		case provider.QUESTION_TYPE_SCORE:
			dq.Criteria = q.Levels
		case provider.QUESTION_TYPE_NOUL:
			if strings.TrimSpace(q.True) != "" || strings.TrimSpace(q.False) != "" {
				criteria := map[string]string{}
				if strings.TrimSpace(q.True) != "" {
					criteria["true_description"] = q.True
				}
				if strings.TrimSpace(q.False) != "" {
					criteria["false_description"] = q.False
				}
				dq.Criteria = criteria
			}
		}
		questions[key] = dq
	}
	return json.Marshal(decisionWireRequest{
		Model:     model,
		Input:     input,
		Questions: questions,
	})
}

func encodeDecisionInput(req provider.DecisionRequest) (any, error) {
	if len(req.Media) == 0 {
		return req.State, nil
	}
	blocks := make([]decisionInputBlock, 0, len(req.Media)+1)
	if strings.TrimSpace(req.State) != "" {
		blocks = append(blocks, decisionInputBlock{
			Type: "text",
			Text: req.State,
		})
	}
	for i, media := range req.Media {
		kind, err := resolveDecisionMediaKind(media)
		if err != nil {
			return nil, fmt.Errorf("media[%d]: %w", i, err)
		}
		block := decisionInputBlock{
			Type:     kind,
			MIMEType: strings.TrimSpace(media.MIMEType),
			URI:      strings.TrimSpace(media.URI),
		}
		if len(media.Data) > 0 {
			block.Data = base64.StdEncoding.EncodeToString(media.Data)
		}
		blocks = append(blocks, block)
	}
	return blocks, nil
}

func resolveDecisionMediaKind(media provider.DecisionMedia) (string, error) {
	kind := strings.ToLower(strings.TrimSpace(media.Kind))
	switch kind {
	case "image", "audio", "video", "document":
		return kind, nil
	case "pdf":
		return "document", nil
	case "":
		mime := strings.ToLower(strings.TrimSpace(media.MIMEType))
		switch {
		case strings.HasPrefix(mime, "image/"):
			return "image", nil
		case strings.HasPrefix(mime, "audio/"):
			return "audio", nil
		case strings.HasPrefix(mime, "video/"):
			return "video", nil
		case mime == "application/pdf":
			return "document", nil
		default:
			return "", fmt.Errorf("kind or recognized mime_type is required")
		}
	default:
		return "", fmt.Errorf("unsupported media kind %q", media.Kind)
	}
}

func decodeDecisionResponse(raw []byte, fallbackModel string) (provider.DecisionResult, error) {
	var wire decisionWireResponse
	if err := json.Unmarshal(raw, &wire); err != nil {
		return provider.DecisionResult{}, fmt.Errorf("google: decision decode: %w", err)
	}
	if len(wire.Answers) == 0 {
		if wire.PromptFeedback != nil && wire.PromptFeedback.BlockReason != "" {
			if wire.PromptFeedback.BlockReasonMessage != "" {
				return provider.DecisionResult{}, fmt.Errorf(
					"google: decision blocked (%s): %s",
					wire.PromptFeedback.BlockReason,
					wire.PromptFeedback.BlockReasonMessage,
				)
			}
			return provider.DecisionResult{}, fmt.Errorf(
				"google: decision blocked (%s)",
				wire.PromptFeedback.BlockReason,
			)
		}
		return provider.DecisionResult{}, fmt.Errorf("google: decision response contains no answers")
	}

	answers := make(map[string]provider.Answer, len(wire.Answers))
	for key, item := range wire.Answers {
		answers[key] = provider.NormalizeAnswer(provider.Answer{
			Type:          item.Type,
			Choice:        item.Choice,
			Score:         item.Score,
			Noul:          item.Noul,
			Probabilities: item.Probabilities,
			Legend:        item.Legend,
		})
	}
	model := strings.TrimPrefix(strings.TrimSpace(wire.Model), "models/")
	if model == "" {
		model = fallbackModel
	}
	return provider.DecisionResult{
		Model:   model,
		Answers: answers,
		Usage: provider.DecisionUsage{
			InputTokens: wire.Usage.TotalInputTokens,
		},
	}, nil
}

func decodeDecisionAPIError(statusCode int, requestID string, raw []byte) error {
	var envelope struct {
		Error struct {
			Message string          `json:"message"`
			Status  string          `json:"status"`
			Code    json.RawMessage `json:"code"`
		} `json:"error"`
	}
	apiErr := &provider.APIError{
		Provider:   "google",
		Operation:  "decide",
		StatusCode: statusCode,
		Message:    "upstream request failed",
		RequestID:  requestID,
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return apiErr
	}
	if msg := strings.TrimSpace(envelope.Error.Message); msg != "" {
		runes := []rune(msg)
		if len(runes) > maxDecisionErrorMessageRunes {
			runes = runes[:maxDecisionErrorMessageRunes]
		}
		apiErr.Message = string(runes)
	}
	apiErr.Type = envelope.Error.Status
	if len(envelope.Error.Code) > 0 && string(envelope.Error.Code) != "null" {
		var codeText string
		if err := json.Unmarshal(envelope.Error.Code, &codeText); err == nil {
			apiErr.Code = codeText
		} else {
			var codeNum json.Number
			if err := json.Unmarshal(envelope.Error.Code, &codeNum); err == nil {
				apiErr.Code = codeNum.String()
			}
		}
	}
	return apiErr
}
