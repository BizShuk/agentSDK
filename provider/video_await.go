package provider

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// DEFAULT_VIDEO_POLL_INTERVAL is AwaitVideo's interval when the caller gives none.
const DEFAULT_VIDEO_POLL_INTERVAL = 10 * time.Second

// ErrVideoTaskFailed identifies a task that ended failed or cancelled.
var ErrVideoTaskFailed = errors.New("video task did not succeed")

// AwaitVideo polls one task until it reaches a terminal status. A transient
// query error is retried on the next tick; only ctx ends the wait early.
// A failed or cancelled task returns the task together with ErrVideoTaskFailed.
func AwaitVideo(
	ctx context.Context,
	generator VideoGenerator,
	req VideoTaskRequest,
	interval time.Duration,
) (VideoTask, error) {
	if err := req.Validate(); err != nil {
		return VideoTask{}, err
	}
	if interval <= 0 {
		interval = DEFAULT_VIDEO_POLL_INTERVAL
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var lastErr error
	for {
		task, err := generator.VideoTask(ctx, req)
		switch {
		case err != nil:
			lastErr = err
		case task.Status == VIDEO_STATUS_SUCCEEDED:
			return task, nil
		case task.Status.Terminal():
			reason := string(task.Status)
			if task.Error != nil {
				reason = fmt.Sprintf("%s: %s (%s)", task.Status, task.Error.Message, task.Error.Code)
			}
			return task, fmt.Errorf("%w: task %s %s", ErrVideoTaskFailed, task.ID, reason)
		}
		select {
		case <-ctx.Done():
			if lastErr != nil {
				return VideoTask{}, fmt.Errorf("await video %s: %w (last error: %v)", req.TaskID, ctx.Err(), lastErr)
			}
			return VideoTask{}, fmt.Errorf("await video %s: %w", req.TaskID, ctx.Err())
		case <-ticker.C:
		}
	}
}

// DownloadVideo saves a succeeded task's time-limited URL to outputPath and
// checks the result is an MP4 (ftyp box).
func DownloadVideo(ctx context.Context, rawURL string, outputPath string) error {
	if rawURL == "" {
		return fmt.Errorf("download video: url is empty")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return fmt.Errorf("download video: build request: %w", err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return fmt.Errorf("download video: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode/100 != 2 {
		return fmt.Errorf("download video: status %d", response.StatusCode)
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil {
		return fmt.Errorf("download video: create directory: %w", err)
	}
	file, err := os.Create(outputPath)
	if err != nil {
		return fmt.Errorf("download video: create output: %w", err)
	}
	if _, err := io.Copy(file, response.Body); err != nil {
		_ = file.Close()
		return fmt.Errorf("download video: write output: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("download video: close output: %w", err)
	}
	return verifyMP4(outputPath)
}

func verifyMP4(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("download video: open output: %w", err)
	}
	defer file.Close()
	header := make([]byte, 8)
	if _, err := io.ReadFull(file, header); err != nil {
		return fmt.Errorf("download video: output too short: %w", err)
	}
	if string(header[4:8]) != "ftyp" {
		return fmt.Errorf("download video: output is not an MP4 (missing ftyp box)")
	}
	return nil
}
