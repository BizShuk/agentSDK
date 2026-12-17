package provider_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/bizshuk/agentsdk/core"
	"github.com/bizshuk/agentsdk/provider"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type recordingDecider struct {
	seen  []core.Auth
	calls int
}

func (r *recordingDecider) Decide(
	_ context.Context,
	req provider.DecisionRequest,
) (provider.DecisionResult, error) {
	r.calls++
	r.seen = append(r.seen, req.Auth)
	return provider.DecisionResult{
		Model: "test-model",
		Answers: map[string]provider.Answer{
			"ok": {
				Type:       provider.QUESTION_TYPE_NOUL,
				Noul:       0.9,
				Confidence: 0.9,
			},
		},
	}, nil
}

func TestDecisionRequestValidate(t *testing.T) {
	t.Parallel()

	validChoice := provider.Question{
		Type:    provider.QUESTION_TYPE_CHOICE,
		Choices: map[string]string{"a": "option a", "b": "option b"},
	}
	validScore := provider.Question{
		Type:   provider.QUESTION_TYPE_SCORE,
		Levels: []string{"low", "high"},
	}
	validNoul := provider.Question{
		Type:         provider.QUESTION_TYPE_NOUL,
		Instructions: "Is it valid?",
	}

	tests := []struct {
		name    string
		req     provider.DecisionRequest
		wantErr string
	}{
		{
			name: "valid state with choice, score, noul",
			req: provider.DecisionRequest{
				State: "customer message",
				Questions: map[string]provider.Question{
					"dept":     validChoice,
					"severity": validScore,
					"urgent":   validNoul,
				},
			},
		},
		{
			name: "valid media without state",
			req: provider.DecisionRequest{
				Media: []provider.DecisionMedia{{
					Kind:     "image",
					Data:     []byte("png"),
					MIMEType: "image/png",
				}},
				Questions: map[string]provider.Question{"q1": validNoul},
			},
		},
		{
			name: "missing state and media",
			req: provider.DecisionRequest{
				State:     "   ",
				Questions: map[string]provider.Question{"q1": validNoul},
			},
			wantErr: "state or media is required",
		},
		{
			name: "empty questions map",
			req: provider.DecisionRequest{
				State:     "hello",
				Questions: map[string]provider.Question{},
			},
			wantErr: "at least one question",
		},
		{
			name: "bad question key with space",
			req: provider.DecisionRequest{
				State:     "hello",
				Questions: map[string]provider.Question{"bad key": validNoul},
			},
			wantErr: "must match",
		},
		{
			name: "bad question key too long",
			req: provider.DecisionRequest{
				State:     "hello",
				Questions: map[string]provider.Question{strings.Repeat("a", 65): validNoul},
			},
			wantErr: "must match",
		},
		{
			name: "choice with 1 option",
			req: provider.DecisionRequest{
				State: "hello",
				Questions: map[string]provider.Question{
					"dept": {
						Type:    provider.QUESTION_TYPE_CHOICE,
						Choices: map[string]string{"only": "one"},
					},
				},
			},
			wantErr: "2 to 255 options",
		},
		{
			name: "score with 1 level",
			req: provider.DecisionRequest{
				State: "hello",
				Questions: map[string]provider.Question{
					"severity": {
						Type:   provider.QUESTION_TYPE_SCORE,
						Levels: []string{"only"},
					},
				},
			},
			wantErr: "2 to 10 levels",
		},
		{
			name: "score with 11 levels",
			req: provider.DecisionRequest{
				State: "hello",
				Questions: map[string]provider.Question{
					"severity": {
						Type:   provider.QUESTION_TYPE_SCORE,
						Levels: []string{"0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "10"},
					},
				},
			},
			wantErr: "2 to 10 levels",
		},
		{
			name: "unsupported question type",
			req: provider.DecisionRequest{
				State: "hello",
				Questions: map[string]provider.Question{
					"other": {Type: "open"},
				},
			},
			wantErr: "unsupported question type",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := tt.req.Validate()
			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

func TestNormalizeAnswer(t *testing.T) {
	t.Parallel()

	t.Run("noul above half", func(t *testing.T) {
		got := provider.NormalizeAnswer(provider.Answer{
			Type: provider.QUESTION_TYPE_NOUL,
			Noul: 0.92,
		})
		assert.InDelta(t, 0.92, got.Confidence, 1e-9)
		assert.InDelta(t, 0.92, got.Probabilities["true"], 1e-9)
		assert.InDelta(t, 0.08, got.Probabilities["false"], 1e-9)
	})

	t.Run("noul below half", func(t *testing.T) {
		got := provider.NormalizeAnswer(provider.Answer{
			Type: provider.QUESTION_TYPE_NOUL,
			Noul: 0.0611,
		})
		assert.InDelta(t, 0.9389, got.Confidence, 1e-9)
		assert.InDelta(t, 0.0611, got.Probabilities["true"], 1e-9)
		assert.InDelta(t, 0.9389, got.Probabilities["false"], 1e-9)
	})

	t.Run("choice uses probability of chosen option", func(t *testing.T) {
		got := provider.NormalizeAnswer(provider.Answer{
			Type:          provider.QUESTION_TYPE_CHOICE,
			Choice:        "billing",
			Probabilities: map[string]float64{"billing": 0.9958, "other": 0.0035},
			Confidence:    0.50,
		})
		assert.InDelta(t, 0.9958, got.Confidence, 1e-9)
	})

	t.Run("score uses max probability", func(t *testing.T) {
		got := provider.NormalizeAnswer(provider.Answer{
			Type:          provider.QUESTION_TYPE_SCORE,
			Score:         1.8,
			Probabilities: map[string]float64{"0": 0.02, "1": 0.16, "2": 0.82},
			Confidence:    0.67,
		})
		assert.InDelta(t, 0.82, got.Confidence, 1e-9)
	})
}

func TestDeciderDecoratorResolvesOnEveryCall(t *testing.T) {
	recorder := &recordingDecider{}
	call := 0
	decider := provider.WithDeciderDecorator(
		"recording",
		recorder,
		func(context.Context) (core.Auth, error) {
			call++
			return core.Auth{Bearer: []string{"token-1", "token-2"}[call-1]}, nil
		},
	)

	for range 2 {
		_, err := decider.Decide(context.Background(), decisionFixture())
		require.NoError(t, err)
	}
	require.Len(t, recorder.seen, 2)
	assert.Equal(t, "token-1", recorder.seen[0].Bearer)
	assert.Equal(t, "token-2", recorder.seen[1].Bearer)
}

func TestExplicitDecisionAuthOutranksDecorator(t *testing.T) {
	recorder := &recordingDecider{}
	decider := provider.WithDeciderDecorator(
		"recording",
		recorder,
		func(context.Context) (core.Auth, error) {
			return core.Auth{
				Bearer:  "ambient",
				Headers: map[string]string{"X-Ambient": "yes"},
			}, nil
		},
	)

	req := decisionFixture()
	req.Auth = core.Auth{Bearer: "explicit"}
	_, err := decider.Decide(context.Background(), req)
	require.NoError(t, err)
	require.Len(t, recorder.seen, 1)
	assert.Equal(t, "explicit", recorder.seen[0].Bearer)
	assert.Equal(t, "yes", recorder.seen[0].Headers["X-Ambient"])
}

func TestNilDeciderDecoratorReturnsUnchanged(t *testing.T) {
	recorder := &recordingDecider{}
	assert.Same(t,
		provider.Decider(recorder),
		provider.WithDeciderDecorator("recording", recorder, nil))
}

func TestNewDeciderRejectsUnsupportedProvider(t *testing.T) {
	_, err := provider.NewDecider("ollama", provider.Options{
		LookupEnv: func(string) string { return "" },
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, provider.ErrUnsupportedCapability)

	var unsupported *provider.UnsupportedCapabilityError
	require.True(t, errors.As(err, &unsupported))
	assert.Equal(t, "ollama", unsupported.Provider)
	assert.Equal(t, provider.CAPABILITY_DECISION, unsupported.Capability)
}

func TestDecisionCapabilitiesRegistered(t *testing.T) {
	for _, name := range []string{"google", "typesafe", "laya"} {
		t.Run(name, func(t *testing.T) {
			entry, ok := provider.Lookup(name)
			require.True(t, ok)
			assert.True(t, entry.Supports(provider.CAPABILITY_DECISION))
			assert.Contains(t, entry.Capabilities(), provider.CAPABILITY_DECISION)
		})
	}
	for _, name := range []string{"ollama", "anthropic", "codex", "minimax", "grok", "elevenlabs", "funasr"} {
		t.Run(name, func(t *testing.T) {
			entry, ok := provider.Lookup(name)
			require.True(t, ok)
			assert.False(t, entry.Supports(provider.CAPABILITY_DECISION))
		})
	}
}

func decisionFixture() provider.DecisionRequest {
	return provider.DecisionRequest{
		State: "test input",
		Questions: map[string]provider.Question{
			"ok": {Type: provider.QUESTION_TYPE_NOUL, Instructions: "Is this ok?"},
		},
	}
}
