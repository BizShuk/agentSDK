package minimax

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bizshuk/agentsdk/core"
	"github.com/bizshuk/agentsdk/provider"
)

// Legacy Hailuo / S2V video (subscription plans). H3 stays on /v2.
// https://platform.minimax.io/docs/api-reference/video-generation-t2v

const (
	legacyVideoPromptLimit = 2000
	legacyVideoDuration    = 6
	legacyVideoResolution  = "768P"

	legacyVideoCreatePath = "/v1/video_generation"
	legacyVideoQueryPath  = "/v1/query/video_generation"
	legacyVideoFilePath   = "/v1/files/retrieve"
)

func legacyVideoModel(model string) bool {
	switch model {
	case "MiniMax-Hailuo-2.3", "MiniMax-Hailuo-2.3-Fast", "MiniMax-Hailuo-02",
		"T2V-01", "T2V-01-Director",
		"I2V-01", "I2V-01-live", "I2V-01-Director",
		"S2V-01":
		return true
	default:
		return false
	}
}

type legacyVideoRequest struct {
	Prompt           string               `json:"prompt"`
	Model            string               `json:"model"`
	Duration         int                  `json:"duration,omitempty"`
	Resolution       string               `json:"resolution,omitempty"`
	FirstFrameImage  string               `json:"first_frame_image,omitempty"`
	LastFrameImage   string               `json:"last_frame_image,omitempty"`
	SubjectReference []legacyVideoSubject `json:"subject_reference,omitempty"`
	CallbackURL      string               `json:"callback_url,omitempty"`
}

type legacyVideoSubject struct {
	Type  string   `json:"type"`
	Image []string `json:"image"`
}

type legacyVideoQuery struct {
	TaskID       string `json:"task_id"`
	Status       string `json:"status"`
	FileID       string `json:"file_id"`
	VideoWidth   int    `json:"video_width"`
	VideoHeight  int    `json:"video_height"`
	ErrorMessage string `json:"error_message"`
}

type legacyVideoFile struct {
	File struct {
		CreatedAt   int64  `json:"created_at"`
		DownloadURL string `json:"download_url"`
	} `json:"file"`
}

func (p *VideoProvider) createLegacyVideo(ctx context.Context, req provider.VideoRequest) (string, error) {
	if count := utf8.RuneCountInString(req.Prompt); count > legacyVideoPromptLimit {
		return "", fmt.Errorf("minimax video prompt has %d runes, exceeds v1 limit of %d", count, legacyVideoPromptLimit)
	}
	payload, err := legacyVideoPayload(req)
	if err != nil {
		return "", err
	}
	return p.startTask(ctx, req.Auth, "video create", legacyVideoCreatePath, payload)
}

func legacyVideoPayload(req provider.VideoRequest) (legacyVideoRequest, error) {
	if req.Ratio != "" || req.PromptExpansion != "" || req.GenerateAudio != nil {
		return legacyVideoRequest{}, fmt.Errorf("minimax video v1 does not accept ratio, generate_audio, or prompt_expansion; those belong to the H3 v2 API")
	}
	first, last, subjects, err := legacyVideoImages(req.Inputs)
	if err != nil {
		return legacyVideoRequest{}, err
	}
	payload := legacyVideoRequest{
		Prompt:      req.Prompt,
		Model:       req.Model,
		Duration:    orDefaultInt(req.Duration, legacyVideoDuration),
		Resolution:  orDefault(req.Resolution, legacyVideoResolution),
		CallbackURL: req.CallbackURL,
	}
	switch {
	case len(subjects) > 0:
		payload.SubjectReference = []legacyVideoSubject{{Type: "character", Image: subjects}}
	case last != "":
		payload.FirstFrameImage = first
		payload.LastFrameImage = last
	case first != "":
		payload.FirstFrameImage = first
	}
	return payload, nil
}

func legacyVideoImages(inputs []provider.VideoInput) (first, last string, subjects []string, err error) {
	for _, input := range inputs {
		if input.Kind != provider.VIDEO_INPUT_IMAGE {
			return "", "", nil, fmt.Errorf("minimax video v1 accepts image inputs only")
		}
		role := input.Role
		if role == "" {
			role = provider.VIDEO_ROLE_FIRST_FRAME
		}
		switch role {
		case provider.VIDEO_ROLE_FIRST_FRAME:
			if first != "" {
				return "", "", nil, fmt.Errorf("minimax video v1 accepts one first frame")
			}
			first = input.URL
		case provider.VIDEO_ROLE_LAST_FRAME:
			if last != "" {
				return "", "", nil, fmt.Errorf("minimax video v1 accepts one last frame")
			}
			last = input.URL
		case provider.VIDEO_ROLE_REFERENCE_IMAGE:
			subjects = append(subjects, input.URL)
		default:
			return "", "", nil, fmt.Errorf("minimax video v1 does not accept role %q", role)
		}
	}
	if last != "" && first == "" {
		return "", "", nil, fmt.Errorf("minimax video v1 last frame requires a first frame")
	}
	if len(subjects) > 0 && (first != "" || last != "") {
		return "", "", nil, fmt.Errorf("minimax video v1 cannot mix frame images with subject references")
	}
	return first, last, subjects, nil
}

// legacyVideoTask reads one Hailuo / S2V task. A succeeded task's file_id is
// resolved via /v1/files/retrieve so callers see the same URL and CreatedAt
// fields as v2, and video_height is formatted as Resolution (e.g. "768P").
// Model and Duration remain empty/zero because MiniMax's /v1/query/video_generation
// endpoint does not return them; CreatedAt is also zero until the task succeeds.
func (p *VideoProvider) legacyVideoTask(ctx context.Context, auth core.Auth, taskID string) (provider.VideoTask, error) {
	raw, err := p.rest.call(ctx, auth, "video query", http.MethodGet,
		legacyVideoQueryPath+"?"+url.Values{"task_id": {taskID}}.Encode(), maxVideoResponseBytes)
	if err != nil {
		return provider.VideoTask{}, err
	}
	var response legacyVideoQuery
	if err := json.Unmarshal(raw, &response); err != nil {
		return provider.VideoTask{}, fmt.Errorf("minimax video query: decode: %w", err)
	}
	task := provider.VideoTask{
		ID:     taskID,
		Type:   provider.VIDEO_TASK_GENERATION,
		Status: legacyVideoStatus(response.Status),
	}
	if response.TaskID != "" {
		task.ID = response.TaskID
	}
	if response.VideoHeight > 0 {
		task.Resolution = fmt.Sprintf("%dP", response.VideoHeight)
	}
	if task.Status == provider.VIDEO_STATUS_FAILED && response.ErrorMessage != "" {
		task.Error = &provider.VideoTaskError{Message: response.ErrorMessage}
	}
	if task.Status != provider.VIDEO_STATUS_SUCCEEDED {
		return task, nil
	}
	if response.FileID == "" {
		return provider.VideoTask{}, fmt.Errorf("minimax video: task %s succeeded without a file id", task.ID)
	}
	downloadURL, createdAt, err := p.legacyVideoFile(ctx, auth, response.FileID)
	if err != nil {
		return provider.VideoTask{}, err
	}
	task.URL = downloadURL
	if createdAt > 0 {
		task.CreatedAt = time.Unix(createdAt, 0).UTC()
	}
	return task, nil
}

func (p *VideoProvider) legacyVideoFile(ctx context.Context, auth core.Auth, fileID string) (string, int64, error) {
	raw, err := p.rest.call(ctx, auth, "video file", http.MethodGet,
		legacyVideoFilePath+"?"+url.Values{"file_id": {fileID}}.Encode(), maxVideoResponseBytes)
	if err != nil {
		return "", 0, err
	}
	var response legacyVideoFile
	if err := json.Unmarshal(raw, &response); err != nil {
		return "", 0, fmt.Errorf("minimax video file: decode: %w", err)
	}
	if response.File.DownloadURL == "" {
		return "", 0, fmt.Errorf("minimax video: file %s has no download URL", fileID)
	}
	return response.File.DownloadURL, response.File.CreatedAt, nil
}

func legacyVideoStatus(raw string) provider.VideoStatus {
	switch strings.ToLower(raw) {
	case "queueing":
		return provider.VIDEO_STATUS_QUEUED
	case "preparing", "processing":
		return provider.VIDEO_STATUS_RUNNING
	case "success":
		return provider.VIDEO_STATUS_SUCCEEDED
	case "fail", "failed":
		return provider.VIDEO_STATUS_FAILED
	default:
		return provider.VideoStatus(strings.ToLower(raw))
	}
}

func videoTaskMissing(err error) bool {
	var apiErr *provider.APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	if apiErr.StatusCode == http.StatusNotFound {
		return true
	}
	message := strings.ToLower(apiErr.Message)
	return strings.Contains(message, "invalid task_id") ||
		strings.Contains(message, "not found") ||
		strings.Contains(message, "does not exist")
}
