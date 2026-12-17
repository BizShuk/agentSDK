package typesafe

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/bizshuk/agentsdk/core"
	"github.com/bizshuk/agentsdk/provider"
	"github.com/bizshuk/agentsdk/provider/protocol/systemone"
)

const defaultRequestTimeout = 120 * time.Second

// DecisionProvider implements provider.Decider against TypeSafe's /v1/systemone
// endpoint.
type DecisionProvider struct {
	baseURL string
	model   string
	auth    core.Auth
	client  *http.Client
}

// NewDecider returns a TypeSafe decider from registry-resolved config.
func NewDecider(cfg provider.ResolvedConfig) (*DecisionProvider, error) {
	baseURL := strings.TrimSpace(cfg.BaseURL)
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		model = DefaultDecisionModel
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultRequestTimeout
	}
	return &DecisionProvider{
		baseURL: strings.TrimRight(baseURL, "/"),
		model:   model,
		auth:    cfg.Auth,
		client:  &http.Client{Timeout: timeout},
	}, nil
}

// Decide evaluates typed questions against text state via /v1/systemone.
func (p *DecisionProvider) Decide(
	ctx context.Context,
	req provider.DecisionRequest,
) (provider.DecisionResult, error) {
	payload, err := systemone.EncodeRequest(req, p.model)
	if err != nil {
		return provider.DecisionResult{}, err
	}
	httpReq, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		p.baseURL+systemone.SYSTEMONE_PATH,
		bytes.NewReader(payload),
	)
	if err != nil {
		return provider.DecisionResult{}, fmt.Errorf("typesafe: decide request: %w", err)
	}
	applyHeaders(httpReq, p.auth.Merge(req.Auth))

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return provider.DecisionResult{}, fmt.Errorf("typesafe: decide http: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode/100 != 2 {
		errBody, readErr := systemone.ReadErrorResponse(resp.Body)
		if readErr != nil {
			return provider.DecisionResult{}, fmt.Errorf("typesafe: decide: %w", readErr)
		}
		return provider.DecisionResult{}, systemone.DecodeAPIError(
			"typesafe",
			"decide",
			resp.StatusCode,
			systemone.RequestID(resp.Header),
			errBody,
		)
	}

	raw, err := systemone.ReadResponse(resp.Body)
	if err != nil {
		return provider.DecisionResult{}, fmt.Errorf("typesafe: decide: %w", err)
	}
	res, err := systemone.DecodeResponse(raw)
	if err != nil {
		return provider.DecisionResult{}, fmt.Errorf("typesafe: decide: %w", err)
	}
	if res.Model == "" {
		if m := strings.TrimSpace(req.Model); m != "" {
			res.Model = m
		} else {
			res.Model = p.model
		}
	}
	return res, nil
}

func applyHeaders(req *http.Request, auth core.Auth) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if token := auth.Token(); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for key, value := range auth.Headers {
		if value != "" {
			req.Header.Set(key, value)
		}
	}
}
