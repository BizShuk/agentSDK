package provider

import (
	"context"
	"fmt"
	"maps"
	"math"
	"regexp"
	"strings"

	"github.com/bizshuk/agentsdk/core"
)

// Decider is the optional provider capability for external typed
// classification models (System 1 models: Gemini Decision, TypeSafe Jev,
// Laya). It is distinct from reasoning.DecisionRule / core.Decide, which own
// the agent planning FSM.
type Decider interface {
	Decide(ctx context.Context, req DecisionRequest) (DecisionResult, error)
}

// DeciderFactory builds a decider from registry-resolved options.
type DeciderFactory func(ResolvedConfig) (Decider, error)

// QuestionType names one typed classification primitive.
type QuestionType string

const (
	QUESTION_TYPE_CHOICE QuestionType = "choice"
	QUESTION_TYPE_SCORE  QuestionType = "score"
	QUESTION_TYPE_NOUL   QuestionType = "noul"
)

const (
	minChoiceOptions = 2
	maxChoiceOptions = 255
	minScoreLevels   = 2
	maxScoreLevels   = 10
)

var decisionQuestionKeyPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// DecisionRequest is the provider-neutral input to a decision model API.
// Empty Model leaves model selection to the adapter default (for Laya, server
// auto-routing).
type DecisionRequest struct {
	Model     string              `json:"model,omitempty"`
	State     string              `json:"state,omitempty"`
	Media     []DecisionMedia     `json:"media,omitempty"`
	Questions map[string]Question `json:"questions"`
	Auth      core.Auth           `json:"auth,omitempty"`
}

// DecisionMedia carries one optional multimodal input block (supported by Google).
type DecisionMedia struct {
	Kind     string `json:"kind,omitempty"`
	Data     []byte `json:"data,omitempty"`
	URI      string `json:"uri,omitempty"`
	MIMEType string `json:"mime_type,omitempty"`
}

// Question defines one typed decision question.
type Question struct {
	Type         QuestionType      `json:"type"`
	Instructions string            `json:"instructions,omitempty"`
	Choices      map[string]string `json:"choices,omitempty"`
	Levels       []string          `json:"levels,omitempty"`
	True         string            `json:"true,omitempty"`
	False        string            `json:"false,omitempty"`
}

// Answer is the canonical folded answer for one question. Confidence is always
// computed by the SDK as the probability of the reported answer.
type Answer struct {
	Type          QuestionType       `json:"type"`
	Choice        string             `json:"choice,omitempty"`
	Score         float64            `json:"score,omitempty"`
	Noul          float64            `json:"noul,omitempty"`
	Probabilities map[string]float64 `json:"probabilities,omitempty"`
	Legend        map[string]string  `json:"legend,omitempty"`
	Confidence    float64            `json:"confidence"`
}

// DecisionUsage records token work consumed by a decision pass.
type DecisionUsage struct {
	InputTokens int64 `json:"input_tokens,omitempty"`
}

// DecisionResult is the folded response from one decision request.
type DecisionResult struct {
	Model   string            `json:"model,omitempty"`
	Answers map[string]Answer `json:"answers"`
	Usage   DecisionUsage     `json:"usage,omitempty"`
	Cost    core.Cost         `json:"cost"`
}

// Validate checks provider-independent decision request invariants.
func (r DecisionRequest) Validate() error {
	if strings.TrimSpace(r.State) == "" && len(r.Media) == 0 {
		return fmt.Errorf("decision state or media is required")
	}
	for i, media := range r.Media {
		if err := media.Validate(); err != nil {
			return fmt.Errorf("decision media[%d]: %w", i, err)
		}
	}
	if len(r.Questions) == 0 {
		return fmt.Errorf("decision requires at least one question")
	}
	for key, q := range r.Questions {
		if !decisionQuestionKeyPattern.MatchString(key) {
			return fmt.Errorf("decision question key %q must match ^[A-Za-z0-9_-]{1,64}$", key)
		}
		if err := q.Validate(); err != nil {
			return fmt.Errorf("decision question %q: %w", key, err)
		}
	}
	return nil
}

// Validate checks one multimodal input block.
func (m DecisionMedia) Validate() error {
	hasData := len(m.Data) > 0
	hasURI := strings.TrimSpace(m.URI) != ""
	switch {
	case !hasData && !hasURI:
		return fmt.Errorf("data or uri is required")
	case hasData && hasURI:
		return fmt.Errorf("data and uri are mutually exclusive")
	}
	if hasData && strings.TrimSpace(m.MIMEType) == "" {
		return fmt.Errorf("mime_type is required when data is provided")
	}
	return nil
}

// Validate checks one question's type-specific invariants.
func (q Question) Validate() error {
	switch q.Type {
	case QUESTION_TYPE_CHOICE:
		if len(q.Choices) < minChoiceOptions || len(q.Choices) > maxChoiceOptions {
			return fmt.Errorf("choice requires %d to %d options (got %d)",
				minChoiceOptions, maxChoiceOptions, len(q.Choices))
		}
		for option := range q.Choices {
			if strings.TrimSpace(option) == "" {
				return fmt.Errorf("choice option key must not be empty")
			}
		}
	case QUESTION_TYPE_SCORE:
		if len(q.Levels) < minScoreLevels || len(q.Levels) > maxScoreLevels {
			return fmt.Errorf("score requires %d to %d levels (got %d)",
				minScoreLevels, maxScoreLevels, len(q.Levels))
		}
	case QUESTION_TYPE_NOUL:
		// Optional True/False descriptions; Instructions may carry the prompt.
	default:
		return fmt.Errorf("unsupported question type %q", q.Type)
	}
	return nil
}

// NormalizeAnswer populates canonical Probabilities (for noul) and computes
// Confidence as the probability of the reported answer so confidence gates
// remain comparable across providers.
func NormalizeAnswer(a Answer) Answer {
	out := a
	if len(a.Probabilities) > 0 {
		out.Probabilities = maps.Clone(a.Probabilities)
	}
	if len(a.Legend) > 0 {
		out.Legend = maps.Clone(a.Legend)
	}
	switch out.Type {
	case QUESTION_TYPE_NOUL:
		if len(out.Probabilities) == 0 {
			falseProb := math.Max(0, 1-out.Noul)
			out.Probabilities = map[string]float64{
				"true":  out.Noul,
				"false": falseProb,
			}
		}
		out.Confidence = math.Max(out.Noul, 1-out.Noul)
	case QUESTION_TYPE_CHOICE:
		out.Confidence = out.Probabilities[out.Choice]
	case QUESTION_TYPE_SCORE:
		var maxProb float64
		for _, p := range out.Probabilities {
			if p > maxProb {
				maxProb = p
			}
		}
		out.Confidence = maxProb
	}
	return out
}

type decoratedDecider struct {
	decider  Decider
	name     string
	decorate Decorator
}

func (d *decoratedDecider) Decide(
	ctx context.Context,
	req DecisionRequest,
) (DecisionResult, error) {
	auth, err := resolveRequestAuth(ctx, d.name, d.decorate, req.Auth)
	if err != nil {
		return DecisionResult{}, err
	}
	req.Auth = auth
	return d.decider.Decide(ctx, req)
}

type decoratedDeciderModelLister struct {
	*decoratedDecider
	lister ModelLister
}

func (d *decoratedDeciderModelLister) ListModels(ctx context.Context) ([]ModelSpec, error) {
	return d.lister.ListModels(ctx)
}

// WithDeciderDecorator returns a decider that resolves credentials before every
// outbound request. A nil decorator returns decider unchanged. An inner
// ModelLister survives the wrap so live catalog discovery keeps working.
func WithDeciderDecorator(
	name string,
	decider Decider,
	decorator Decorator,
) Decider {
	if decorator == nil || decider == nil {
		return decider
	}
	decorated := &decoratedDecider{
		decider:  decider,
		name:     name,
		decorate: decorator,
	}
	if lister, ok := decider.(ModelLister); ok {
		return &decoratedDeciderModelLister{
			decoratedDecider: decorated,
			lister:           lister,
		}
	}
	return decorated
}
