package minimax

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/bizshuk/agentsdk/provider"
)

// video_dto.go mirrors the MiniMax video v2 wire shapes
// (/v2/video_generation, /v2/h3_context_ir, /v2/video_regeneration,
// /v2/query/video_generation) and converts them to provider types.

type videoURL struct {
	URL string `json:"url"`
}

type videoContentItem struct {
	Type     string    `json:"type"`
	Role     string    `json:"role,omitempty"`
	Text     string    `json:"text,omitempty"`
	ImageURL *videoURL `json:"image_url,omitempty"`
	VideoURL *videoURL `json:"video_url,omitempty"`
	AudioURL *videoURL `json:"audio_url,omitempty"`
}

type videoExtra struct {
	PromptExpansionMode string `json:"prompt_expansion_mode,omitempty"`
}

type videoCreateRequest struct {
	Model         string             `json:"model"`
	Content       []videoContentItem `json:"content"`
	Resolution    string             `json:"resolution"`
	Duration      int                `json:"duration"`
	Ratio         string             `json:"ratio,omitempty"`
	GenerateAudio *bool              `json:"generate_audio,omitempty"`
	Extra         *videoExtra        `json:"extra,omitempty"`
	CallbackURL   string             `json:"callback_url,omitempty"`
}

type videoPromptRequest struct {
	Model       string             `json:"model"`
	Content     []videoContentItem `json:"content"`
	Duration    int                `json:"duration"`
	Ratio       string             `json:"ratio,omitempty"`
	CallbackURL string             `json:"callback_url,omitempty"`
}

type videoRegenerateRequest struct {
	Model         string             `json:"model"`
	SourceTaskID  string             `json:"source_task_id,omitempty"`
	Content       []videoContentItem `json:"content,omitempty"`
	Resolution    string             `json:"resolution"`
	GenerateAudio *bool              `json:"generate_audio,omitempty"`
	AIGCWatermark bool               `json:"aigc_watermark,omitempty"`
	CallbackURL   string             `json:"callback_url,omitempty"`
}

type videoTaskIDResponse struct {
	TaskID string `json:"task_id"`
}

type videoTaskWire struct {
	ID       string `json:"id"`
	Model    string `json:"model"`
	Status   string `json:"status"`
	TaskType string `json:"task_type"`
	Error    *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
	CreatedAt  int64  `json:"created_at"`
	UpdatedAt  int64  `json:"updated_at"`
	Resolution string `json:"resolution"`
	Duration   int    `json:"duration"`
	Ratio      string `json:"ratio"`
	Content    *struct {
		URL    string `json:"url"`
		Prompt string `json:"prompt"`
	} `json:"content,omitempty"`
	Usage provider.VideoUsage `json:"usage"`
}

type videoListResponse struct {
	Items []videoTaskWire `json:"items"`
	Total int             `json:"total"`
}

type videoDeleteResponse struct {
	TaskID string `json:"task_id"`
	Action string `json:"action"`
}

// videoContent turns prompt + inputs into the content array; text goes first.
func videoContent(prompt string, inputs []provider.VideoInput) []videoContentItem {
	items := make([]videoContentItem, 0, len(inputs)+1)
	if prompt != "" {
		items = append(items, videoContentItem{Type: "text", Text: prompt})
	}
	for _, input := range inputs {
		item := videoContentItem{Role: string(input.Role)}
		ref := &videoURL{URL: input.URL}
		switch input.Kind {
		case provider.VIDEO_INPUT_IMAGE:
			item.Type, item.ImageURL = "image_url", ref
		case provider.VIDEO_INPUT_VIDEO:
			item.Type, item.VideoURL = "video_url", ref
		case provider.VIDEO_INPUT_AUDIO:
			item.Type, item.AudioURL = "audio_url", ref
		}
		items = append(items, item)
	}
	return items
}

// decodeVideoTask accepts both the default {"task":{...}} wrapper and the
// flat shape a task created with response_format=flat returns.
func decodeVideoTask(raw []byte) (provider.VideoTask, error) {
	var wrapped struct {
		Task *videoTaskWire `json:"task"`
	}
	if err := json.Unmarshal(raw, &wrapped); err != nil {
		return provider.VideoTask{}, fmt.Errorf("minimax video: decode task: %w", err)
	}
	if wrapped.Task != nil {
		return wrapped.Task.toProvider(), nil
	}
	var flat videoTaskWire
	if err := json.Unmarshal(raw, &flat); err != nil {
		return provider.VideoTask{}, fmt.Errorf("minimax video: decode task: %w", err)
	}
	if flat.ID == "" {
		return provider.VideoTask{}, fmt.Errorf("minimax video: task response has no id")
	}
	return flat.toProvider(), nil
}

func (w videoTaskWire) toProvider() provider.VideoTask {
	task := provider.VideoTask{
		ID:         w.ID,
		Model:      w.Model,
		Type:       provider.VideoTaskType(w.TaskType),
		Status:     provider.VideoStatus(w.Status),
		Resolution: w.Resolution,
		Duration:   w.Duration,
		Ratio:      w.Ratio,
		Usage:      w.Usage,
	}
	if w.CreatedAt > 0 {
		task.CreatedAt = time.Unix(w.CreatedAt, 0).UTC()
	}
	if w.UpdatedAt > 0 {
		task.UpdatedAt = time.Unix(w.UpdatedAt, 0).UTC()
	}
	if w.Error != nil {
		task.Error = &provider.VideoTaskError{Code: w.Error.Code, Message: w.Error.Message}
	}
	if w.Content != nil {
		task.URL, task.Prompt = w.Content.URL, w.Content.Prompt
	}
	return task
}
