package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/bizshuk/agentsdk/provider"
)

// Decision executes a typed classification request against the target provider.
func Decision(ctx context.Context, req Request, out io.Writer) error {
	if strings.TrimSpace(req.QuestionsFile) == "" {
		return fmt.Errorf("decision requires --questions-file")
	}
	questions, err := readQuestionsFile(req.QuestionsFile)
	if err != nil {
		return err
	}
	state, err := readDecisionState(req)
	if err != nil {
		return err
	}
	media, err := readDecisionMedia(req.MediaFiles)
	if err != nil {
		return err
	}

	decider, err := provider.NewDecider(req.Provider, req.Options)
	if err != nil {
		return err
	}
	result, err := decider.Decide(ctx, provider.DecisionRequest{
		Model:     req.Options.Model,
		State:     state,
		Media:     media,
		Questions: questions,
	})
	if err != nil {
		return fmt.Errorf("decision: %w", err)
	}
	if req.JSON {
		return WriteJSON(out, result)
	}

	for _, key := range slices.Sorted(maps.Keys(result.Answers)) {
		ans := result.Answers[key]
		if _, err := fmt.Fprintf(
			out,
			"%s: %s (confidence %.2f)\n",
			key,
			formatDecisionAnswer(ans),
			ans.Confidence,
		); err != nil {
			return fmt.Errorf("write decision answer: %w", err)
		}
	}
	if _, err := fmt.Fprintf(
		out,
		"[model=%s input_tokens=%d cost_usd=%s cost: %s]\n",
		result.Model,
		result.Usage.InputTokens,
		result.Cost.AmountUSD,
		result.Cost.Status,
	); err != nil {
		return fmt.Errorf("write decision metadata: %w", err)
	}
	return nil
}

func readQuestionsFile(path string) (map[string]provider.Question, error) {
	raw, err := os.ReadFile(strings.TrimSpace(path))
	if err != nil {
		return nil, fmt.Errorf("read questions file: %w", err)
	}
	var questions map[string]provider.Question
	if err := json.Unmarshal(raw, &questions); err != nil {
		return nil, fmt.Errorf("decode questions file: %w", err)
	}
	return questions, nil
}

func readDecisionState(req Request) (string, error) {
	hasState := strings.TrimSpace(req.State) != ""
	hasFile := strings.TrimSpace(req.StateFile) != ""
	if hasState && hasFile {
		return "", fmt.Errorf("decision --state and --state-file are mutually exclusive")
	}
	if !hasFile {
		return req.State, nil
	}
	raw, err := os.ReadFile(strings.TrimSpace(req.StateFile))
	if err != nil {
		return "", fmt.Errorf("read state file: %w", err)
	}
	return string(raw), nil
}

func readDecisionMedia(paths []string) ([]provider.DecisionMedia, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	out := make([]provider.DecisionMedia, 0, len(paths))
	for _, rawPath := range paths {
		path := strings.TrimSpace(rawPath)
		if path == "" {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read media file %q: %w", path, err)
		}
		mimeType := detectDecisionMIME(path, data)
		out = append(out, provider.DecisionMedia{
			Kind:     inferMediaKind(mimeType),
			Data:     data,
			MIMEType: mimeType,
		})
	}
	return out, nil
}

func detectDecisionMIME(path string, data []byte) string {
	ext := strings.ToLower(filepath.Ext(path))
	if ext != "" {
		if detected := mime.TypeByExtension(ext); detected != "" {
			mediaType, _, err := mime.ParseMediaType(detected)
			if err == nil && mediaType != "" {
				return mediaType
			}
			return detected
		}
	}
	return http.DetectContentType(data)
}

func inferMediaKind(mimeType string) string {
	lower := strings.ToLower(strings.TrimSpace(mimeType))
	switch {
	case strings.HasPrefix(lower, "image/"):
		return "image"
	case strings.HasPrefix(lower, "audio/"):
		return "audio"
	case strings.HasPrefix(lower, "video/"):
		return "video"
	case lower == "application/pdf":
		return "document"
	default:
		return ""
	}
}

func formatDecisionAnswer(ans provider.Answer) string {
	switch ans.Type {
	case provider.QUESTION_TYPE_CHOICE:
		return ans.Choice
	case provider.QUESTION_TYPE_NOUL:
		if ans.Noul >= 0.5 {
			return "true"
		}
		return "false"
	case provider.QUESTION_TYPE_SCORE:
		return strconv.FormatFloat(ans.Score, 'f', -1, 64)
	default:
		return ""
	}
}
