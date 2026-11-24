package minimax_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/bizshuk/agentsdk/core"
	"github.com/bizshuk/agentsdk/provider"
	"github.com/bizshuk/agentsdk/provider/minimax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type videoCall struct {
	Method string
	Path   string
	Query  string
	Auth   string
	Body   map[string]any
}

// newVideoServer records every call and answers with the canned body for
// "METHOD path"; anything else gets a v2 error envelope.
func newVideoServer(t *testing.T, replies map[string]string) (*minimax.VideoProvider, *[]videoCall) {
	t.Helper()
	calls := &[]videoCall{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := videoCall{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Auth: r.Header.Get("Authorization")}
		if raw, _ := io.ReadAll(r.Body); len(raw) > 0 {
			require.NoError(t, json.Unmarshal(raw, &call.Body))
		}
		*calls = append(*calls, call)
		reply, ok := replies[r.Method+" "+r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"type":"error","error":{"type":"bad_request_error","message":"invalid params, content must include a non-empty text item (2013)","http_code":"400"},"request_id":"req-1"}`))
			return
		}
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(server.Close)
	generator, err := minimax.NewVideo(provider.ResolvedConfig{
		BaseURL: server.URL + "/anthropic",
		Auth:    core.Auth{Bearer: "construct"},
	})
	require.NoError(t, err)
	return generator, calls
}

func TestCreateVideoTextAppliesDefaults(t *testing.T) {
	generator, calls := newVideoServer(t, map[string]string{"POST /v2/video_generation": `{"task_id":"t-1"}`})
	id, err := generator.CreateVideo(context.Background(), provider.VideoRequest{Prompt: "a cat surfing"})
	require.NoError(t, err)
	assert.Equal(t, "t-1", id)

	require.Len(t, *calls, 1)
	body := (*calls)[0].Body
	assert.Equal(t, "Bearer construct", (*calls)[0].Auth)
	assert.Equal(t, "MiniMax-H3", body["model"])
	assert.Equal(t, "768P", body["resolution"])
	assert.EqualValues(t, 5, body["duration"])
	assert.Equal(t, "16:9", body["ratio"], "text-only cannot use adaptive")
	assert.Equal(t, []any{map[string]any{"type": "text", "text": "a cat surfing"}}, body["content"])
	assert.NotContains(t, body, "extra")
	assert.NotContains(t, body, "generate_audio")
}

func TestCreateVideoReferenceContent(t *testing.T) {
	generator, calls := newVideoServer(t, map[string]string{"POST /v2/video_generation": `{"task_id":"t-2"}`})
	silent := false
	_, err := generator.CreateVideo(context.Background(), provider.VideoRequest{
		Model:           "MiniMax-H3-Max",
		Prompt:          "dance",
		Resolution:      "768P",
		Duration:        8,
		GenerateAudio:   &silent,
		PromptExpansion: "quality",
		Inputs: []provider.VideoInput{
			{Kind: provider.VIDEO_INPUT_IMAGE, Role: provider.VIDEO_ROLE_REFERENCE_IMAGE, URL: "data:image/png;base64,AA=="},
			{Kind: provider.VIDEO_INPUT_VIDEO, Role: provider.VIDEO_ROLE_REFERENCE_VIDEO, URL: "https://x/v.mp4"},
			{Kind: provider.VIDEO_INPUT_AUDIO, Role: provider.VIDEO_ROLE_REFERENCE_AUDIO, URL: "mm_file://42"},
		},
		Auth: core.Auth{Bearer: "explicit"},
	})
	require.NoError(t, err)
	call := (*calls)[0]
	assert.Equal(t, "Bearer explicit", call.Auth)
	assert.NotContains(t, call.Body, "ratio", "inputs keep the adaptive default")
	assert.Equal(t, false, call.Body["generate_audio"])
	assert.Equal(t, map[string]any{"prompt_expansion_mode": "quality"}, call.Body["extra"])
	assert.Equal(t, []any{
		map[string]any{"type": "text", "text": "dance"},
		map[string]any{"type": "image_url", "role": "reference_image", "image_url": map[string]any{"url": "data:image/png;base64,AA=="}},
		map[string]any{"type": "video_url", "role": "reference_video", "video_url": map[string]any{"url": "https://x/v.mp4"}},
		map[string]any{"type": "audio_url", "role": "reference_audio", "audio_url": map[string]any{"url": "mm_file://42"}},
	}, call.Body["content"])
}

func TestCreateVideoMapsV2Error(t *testing.T) {
	generator, _ := newVideoServer(t, nil)
	_, err := generator.CreateVideo(context.Background(), provider.VideoRequest{Prompt: "x"})
	var apiErr *provider.APIError
	require.True(t, errors.As(err, &apiErr), err)
	assert.Equal(t, http.StatusBadRequest, apiErr.StatusCode)
	assert.Equal(t, "2013", apiErr.Code)
	assert.Equal(t, "bad_request_error", apiErr.Type)
	assert.Equal(t, "invalid params, content must include a non-empty text item", apiErr.Message)
	assert.Equal(t, "req-1", apiErr.RequestID)
}

func TestCreateVideoRejectsLongPrompt(t *testing.T) {
	generator, calls := newVideoServer(t, nil)
	long := make([]rune, 7001)
	for i := range long {
		long[i] = '字'
	}
	_, err := generator.CreateVideo(context.Background(), provider.VideoRequest{Prompt: string(long)})
	assert.ErrorContains(t, err, "exceeds limit of 7000")
	assert.Empty(t, *calls)
}

func TestEnhanceVideoPrompt(t *testing.T) {
	generator, calls := newVideoServer(t, map[string]string{"POST /v2/h3_context_ir": `{"task_id":"ir-1"}`})
	id, err := generator.EnhanceVideoPrompt(context.Background(), provider.VideoPromptRequest{Prompt: "storm", Duration: 6, Ratio: "9:16"})
	require.NoError(t, err)
	assert.Equal(t, "ir-1", id)
	body := (*calls)[0].Body
	assert.Equal(t, "MiniMax-H3", body["model"])
	assert.EqualValues(t, 6, body["duration"])
	assert.Equal(t, "9:16", body["ratio"])
	assert.NotContains(t, body, "resolution")
}

func TestRegenerateVideoModes(t *testing.T) {
	generator, calls := newVideoServer(t, map[string]string{"POST /v2/video_regeneration": `{"task_id":"rg-1"}`})
	_, err := generator.RegenerateVideo(context.Background(), provider.VideoRegenerateRequest{SourceTaskID: "src-1"})
	require.NoError(t, err)
	_, err = generator.RegenerateVideo(context.Background(), provider.VideoRegenerateRequest{
		Prompt:    "final prompt",
		Watermark: true,
		Inputs:    []provider.VideoInput{{Kind: provider.VIDEO_INPUT_VIDEO, Role: provider.VIDEO_ROLE_BASE_VIDEO, URL: "https://x/768.mp4"}},
	})
	require.NoError(t, err)

	byTask := (*calls)[0].Body
	assert.Equal(t, "src-1", byTask["source_task_id"])
	assert.Equal(t, "2K", byTask["resolution"])
	assert.NotContains(t, byTask, "content")

	byVideo := (*calls)[1].Body
	assert.NotContains(t, byVideo, "source_task_id")
	assert.Equal(t, true, byVideo["aigc_watermark"])
	assert.Len(t, byVideo["content"], 2)

	_, err = generator.RegenerateVideo(context.Background(), provider.VideoRegenerateRequest{})
	assert.Error(t, err)
	assert.Len(t, *calls, 2)
}

func TestVideoTaskDecodesWrappedAndFlat(t *testing.T) {
	wrapped := `{"task":{"id":"t-1","model":"MiniMax-H3","status":"succeeded","task_type":"generation","created_at":1785225940,"updated_at":1785226100,"resolution":"768P","duration":5,"ratio":"16:9","content":{"url":"https://cdn/x.mp4"},"usage":{"total_seconds":5,"output_seconds":5,"input_image_count":1}}}`
	generator, calls := newVideoServer(t, map[string]string{
		"GET /v2/query/video_generation/t-1": wrapped,
		"GET /v2/query/video_generation/t-2": `{"id":"t-2","status":"failed","task_type":"h3_context_ir","error":{"code":"1026","message":"sensitive"}}`,
	})
	task, err := generator.VideoTask(context.Background(), provider.VideoTaskRequest{TaskID: "t-1"})
	require.NoError(t, err)
	assert.Equal(t, provider.VIDEO_STATUS_SUCCEEDED, task.Status)
	assert.Equal(t, provider.VIDEO_TASK_GENERATION, task.Type)
	assert.Equal(t, "https://cdn/x.mp4", task.URL)
	assert.Equal(t, time.Unix(1785225940, 0).UTC(), task.CreatedAt)
	assert.InDelta(t, 5, task.Usage.TotalSeconds, 0)
	assert.Equal(t, 1, task.Usage.InputImageCount)
	assert.Equal(t, http.MethodGet, (*calls)[0].Method)

	failed, err := generator.VideoTask(context.Background(), provider.VideoTaskRequest{TaskID: "t-2"})
	require.NoError(t, err)
	assert.Equal(t, provider.VIDEO_STATUS_FAILED, failed.Status)
	require.NotNil(t, failed.Error)
	assert.Equal(t, "1026", failed.Error.Code)
}

func TestListVideoTasksEncodesFilters(t *testing.T) {
	generator, calls := newVideoServer(t, map[string]string{
		"GET /v2/query/video_generation": `{"items":[{"id":"a","status":"running"},{"id":"b","status":"queued"}],"total":42}`,
	})
	page, err := generator.ListVideoTasks(context.Background(), provider.VideoTaskListRequest{
		Page: 2, PageSize: 10, Status: provider.VIDEO_STATUS_RUNNING, TaskIDs: []string{"a", "b"},
		Model: "MiniMax-H3", Type: provider.VIDEO_TASK_REGENERATION,
	})
	require.NoError(t, err)
	assert.Equal(t, 42, page.Total)
	require.Len(t, page.Items, 2)
	assert.Equal(t, provider.VIDEO_STATUS_QUEUED, page.Items[1].Status)
	assert.Equal(t,
		"filter.model=MiniMax-H3&filter.status=running&filter.task_ids=a&filter.task_ids=b&filter.task_type=regeneration&page_num=2&page_size=10",
		(*calls)[0].Query)
}

func TestDeleteVideoTask(t *testing.T) {
	generator, calls := newVideoServer(t, map[string]string{
		"DELETE /v2/video_generation/t-9": `{"task_id":"t-9","action":"cancelled","status":"cancelled"}`,
	})
	deletion, err := generator.DeleteVideoTask(context.Background(), provider.VideoTaskRequest{TaskID: "t-9"})
	require.NoError(t, err)
	assert.Equal(t, provider.VideoTaskDeletion{TaskID: "t-9", Action: "cancelled"}, deletion)
	assert.Equal(t, http.MethodDelete, (*calls)[0].Method)

	_, err = generator.DeleteVideoTask(context.Background(), provider.VideoTaskRequest{})
	assert.Error(t, err)
}

func TestVideoRequiresCredential(t *testing.T) {
	generator, err := minimax.NewVideo(provider.ResolvedConfig{BaseURL: "http://127.0.0.1:1"})
	require.NoError(t, err)
	_, err = generator.VideoTask(context.Background(), provider.VideoTaskRequest{TaskID: "t"})
	assert.ErrorContains(t, err, "credential is required")
}

func TestCreateLegacyVideoUsesV1(t *testing.T) {
	generator, calls := newVideoServer(t, map[string]string{
		"POST /v1/video_generation": `{"task_id":"h-1"}`,
	})
	id, err := generator.CreateVideo(context.Background(), provider.VideoRequest{
		Model: "MiniMax-Hailuo-2.3", Prompt: "a cat", Resolution: "1080P", Duration: 6,
	})
	require.NoError(t, err)
	assert.Equal(t, "h-1", id)
	require.Len(t, *calls, 1)
	assert.Equal(t, "/v1/video_generation", (*calls)[0].Path)
	assert.Equal(t, "MiniMax-Hailuo-2.3", (*calls)[0].Body["model"])
	assert.Equal(t, "1080P", (*calls)[0].Body["resolution"])
	assert.EqualValues(t, 6, (*calls)[0].Body["duration"])
	_, hasContent := (*calls)[0].Body["content"]
	assert.False(t, hasContent)

	generator, calls = newVideoServer(t, map[string]string{
		"POST /v1/video_generation": `{"task_id":"h-2"}`,
	})
	_, err = generator.CreateVideo(context.Background(), provider.VideoRequest{
		Model: "MiniMax-Hailuo-02", Prompt: "grow",
		Inputs: []provider.VideoInput{
			{Kind: provider.VIDEO_INPUT_IMAGE, Role: provider.VIDEO_ROLE_FIRST_FRAME, URL: "https://cdn/a.png"},
			{Kind: provider.VIDEO_INPUT_IMAGE, Role: provider.VIDEO_ROLE_LAST_FRAME, URL: "https://cdn/b.png"},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, "https://cdn/a.png", (*calls)[0].Body["first_frame_image"])
	assert.Equal(t, "https://cdn/b.png", (*calls)[0].Body["last_frame_image"])

	generator, calls = newVideoServer(t, map[string]string{
		"POST /v1/video_generation": `{"task_id":"h-3"}`,
	})
	_, err = generator.CreateVideo(context.Background(), provider.VideoRequest{
		Model: "S2V-01", Prompt: "wink",
		Inputs: []provider.VideoInput{
			{Kind: provider.VIDEO_INPUT_IMAGE, Role: provider.VIDEO_ROLE_REFERENCE_IMAGE, URL: "https://cdn/face.png"},
		},
	})
	require.NoError(t, err)
	refs, _ := (*calls)[0].Body["subject_reference"].([]any)
	require.Len(t, refs, 1)
}

func TestCreateLegacyVideoRejectsV2Fields(t *testing.T) {
	generator, calls := newVideoServer(t, map[string]string{
		"POST /v1/video_generation": `{"task_id":"h-1"}`,
	})
	_, err := generator.CreateVideo(context.Background(), provider.VideoRequest{
		Model: "MiniMax-Hailuo-2.3", Prompt: "x", Ratio: "16:9",
	})
	assert.ErrorContains(t, err, "v2 API")
	assert.Empty(t, *calls)

	_, err = generator.EnhanceVideoPrompt(context.Background(), provider.VideoPromptRequest{
		Model: "MiniMax-Hailuo-02", Prompt: "x",
	})
	assert.ErrorContains(t, err, "prompt enhancement")
	_, err = generator.ListVideoTasks(context.Background(), provider.VideoTaskListRequest{Model: "S2V-01"})
	assert.ErrorContains(t, err, "listing")
}

func TestVideoTaskFallsBackToLegacyQuery(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/query/video_generation/h-1":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"type":"error","error":{"message":"invalid task_id","type":"invalid_request_error"},"request_id":"r"}`))
		case "/v1/query/video_generation":
			assert.Equal(t, "h-1", r.URL.Query().Get("task_id"))
			_, _ = w.Write([]byte(`{"task_id":"h-1","status":"Success","file_id":"f-1","video_width":1366,"video_height":768,"base_resp":{"status_code":0,"status_msg":"success"}}`))
		case "/v1/files/retrieve":
			assert.Equal(t, "f-1", r.URL.Query().Get("file_id"))
			_, _ = w.Write([]byte(`{"file":{"created_at":1795498492,"download_url":"https://cdn/out.mp4"},"base_resp":{"status_code":0}}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(server.Close)
	generator, err := minimax.NewVideo(provider.ResolvedConfig{
		BaseURL: server.URL, Auth: core.Auth{Bearer: "k"},
	})
	require.NoError(t, err)
	task, err := generator.VideoTask(context.Background(), provider.VideoTaskRequest{TaskID: "h-1"})
	require.NoError(t, err)
	assert.Equal(t, provider.VIDEO_STATUS_SUCCEEDED, task.Status)
	assert.Equal(t, "https://cdn/out.mp4", task.URL)
	assert.Equal(t, "768P", task.Resolution)
	assert.Equal(t, time.Unix(1795498492, 0).UTC(), task.CreatedAt)
	assert.Equal(t, provider.VIDEO_TASK_GENERATION, task.Type)
}

func TestNewVideoUsesVideoSpecificBaseURLEnv(t *testing.T) {
	var hit bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit = r.URL.Path == "/v2/query/video_generation/t"
		_, _ = w.Write([]byte(`{"task":{"id":"t","status":"queued"}}`))
	}))
	defer server.Close()
	t.Setenv(minimax.APIKeyEnvVar, "env-key")
	t.Setenv(minimax.VideoBaseURLEnvVar, server.URL)

	generator, err := provider.NewVideo("minimax", provider.Options{})
	require.NoError(t, err)
	_, err = generator.VideoTask(context.Background(), provider.VideoTaskRequest{TaskID: "t"})
	require.NoError(t, err)
	assert.True(t, hit)
}
