package provider

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/bizshuk/agentsdk/core"
)

// VideoInputKind is the media type of one non-text video input.
type VideoInputKind string

const (
	VIDEO_INPUT_IMAGE VideoInputKind = "image"
	VIDEO_INPUT_VIDEO VideoInputKind = "video"
	VIDEO_INPUT_AUDIO VideoInputKind = "audio"
)

// VideoRole says how the model uses one input. An empty role on a single
// image means first frame.
type VideoRole string

const (
	VIDEO_ROLE_FIRST_FRAME     VideoRole = "first_frame"
	VIDEO_ROLE_LAST_FRAME      VideoRole = "last_frame"
	VIDEO_ROLE_REFERENCE_IMAGE VideoRole = "reference_image"
	VIDEO_ROLE_REFERENCE_VIDEO VideoRole = "reference_video"
	VIDEO_ROLE_REFERENCE_AUDIO VideoRole = "reference_audio"
	// VIDEO_ROLE_BASE_VIDEO marks the source clip of a regeneration request.
	VIDEO_ROLE_BASE_VIDEO VideoRole = "base_video"
)

// VideoStatus is the lifecycle state of an asynchronous video task.
type VideoStatus string

const (
	VIDEO_STATUS_QUEUED    VideoStatus = "queued"
	VIDEO_STATUS_RUNNING   VideoStatus = "running"
	VIDEO_STATUS_SUCCEEDED VideoStatus = "succeeded"
	VIDEO_STATUS_FAILED    VideoStatus = "failed"
	VIDEO_STATUS_CANCELLED VideoStatus = "cancelled"
)

// Terminal reports whether the task will never change state again.
func (s VideoStatus) Terminal() bool {
	return s == VIDEO_STATUS_SUCCEEDED || s == VIDEO_STATUS_FAILED || s == VIDEO_STATUS_CANCELLED
}

// VideoTaskType distinguishes the three task producers.
type VideoTaskType string

const (
	VIDEO_TASK_GENERATION   VideoTaskType = "generation"
	VIDEO_TASK_PROMPT       VideoTaskType = "h3_context_ir"
	VIDEO_TASK_REGENERATION VideoTaskType = "regeneration"
)

// VideoGenerator is the optional provider capability for asynchronous video
// tasks: every create call returns a task ID that VideoTask polls.
// AwaitVideo and DownloadVideo build the blocking flow on top of it.
type VideoGenerator interface {
	// MaxPromptLength returns the provider's prompt limit in runes. Zero means
	// the provider does not publish a limit.
	MaxPromptLength() int
	// CreateVideo starts a text / image / reference to video task.
	CreateVideo(ctx context.Context, req VideoRequest) (string, error)
	// EnhanceVideoPrompt starts a task whose result is a structured prompt
	// (VideoTask.Prompt) instead of a video.
	EnhanceVideoPrompt(ctx context.Context, req VideoPromptRequest) (string, error)
	// RegenerateVideo starts a task that re-renders a finished clip at a
	// higher resolution.
	RegenerateVideo(ctx context.Context, req VideoRegenerateRequest) (string, error)
	VideoTask(ctx context.Context, req VideoTaskRequest) (VideoTask, error)
	ListVideoTasks(ctx context.Context, req VideoTaskListRequest) (VideoTaskPage, error)
	// DeleteVideoTask cancels a queued task or deletes a finished one.
	DeleteVideoTask(ctx context.Context, req VideoTaskRequest) (VideoTaskDeletion, error)
}

// VideoFactory builds a video generator from registry-resolved options.
type VideoFactory func(ResolvedConfig) (VideoGenerator, error)

// VideoInput is one image, video, or audio input referenced by URL (public
// URL, provider file reference, or data URI).
type VideoInput struct {
	Kind VideoInputKind `json:"kind"`
	Role VideoRole      `json:"role,omitempty"`
	URL  string         `json:"url"`
}

// VideoRequest creates one video. Empty optional fields let the provider
// apply its defaults.
type VideoRequest struct {
	Model      string       `json:"model,omitempty"`
	Prompt     string       `json:"prompt"`
	Inputs     []VideoInput `json:"inputs,omitempty"`
	Resolution string       `json:"resolution,omitempty"`
	Duration   int          `json:"duration,omitempty"`
	Ratio      string       `json:"ratio,omitempty"`
	// GenerateAudio nil keeps the provider default (audio on).
	GenerateAudio *bool `json:"generate_audio,omitempty"`
	// PromptExpansion is the provider's prompt-rewrite mode, when it has one.
	PromptExpansion string `json:"prompt_expansion,omitempty"`
	CallbackURL     string `json:"callback_url,omitempty"`

	// Auth overrides construction-time or decorated credentials for this call.
	Auth core.Auth `json:"auth,omitempty"`
}

// VideoPromptRequest asks for an enhanced prompt for a future video.
type VideoPromptRequest struct {
	Model       string       `json:"model,omitempty"`
	Prompt      string       `json:"prompt"`
	Inputs      []VideoInput `json:"inputs,omitempty"`
	Duration    int          `json:"duration,omitempty"`
	Ratio       string       `json:"ratio,omitempty"`
	CallbackURL string       `json:"callback_url,omitempty"`
	Auth        core.Auth    `json:"auth,omitempty"`
}

// VideoRegenerateRequest re-renders either a previous task (SourceTaskID) or
// an uploaded clip (an Inputs entry with VIDEO_ROLE_BASE_VIDEO plus the
// original prompt and references). Exactly one source is allowed.
type VideoRegenerateRequest struct {
	Model         string       `json:"model,omitempty"`
	SourceTaskID  string       `json:"source_task_id,omitempty"`
	Prompt        string       `json:"prompt,omitempty"`
	Inputs        []VideoInput `json:"inputs,omitempty"`
	Resolution    string       `json:"resolution,omitempty"`
	GenerateAudio *bool        `json:"generate_audio,omitempty"`
	Watermark     bool         `json:"watermark,omitempty"`
	CallbackURL   string       `json:"callback_url,omitempty"`
	Auth          core.Auth    `json:"auth,omitempty"`
}

// VideoTaskRequest addresses one task.
type VideoTaskRequest struct {
	TaskID string    `json:"task_id"`
	Auth   core.Auth `json:"auth,omitempty"`
}

// VideoTaskListRequest filters and pages the task list. Zero values mean no
// filter / provider default page.
type VideoTaskListRequest struct {
	Page     int           `json:"page,omitempty"`
	PageSize int           `json:"page_size,omitempty"`
	Status   VideoStatus   `json:"status,omitempty"`
	TaskIDs  []string      `json:"task_ids,omitempty"`
	Model    string        `json:"model,omitempty"`
	Type     VideoTaskType `json:"type,omitempty"`
	Auth     core.Auth     `json:"auth,omitempty"`
}

// VideoTaskError is the provider's terminal failure reason.
type VideoTaskError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// VideoUsage is the metered work of a finished task. Video tasks fill the
// seconds fields; prompt tasks fill the token fields.
type VideoUsage struct {
	TotalSeconds      float64 `json:"total_seconds,omitempty"`
	InputSeconds      float64 `json:"input_seconds,omitempty"`
	OutputSeconds     float64 `json:"output_seconds,omitempty"`
	InputImageCount   int     `json:"input_image_count,omitempty"`
	InputAudioSeconds float64 `json:"input_audio_seconds,omitempty"`
	TotalTokens       int     `json:"total_tokens,omitempty"`
	PromptTokens      int     `json:"prompt_tokens,omitempty"`
	CompletionTokens  int     `json:"completion_tokens,omitempty"`
}

// VideoTask is the provider-neutral view of one asynchronous task.
type VideoTask struct {
	ID         string          `json:"id"`
	Model      string          `json:"model"`
	Type       VideoTaskType   `json:"type"`
	Status     VideoStatus     `json:"status"`
	Error      *VideoTaskError `json:"error,omitempty"`
	CreatedAt  time.Time       `json:"created_at"`
	UpdatedAt  time.Time       `json:"updated_at"`
	Resolution string          `json:"resolution,omitempty"`
	Duration   int             `json:"duration,omitempty"`
	Ratio      string          `json:"ratio,omitempty"`
	// URL is the time-limited download link of a succeeded video task.
	URL string `json:"url,omitempty"`
	// Prompt is the result of a succeeded prompt task.
	Prompt string     `json:"prompt,omitempty"`
	Usage  VideoUsage `json:"usage,omitempty"`
}

// VideoTaskPage is one page of ListVideoTasks.
type VideoTaskPage struct {
	Items []VideoTask `json:"items"`
	Total int         `json:"total"`
}

// VideoTaskDeletion reports what DeleteVideoTask did: "cancelled" for a
// queued task, "deleted" for a finished one.
type VideoTaskDeletion struct {
	TaskID string `json:"task_id"`
	Action string `json:"action"`
}

// Validate checks provider-independent create invariants.
func (r VideoRequest) Validate() error {
	if strings.TrimSpace(r.Prompt) == "" {
		return fmt.Errorf("video prompt is required")
	}
	if r.Duration < 0 {
		return fmt.Errorf("video duration must not be negative")
	}
	return validateVideoInputs(r.Inputs, false)
}

// Validate checks provider-independent prompt-task invariants.
func (r VideoPromptRequest) Validate() error {
	if strings.TrimSpace(r.Prompt) == "" {
		return fmt.Errorf("video prompt is required")
	}
	if r.Duration < 0 {
		return fmt.Errorf("video duration must not be negative")
	}
	return validateVideoInputs(r.Inputs, false)
}

// Validate enforces the exactly-one-source rule.
func (r VideoRegenerateRequest) Validate() error {
	bases := 0
	for _, input := range r.Inputs {
		if input.Role == VIDEO_ROLE_BASE_VIDEO {
			bases++
		}
	}
	hasTask := strings.TrimSpace(r.SourceTaskID) != ""
	switch {
	case hasTask && (len(r.Inputs) > 0 || strings.TrimSpace(r.Prompt) != ""):
		return fmt.Errorf("video regeneration takes either a source task or a base video, not both")
	case !hasTask && bases != 1:
		return fmt.Errorf("video regeneration needs a source task or exactly one base video")
	case !hasTask && strings.TrimSpace(r.Prompt) == "":
		return fmt.Errorf("video regeneration from a base video needs the original prompt")
	}
	return validateVideoInputs(r.Inputs, true)
}

// Validate requires a task ID.
func (r VideoTaskRequest) Validate() error {
	if strings.TrimSpace(r.TaskID) == "" {
		return fmt.Errorf("video task id is required")
	}
	return nil
}

func validateVideoInputs(inputs []VideoInput, allowBase bool) error {
	frames, references := false, false
	for i, input := range inputs {
		if strings.TrimSpace(input.URL) == "" {
			return fmt.Errorf("video input %d: url is required", i)
		}
		switch input.Kind {
		case VIDEO_INPUT_IMAGE, VIDEO_INPUT_VIDEO, VIDEO_INPUT_AUDIO:
		default:
			return fmt.Errorf("video input %d: unsupported kind %q", i, input.Kind)
		}
		switch input.Role {
		case "", VIDEO_ROLE_FIRST_FRAME, VIDEO_ROLE_LAST_FRAME:
			if input.Kind != VIDEO_INPUT_IMAGE {
				return fmt.Errorf("video input %d: frame role needs an image", i)
			}
			frames = true
		case VIDEO_ROLE_REFERENCE_IMAGE, VIDEO_ROLE_REFERENCE_VIDEO, VIDEO_ROLE_REFERENCE_AUDIO:
			references = true
		case VIDEO_ROLE_BASE_VIDEO:
			if !allowBase || input.Kind != VIDEO_INPUT_VIDEO {
				return fmt.Errorf("video input %d: base_video role is only for a regeneration video", i)
			}
		default:
			return fmt.Errorf("video input %d: unsupported role %q", i, input.Role)
		}
	}
	if frames && references {
		return fmt.Errorf("video frame inputs and reference inputs cannot be mixed")
	}
	return nil
}

type decoratedVideo struct {
	generator VideoGenerator
	name      string
	decorate  Decorator
}

func (d *decoratedVideo) auth(ctx context.Context, auth core.Auth) (core.Auth, error) {
	return resolveRequestAuth(ctx, d.name, d.decorate, auth)
}

func (d *decoratedVideo) MaxPromptLength() int {
	return d.generator.MaxPromptLength()
}

func (d *decoratedVideo) CreateVideo(ctx context.Context, req VideoRequest) (string, error) {
	auth, err := d.auth(ctx, req.Auth)
	if err != nil {
		return "", err
	}
	req.Auth = auth
	return d.generator.CreateVideo(ctx, req)
}

func (d *decoratedVideo) EnhanceVideoPrompt(ctx context.Context, req VideoPromptRequest) (string, error) {
	auth, err := d.auth(ctx, req.Auth)
	if err != nil {
		return "", err
	}
	req.Auth = auth
	return d.generator.EnhanceVideoPrompt(ctx, req)
}

func (d *decoratedVideo) RegenerateVideo(ctx context.Context, req VideoRegenerateRequest) (string, error) {
	auth, err := d.auth(ctx, req.Auth)
	if err != nil {
		return "", err
	}
	req.Auth = auth
	return d.generator.RegenerateVideo(ctx, req)
}

func (d *decoratedVideo) VideoTask(ctx context.Context, req VideoTaskRequest) (VideoTask, error) {
	auth, err := d.auth(ctx, req.Auth)
	if err != nil {
		return VideoTask{}, err
	}
	req.Auth = auth
	return d.generator.VideoTask(ctx, req)
}

func (d *decoratedVideo) ListVideoTasks(ctx context.Context, req VideoTaskListRequest) (VideoTaskPage, error) {
	auth, err := d.auth(ctx, req.Auth)
	if err != nil {
		return VideoTaskPage{}, err
	}
	req.Auth = auth
	return d.generator.ListVideoTasks(ctx, req)
}

func (d *decoratedVideo) DeleteVideoTask(ctx context.Context, req VideoTaskRequest) (VideoTaskDeletion, error) {
	auth, err := d.auth(ctx, req.Auth)
	if err != nil {
		return VideoTaskDeletion{}, err
	}
	req.Auth = auth
	return d.generator.DeleteVideoTask(ctx, req)
}

// WithVideoDecorator returns a video generator that resolves credentials
// before every outbound request. A nil decorator returns generator unchanged.
func WithVideoDecorator(
	name string,
	generator VideoGenerator,
	decorator Decorator,
) VideoGenerator {
	if decorator == nil || generator == nil {
		return generator
	}
	return &decoratedVideo{
		generator: generator,
		name:      name,
		decorate:  decorator,
	}
}
