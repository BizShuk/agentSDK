package provider_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/bizshuk/agentsdk/core"
	"github.com/bizshuk/agentsdk/provider"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// recordingVideoGenerator records the auth each call saw and replays a
// scripted status sequence from VideoTask.
type recordingVideoGenerator struct {
	seen     []core.Auth
	calls    int
	statuses []provider.VideoStatus
	queryErr error
}

func (r *recordingVideoGenerator) MaxPromptLength() int { return 7000 }

func (r *recordingVideoGenerator) CreateVideo(_ context.Context, req provider.VideoRequest) (string, error) {
	r.calls++
	r.seen = append(r.seen, req.Auth)
	return "task-1", nil
}

func (r *recordingVideoGenerator) EnhanceVideoPrompt(context.Context, provider.VideoPromptRequest) (string, error) {
	return "task-p", nil
}

func (r *recordingVideoGenerator) RegenerateVideo(context.Context, provider.VideoRegenerateRequest) (string, error) {
	return "task-r", nil
}

func (r *recordingVideoGenerator) VideoTask(_ context.Context, req provider.VideoTaskRequest) (provider.VideoTask, error) {
	r.calls++
	if r.queryErr != nil && r.calls == 1 {
		return provider.VideoTask{}, r.queryErr
	}
	status := r.statuses[0]
	if len(r.statuses) > 1 {
		r.statuses = r.statuses[1:]
	}
	task := provider.VideoTask{ID: req.TaskID, Status: status, URL: "https://cdn.test/out.mp4"}
	if status == provider.VIDEO_STATUS_FAILED {
		task.Error = &provider.VideoTaskError{Code: "1026", Message: "sensitive"}
	}
	return task, nil
}

func (r *recordingVideoGenerator) ListVideoTasks(context.Context, provider.VideoTaskListRequest) (provider.VideoTaskPage, error) {
	return provider.VideoTaskPage{}, nil
}

func (r *recordingVideoGenerator) DeleteVideoTask(context.Context, provider.VideoTaskRequest) (provider.VideoTaskDeletion, error) {
	return provider.VideoTaskDeletion{}, nil
}

func TestVideoRequestValidate(t *testing.T) {
	image := func(role provider.VideoRole) provider.VideoInput {
		return provider.VideoInput{Kind: provider.VIDEO_INPUT_IMAGE, Role: role, URL: "https://x/a.png"}
	}
	ok := []provider.VideoRequest{
		{Prompt: "text only"},
		{Prompt: "i2v", Inputs: []provider.VideoInput{image("")}},
		{Prompt: "first+last", Inputs: []provider.VideoInput{image(provider.VIDEO_ROLE_FIRST_FRAME), image(provider.VIDEO_ROLE_LAST_FRAME)}},
		{Prompt: "r2v", Inputs: []provider.VideoInput{
			image(provider.VIDEO_ROLE_REFERENCE_IMAGE),
			{Kind: provider.VIDEO_INPUT_AUDIO, Role: provider.VIDEO_ROLE_REFERENCE_AUDIO, URL: "https://x/a.mp3"},
		}},
	}
	for _, req := range ok {
		assert.NoError(t, req.Validate(), req.Prompt)
	}

	bad := map[string]provider.VideoRequest{
		"no prompt":         {},
		"negative duration": {Prompt: "x", Duration: -1},
		"empty url":         {Prompt: "x", Inputs: []provider.VideoInput{{Kind: provider.VIDEO_INPUT_IMAGE}}},
		"bad kind":          {Prompt: "x", Inputs: []provider.VideoInput{{Kind: "gif", URL: "u"}}},
		"frame needs image": {Prompt: "x", Inputs: []provider.VideoInput{{Kind: provider.VIDEO_INPUT_VIDEO, Role: provider.VIDEO_ROLE_FIRST_FRAME, URL: "u"}}},
		"mixed":             {Prompt: "x", Inputs: []provider.VideoInput{image(provider.VIDEO_ROLE_FIRST_FRAME), image(provider.VIDEO_ROLE_REFERENCE_IMAGE)}},
		"base on create":    {Prompt: "x", Inputs: []provider.VideoInput{{Kind: provider.VIDEO_INPUT_VIDEO, Role: provider.VIDEO_ROLE_BASE_VIDEO, URL: "u"}}},
	}
	for name, req := range bad {
		assert.Error(t, req.Validate(), name)
	}
}

func TestVideoRegenerateRequestValidate(t *testing.T) {
	base := provider.VideoInput{Kind: provider.VIDEO_INPUT_VIDEO, Role: provider.VIDEO_ROLE_BASE_VIDEO, URL: "https://x/v.mp4"}
	assert.NoError(t, provider.VideoRegenerateRequest{SourceTaskID: "t1"}.Validate())
	assert.NoError(t, provider.VideoRegenerateRequest{Prompt: "p", Inputs: []provider.VideoInput{base}}.Validate())

	assert.Error(t, provider.VideoRegenerateRequest{}.Validate(), "no source")
	assert.Error(t, provider.VideoRegenerateRequest{SourceTaskID: "t1", Inputs: []provider.VideoInput{base}}.Validate(), "both")
	assert.Error(t, provider.VideoRegenerateRequest{Inputs: []provider.VideoInput{base}}.Validate(), "no prompt")
	assert.Error(t, provider.VideoRegenerateRequest{Prompt: "p", Inputs: []provider.VideoInput{base, base}}.Validate(), "two bases")
}

func TestVideoDecoratorResolvesOnEveryCall(t *testing.T) {
	recorder := &recordingVideoGenerator{}
	call := 0
	generator := provider.WithVideoDecorator("recording", recorder, func(context.Context) (core.Auth, error) {
		call++
		return core.Auth{Bearer: []string{"token-1", "token-2"}[call-1]}, nil
	})
	for range 2 {
		_, err := generator.CreateVideo(context.Background(), provider.VideoRequest{Prompt: "animate"})
		require.NoError(t, err)
	}
	require.Len(t, recorder.seen, 2)
	assert.Equal(t, "token-1", recorder.seen[0].Bearer)
	assert.Equal(t, "token-2", recorder.seen[1].Bearer)
}

func TestExplicitVideoAuthOutranksDecorator(t *testing.T) {
	recorder := &recordingVideoGenerator{}
	generator := provider.WithVideoDecorator("recording", recorder, func(context.Context) (core.Auth, error) {
		return core.Auth{Bearer: "ambient", Headers: map[string]string{"X-Ambient": "yes"}}, nil
	})
	_, err := generator.CreateVideo(context.Background(), provider.VideoRequest{
		Prompt: "animate",
		Auth:   core.Auth{Bearer: "explicit"},
	})
	require.NoError(t, err)
	require.Len(t, recorder.seen, 1)
	assert.Equal(t, "explicit", recorder.seen[0].Bearer)
	assert.Equal(t, "yes", recorder.seen[0].Headers["X-Ambient"])
}

func TestVideoDecoratorErrorAbortsRequest(t *testing.T) {
	recorder := &recordingVideoGenerator{}
	want := errors.New("credential store unavailable")
	generator := provider.WithVideoDecorator("recording", recorder, func(context.Context) (core.Auth, error) {
		return core.Auth{}, want
	})
	_, err := generator.VideoTask(context.Background(), provider.VideoTaskRequest{TaskID: "t"})
	assert.ErrorIs(t, err, want)
	assert.Zero(t, recorder.calls)
}

func TestAwaitVideoPollsUntilSucceeded(t *testing.T) {
	recorder := &recordingVideoGenerator{
		statuses: []provider.VideoStatus{provider.VIDEO_STATUS_QUEUED, provider.VIDEO_STATUS_RUNNING, provider.VIDEO_STATUS_SUCCEEDED},
		queryErr: errors.New("transient"),
	}
	task, err := provider.AwaitVideo(context.Background(), recorder, provider.VideoTaskRequest{TaskID: "t"}, time.Millisecond)
	require.NoError(t, err)
	assert.Equal(t, provider.VIDEO_STATUS_SUCCEEDED, task.Status)
	assert.Equal(t, 4, recorder.calls, "one transient error + three statuses")
}

func TestAwaitVideoReturnsFailure(t *testing.T) {
	recorder := &recordingVideoGenerator{statuses: []provider.VideoStatus{provider.VIDEO_STATUS_FAILED}}
	task, err := provider.AwaitVideo(context.Background(), recorder, provider.VideoTaskRequest{TaskID: "t"}, time.Millisecond)
	assert.ErrorIs(t, err, provider.ErrVideoTaskFailed)
	assert.ErrorContains(t, err, "1026")
	assert.Equal(t, provider.VIDEO_STATUS_FAILED, task.Status)
}

func TestAwaitVideoHonorsCancellation(t *testing.T) {
	recorder := &recordingVideoGenerator{statuses: []provider.VideoStatus{provider.VIDEO_STATUS_RUNNING}}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := provider.AwaitVideo(ctx, recorder, provider.VideoTaskRequest{TaskID: "t"}, time.Millisecond)
	assert.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestDownloadVideoVerifiesMP4(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bad" {
			_, _ = w.Write([]byte("<html>not a video</html>"))
			return
		}
		_, _ = w.Write([]byte{0, 0, 0, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'})
	}))
	defer server.Close()

	dir := t.TempDir()
	good := filepath.Join(dir, "nested", "ok.mp4")
	require.NoError(t, provider.DownloadVideo(context.Background(), server.URL+"/ok", good))
	info, err := os.Stat(good)
	require.NoError(t, err)
	assert.Equal(t, int64(12), info.Size())

	assert.ErrorContains(t, provider.DownloadVideo(context.Background(), server.URL+"/bad", filepath.Join(dir, "bad.mp4")), "ftyp")
	assert.Error(t, provider.DownloadVideo(context.Background(), "", filepath.Join(dir, "x.mp4")))
}
