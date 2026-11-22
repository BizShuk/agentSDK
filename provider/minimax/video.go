package minimax

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/bizshuk/agentsdk/core"
	"github.com/bizshuk/agentsdk/provider"
)

const (
	videoPromptLimit           = 7000
	defaultVideoRequestTimeout = 60 * time.Second
	maxVideoResponseBytes      = 1 << 20

	defaultVideoModel           = "MiniMax-H3"
	defaultVideoResolution      = "768P"
	defaultVideoDuration        = 5
	defaultVideoTextRatio       = "16:9"
	defaultVideoRegenResolution = "2K"

	videoCreatePath     = "/v2/video_generation"
	videoPromptPath     = "/v2/h3_context_ir"
	videoRegeneratePath = "/v2/video_regeneration"
	videoQueryPath      = "/v2/query/video_generation"
)

// VideoProvider implements provider.VideoGenerator against the MiniMax
// video v2 task API (MiniMax-H3 family).
type VideoProvider struct {
	auth core.Auth
	rest restClient
}

// NewVideo returns a MiniMax video generator from registry-resolved config.
func NewVideo(cfg provider.ResolvedConfig) (*VideoProvider, error) {
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultVideoBaseURL
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultVideoRequestTimeout
	}
	return &VideoProvider{
		auth: cfg.Auth,
		rest: restClient{baseURL: accountBaseURL(cfg.BaseURL), client: &http.Client{Timeout: timeout}},
	}, nil
}

// MaxPromptLength returns MiniMax's documented text item ceiling in runes.
func (*VideoProvider) MaxPromptLength() int {
	return videoPromptLimit
}

// CreateVideo starts one video task. Hailuo / S2V models use the legacy
// /v1/video_generation API (subscription plans). Every other model, including
// the empty default, uses the H3 /v2 API.
func (p *VideoProvider) CreateVideo(ctx context.Context, req provider.VideoRequest) (string, error) {
	if err := req.Validate(); err != nil {
		return "", err
	}
	if legacyVideoModel(req.Model) {
		return p.createLegacyVideo(ctx, req)
	}
	if err := p.checkPrompt(req.Prompt); err != nil {
		return "", err
	}
	payload := videoCreateRequest{
		Model:         orDefault(req.Model, defaultVideoModel),
		Content:       videoContent(req.Prompt, req.Inputs),
		Resolution:    orDefault(req.Resolution, defaultVideoResolution),
		Duration:      orDefaultInt(req.Duration, defaultVideoDuration),
		Ratio:         videoRatio(req.Ratio, req.Inputs),
		GenerateAudio: req.GenerateAudio,
		CallbackURL:   req.CallbackURL,
	}
	if req.PromptExpansion != "" {
		payload.Extra = &videoExtra{PromptExpansionMode: req.PromptExpansion}
	}
	return p.startTask(ctx, req.Auth, "video create", videoCreatePath, payload)
}

// EnhanceVideoPrompt starts one /v2/h3_context_ir task.
func (p *VideoProvider) EnhanceVideoPrompt(ctx context.Context, req provider.VideoPromptRequest) (string, error) {
	if legacyVideoModel(req.Model) {
		return "", fmt.Errorf("minimax video v1 does not support prompt enhancement")
	}
	if err := req.Validate(); err != nil {
		return "", err
	}
	if err := p.checkPrompt(req.Prompt); err != nil {
		return "", err
	}
	payload := videoPromptRequest{
		Model:       orDefault(req.Model, defaultVideoModel),
		Content:     videoContent(req.Prompt, req.Inputs),
		Duration:    orDefaultInt(req.Duration, defaultVideoDuration),
		Ratio:       videoRatio(req.Ratio, req.Inputs),
		CallbackURL: req.CallbackURL,
	}
	return p.startTask(ctx, req.Auth, "video prompt", videoPromptPath, payload)
}

// RegenerateVideo starts one /v2/video_regeneration task. The regeneration
// prompt is the final model prompt of the source clip, so it is bounded by
// the endpoint's own 40000-character limit rather than MaxPromptLength.
func (p *VideoProvider) RegenerateVideo(ctx context.Context, req provider.VideoRegenerateRequest) (string, error) {
	if legacyVideoModel(req.Model) {
		return "", fmt.Errorf("minimax video v1 does not support regeneration")
	}
	if err := req.Validate(); err != nil {
		return "", err
	}
	payload := videoRegenerateRequest{
		Model:         orDefault(req.Model, defaultVideoModel),
		SourceTaskID:  req.SourceTaskID,
		Resolution:    orDefault(req.Resolution, defaultVideoRegenResolution),
		GenerateAudio: req.GenerateAudio,
		AIGCWatermark: req.Watermark,
		CallbackURL:   req.CallbackURL,
	}
	if req.SourceTaskID == "" {
		payload.Content = videoContent(req.Prompt, req.Inputs)
	}
	return p.startTask(ctx, req.Auth, "video regenerate", videoRegeneratePath, payload)
}

// VideoTask queries one task.
func (p *VideoProvider) VideoTask(ctx context.Context, req provider.VideoTaskRequest) (provider.VideoTask, error) {
	if err := req.Validate(); err != nil {
		return provider.VideoTask{}, err
	}
	auth, err := p.credential(req.Auth)
	if err != nil {
		return provider.VideoTask{}, err
	}
	raw, err := p.rest.call(ctx, auth, "video query", http.MethodGet,
		videoQueryPath+"/"+url.PathEscape(req.TaskID), maxVideoResponseBytes)
	if err != nil {
		if videoTaskMissing(err) {
			return p.legacyVideoTask(ctx, auth, req.TaskID)
		}
		return provider.VideoTask{}, err
	}
	return decodeVideoTask(raw)
}

// ListVideoTasks pages the last 7 days of tasks.
func (p *VideoProvider) ListVideoTasks(ctx context.Context, req provider.VideoTaskListRequest) (provider.VideoTaskPage, error) {
	if legacyVideoModel(req.Model) {
		return provider.VideoTaskPage{}, fmt.Errorf("minimax video v1 does not support listing tasks; query by task id")
	}
	auth, err := p.credential(req.Auth)
	if err != nil {
		return provider.VideoTaskPage{}, err
	}
	query := url.Values{}
	if req.Page > 0 {
		query.Set("page_num", strconv.Itoa(req.Page))
	}
	if req.PageSize > 0 {
		query.Set("page_size", strconv.Itoa(req.PageSize))
	}
	if req.Status != "" {
		query.Set("filter.status", string(req.Status))
	}
	for _, id := range req.TaskIDs {
		query.Add("filter.task_ids", id)
	}
	if req.Model != "" {
		query.Set("filter.model", req.Model)
	}
	if req.Type != "" {
		query.Set("filter.task_type", string(req.Type))
	}
	path := videoQueryPath
	if encoded := query.Encode(); encoded != "" {
		path += "?" + encoded
	}
	raw, err := p.rest.call(ctx, auth, "video list", http.MethodGet, path, maxVideoResponseBytes)
	if err != nil {
		return provider.VideoTaskPage{}, err
	}
	var response videoListResponse
	if err := json.Unmarshal(raw, &response); err != nil {
		return provider.VideoTaskPage{}, fmt.Errorf("minimax video list: decode: %w", err)
	}
	page := provider.VideoTaskPage{Items: make([]provider.VideoTask, 0, len(response.Items)), Total: response.Total}
	for _, item := range response.Items {
		page.Items = append(page.Items, item.toProvider())
	}
	return page, nil
}

// DeleteVideoTask cancels a queued task or deletes a finished one.
func (p *VideoProvider) DeleteVideoTask(ctx context.Context, req provider.VideoTaskRequest) (provider.VideoTaskDeletion, error) {
	if err := req.Validate(); err != nil {
		return provider.VideoTaskDeletion{}, err
	}
	auth, err := p.credential(req.Auth)
	if err != nil {
		return provider.VideoTaskDeletion{}, err
	}
	raw, err := p.rest.call(ctx, auth, "video delete", http.MethodDelete,
		videoCreatePath+"/"+url.PathEscape(req.TaskID), maxVideoResponseBytes)
	if err != nil {
		return provider.VideoTaskDeletion{}, err
	}
	var response videoDeleteResponse
	if err := json.Unmarshal(raw, &response); err != nil {
		return provider.VideoTaskDeletion{}, fmt.Errorf("minimax video delete: decode: %w", err)
	}
	return provider.VideoTaskDeletion{TaskID: response.TaskID, Action: response.Action}, nil
}

func (p *VideoProvider) startTask(ctx context.Context, requestAuth core.Auth, operation, path string, payload any) (string, error) {
	auth, err := p.credential(requestAuth)
	if err != nil {
		return "", err
	}
	raw, err := p.rest.postJSON(ctx, auth, operation, path, payload, maxVideoResponseBytes)
	if err != nil {
		return "", err
	}
	var response videoTaskIDResponse
	if err := json.Unmarshal(raw, &response); err != nil {
		return "", fmt.Errorf("minimax %s: decode: %w", operation, err)
	}
	if response.TaskID == "" {
		return "", fmt.Errorf("minimax %s: empty task id", operation)
	}
	return response.TaskID, nil
}

func (p *VideoProvider) credential(requestAuth core.Auth) (core.Auth, error) {
	auth := p.auth.Merge(requestAuth)
	if auth.Token() == "" {
		return core.Auth{}, fmt.Errorf("minimax video credential is required")
	}
	return auth, nil
}

func (p *VideoProvider) checkPrompt(prompt string) error {
	if count := utf8.RuneCountInString(prompt); count > p.MaxPromptLength() {
		return fmt.Errorf("minimax video prompt has %d runes, exceeds limit of %d", count, p.MaxPromptLength())
	}
	return nil
}

// videoRatio fills the one mandatory case: text-only requests cannot use the
// adaptive default, so they fall back to 16:9.
func videoRatio(ratio string, inputs []provider.VideoInput) string {
	if ratio == "" && len(inputs) == 0 {
		return defaultVideoTextRatio
	}
	return ratio
}

func orDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func orDefaultInt(value, fallback int) int {
	if value == 0 {
		return fallback
	}
	return value
}
