package systemone

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/bizshuk/agentsdk/provider"
)

const (
	// SYSTEMONE_PATH is appended to a TypeSafe Jev or Laya base URL.
	SYSTEMONE_PATH = "/v1/systemone"

	// MAX_RESPONSE_BYTES bounds a decoded decision response.
	MAX_RESPONSE_BYTES int64 = 16 << 20

	// MAX_ERROR_RESPONSE_BYTES bounds the upstream body inspected on failure.
	MAX_ERROR_RESPONSE_BYTES int64 = 1 << 20

	// MAX_ERROR_MESSAGE_RUNES bounds text copied from an upstream error.
	MAX_ERROR_MESSAGE_RUNES = 512

	// MAX_ERROR_DETAILS_BYTES bounds sanitized validation details retained on
	// APIError.
	MAX_ERROR_DETAILS_BYTES = 16 << 10
)

type request struct {
	Model     string                  `json:"model,omitempty"`
	State     string                  `json:"state"`
	Questions map[string]wireQuestion `json:"questions"`
}

type wireQuestion struct {
	Type         provider.QuestionType `json:"type"`
	Instructions string                `json:"instructions,omitempty"`
	Criteria     any                   `json:"criteria,omitempty"`
}

type response struct {
	Model   string                `json:"model"`
	Answers map[string]wireAnswer `json:"answers"`
	Usage   struct {
		InputTokens  int64 `json:"input_tokens"`
		OutputTokens int64 `json:"output_tokens"`
	} `json:"usage"`
}

type wireAnswer struct {
	Type          provider.QuestionType `json:"type"`
	Choice        string                `json:"choice"`
	Score         float64               `json:"score"`
	Noul          float64               `json:"noul"`
	Probabilities map[string]float64    `json:"probabilities"`
	Legend        map[string]string     `json:"legend"`
}

// EncodeRequest converts a provider-neutral DecisionRequest to the /v1/systemone
// JSON payload. defaultModel is used only when input.Model is empty; when both
// are empty (Laya server auto-routing), the "model" field is omitted.
func EncodeRequest(input provider.DecisionRequest, defaultModel string) ([]byte, error) {
	if err := input.Validate(); err != nil {
		return nil, err
	}
	if len(input.Media) > 0 {
		return nil, fmt.Errorf("decision media input is not supported by systemone")
	}

	model := strings.TrimSpace(input.Model)
	if model == "" {
		model = strings.TrimSpace(defaultModel)
	}

	questions := make(map[string]wireQuestion, len(input.Questions))
	for key, q := range input.Questions {
		wq := wireQuestion{
			Type:         q.Type,
			Instructions: q.Instructions,
		}
		switch q.Type {
		case provider.QUESTION_TYPE_CHOICE:
			wq.Criteria = q.Choices
		case provider.QUESTION_TYPE_SCORE:
			wq.Criteria = q.Levels
		case provider.QUESTION_TYPE_NOUL:
			if strings.TrimSpace(q.True) != "" || strings.TrimSpace(q.False) != "" {
				criteria := map[string]string{}
				if strings.TrimSpace(q.True) != "" {
					criteria["true"] = q.True
				}
				if strings.TrimSpace(q.False) != "" {
					criteria["false"] = q.False
				}
				wq.Criteria = criteria
			}
		}
		questions[key] = wq
	}

	raw, err := json.Marshal(request{
		Model:     model,
		State:     input.State,
		Questions: questions,
	})
	if err != nil {
		return nil, fmt.Errorf("encode systemone request: %w", err)
	}
	return raw, nil
}

// DecodeResponse converts a /v1/systemone JSON response into DecisionResult,
// computing canonical Answer.Confidence and tolerating Laya-specific extras
// such as answer_confidence and routing.
func DecodeResponse(raw []byte) (provider.DecisionResult, error) {
	var wire response
	if err := json.Unmarshal(raw, &wire); err != nil {
		return provider.DecisionResult{}, fmt.Errorf("decode systemone response: %w", err)
	}
	if len(wire.Answers) == 0 {
		return provider.DecisionResult{}, fmt.Errorf("decode systemone response: answers is empty")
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

	return provider.DecisionResult{
		Model:   wire.Model,
		Answers: answers,
		Usage: provider.DecisionUsage{
			InputTokens: wire.Usage.InputTokens,
		},
	}, nil
}

// ReadResponse reads a complete decision response with a fixed upper bound.
func ReadResponse(reader io.Reader) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(reader, MAX_RESPONSE_BYTES+1))
	if err != nil {
		return nil, fmt.Errorf("read decision response: %w", err)
	}
	if int64(len(raw)) > MAX_RESPONSE_BYTES {
		return nil, fmt.Errorf("read decision response: exceeds %d bytes", MAX_RESPONSE_BYTES)
	}
	return raw, nil
}

// ReadErrorResponse reads only a bounded prefix of an upstream error body.
func ReadErrorResponse(reader io.Reader) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(reader, MAX_ERROR_RESPONSE_BYTES))
	if err != nil {
		return nil, fmt.Errorf("read decision error response: %w", err)
	}
	return raw, nil
}

// RequestID returns the first common upstream request-id header.
func RequestID(header http.Header) string {
	for _, key := range []string{"X-Request-ID", "Request-ID"} {
		if value := header.Get(key); value != "" {
			return value
		}
	}
	return ""
}

type validationDetail struct {
	Loc  []any  `json:"loc,omitempty"`
	Msg  string `json:"msg,omitempty"`
	Type string `json:"type,omitempty"`
}

// DecodeAPIError creates a structured, bounded error from FastAPI 400
// ({"detail": "..."}) or 422 ({"detail": [...]}) payloads without echoing user
// prompt inputs.
func DecodeAPIError(
	providerName string,
	operation string,
	statusCode int,
	requestID string,
	raw []byte,
) error {
	apiErr := &provider.APIError{
		Provider:   providerName,
		Operation:  operation,
		StatusCode: statusCode,
		Message:    "upstream request failed",
		RequestID:  requestID,
	}

	var envelope struct {
		Detail json.RawMessage `json:"detail"`
		Error  struct {
			Message string          `json:"message"`
			Type    string          `json:"type"`
			Code    json.RawMessage `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return apiErr
	}

	if len(envelope.Detail) > 0 && string(envelope.Detail) != "null" {
		var detailText string
		if err := json.Unmarshal(envelope.Detail, &detailText); err == nil {
			if msg := boundMessage(detailText); msg != "" {
				apiErr.Message = msg
			}
			return apiErr
		}

		// FastAPI 422 validation errors return an array of objects that may
		// carry an "input" field with the caller's state; strip "input" by
		// decoding only loc/msg/type.
		var items []validationDetail
		if err := json.Unmarshal(envelope.Detail, &items); err == nil && len(items) > 0 {
			if msg := summarizeValidationDetails(items); msg != "" {
				apiErr.Message = boundMessage(msg)
			}
			if sanitized, err := json.Marshal(items); err == nil && len(sanitized) <= MAX_ERROR_DETAILS_BYTES {
				apiErr.Details = sanitized
			}
			return apiErr
		}
	}

	if msg := boundMessage(envelope.Error.Message); msg != "" {
		apiErr.Message = msg
		apiErr.Type = envelope.Error.Type
		apiErr.Code = scalarString(envelope.Error.Code)
	}
	return apiErr
}

func summarizeValidationDetails(items []validationDetail) string {
	parts := make([]string, 0, len(items))
	for _, item := range items {
		msg := strings.TrimSpace(item.Msg)
		loc := formatLoc(item.Loc)
		switch {
		case loc != "" && msg != "":
			parts = append(parts, loc+": "+msg)
		case msg != "":
			parts = append(parts, msg)
		}
	}
	return strings.Join(parts, "; ")
}

func formatLoc(loc []any) string {
	if len(loc) == 0 {
		return ""
	}
	parts := make([]string, 0, len(loc))
	for _, segment := range loc {
		parts = append(parts, fmt.Sprint(segment))
	}
	return strings.Join(parts, ".")
}

func scalarString(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return text
	}
	var number json.Number
	if err := json.Unmarshal(raw, &number); err == nil {
		return number.String()
	}
	return ""
}

func boundMessage(message string) string {
	message = strings.TrimSpace(message)
	runes := []rune(message)
	if len(runes) <= MAX_ERROR_MESSAGE_RUNES {
		return message
	}
	return string(runes[:MAX_ERROR_MESSAGE_RUNES])
}
