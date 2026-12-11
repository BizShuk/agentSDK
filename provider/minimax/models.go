package minimax

import (
	"context"
	"fmt"

	"github.com/bizshuk/agentsdk/provider"
	"github.com/bizshuk/agentsdk/provider/utils"
)

// DefaultCatalog returns the bundled minimax model catalog.
//
// Chat ids mirror what GET /v1/models returns. Reasoning reflects whether
// the model is in the extended thinking family; ContextWindow / MaxTokens are best-effort estimates
// from the public docs — callers needing exact limits should consult
// the API docs at https://docs.minimax.io directly.
//
// This list is intentionally conservative — adding a new model here is
// a user-facing change because picker UIs render it. Add new models in
// a follow-up after they ship a stable API.
func DefaultCatalog() []provider.ModelSpec {
	return []provider.ModelSpec{
		// MiniMax-M3 family — current flagship, supports reasoning.
		// Both serve provider.Translator on the same chat surface and work on
		// both Pay-as-you-go (sk-api-) and subscription (sk-cp-, e.g. M Plan Explore) keys.
		{ID: "MiniMax-M3", Family: "MiniMax-M3", Reasoning: true,
			Capabilities:     []provider.Capability{provider.CAPABILITY_CHAT, provider.CAPABILITY_TRANSLATE},
			InputModalities:  []provider.Modality{provider.MODALITY_TEXT, provider.MODALITY_IMAGE},
			OutputModalities: []provider.Modality{provider.MODALITY_TEXT},
			ContextWindow:    1000000, MaxTokens: 16384},
		// MiniMax-M3.1-Flash — always thinks; rejects thinking=disabled.
		{ID: "MiniMax-M3.1-Flash", Family: "MiniMax-M3", Reasoning: true,
			Capabilities:     []provider.Capability{provider.CAPABILITY_CHAT, provider.CAPABILITY_TRANSLATE},
			InputModalities:  []provider.Modality{provider.MODALITY_TEXT, provider.MODALITY_IMAGE},
			OutputModalities: []provider.Modality{provider.MODALITY_TEXT},
			ContextWindow:    1000000, MaxTokens: 16384},

		// MiniMax-M4 — always thinks; rejects thinking=disabled. ContextWindow / MaxTokens
		// stay unset until the public docs confirm them.
		{ID: "MiniMax-M4", Family: "MiniMax-M4", Reasoning: true,
			Capabilities:     []provider.Capability{provider.CAPABILITY_CHAT},
			InputModalities:  []provider.Modality{provider.MODALITY_TEXT},
			OutputModalities: []provider.Modality{provider.MODALITY_TEXT}},

		// MiniMax-H3-Image — images/generations (t2i) and images/edits
		// (references), reached through provider.ImageGenerator. The prompt
		// is bounded by characters (32,000); Highspeed shares every limit.
		{ID: "MiniMax-H3-Image", Family: "MiniMax-H3-Image",
			Capabilities:     []provider.Capability{provider.CAPABILITY_IMAGE},
			InputModalities:  []provider.Modality{provider.MODALITY_TEXT, provider.MODALITY_IMAGE},
			OutputModalities: []provider.Modality{provider.MODALITY_IMAGE}},
		{ID: "MiniMax-H3-Image-Highspeed", Family: "MiniMax-H3-Image",
			Capabilities:     []provider.Capability{provider.CAPABILITY_IMAGE},
			InputModalities:  []provider.Modality{provider.MODALITY_TEXT, provider.MODALITY_IMAGE},
			OutputModalities: []provider.Modality{provider.MODALITY_IMAGE}},

		// video — MiniMax-H3 family on the v2 task API, reached through
		// provider.VideoGenerator: t2v / i2v (first / last frame) /
		// reference image+video+audio, 4-15s. H3 renders 768P or 2K; the
		// Highspeed / Lite / Max variants top out at 768P (Max starts at 5s).
		// Requires a Pay-as-you-go (sk-api-) key; subscription keys (sk-cp-,
		// including M Plan Explore) return MiniMax error code 2068.
		{ID: "MiniMax-H3", Family: "MiniMax-H3",
			Capabilities:     []provider.Capability{provider.CAPABILITY_VIDEO},
			InputModalities:  []provider.Modality{provider.MODALITY_TEXT, provider.MODALITY_IMAGE, provider.MODALITY_VIDEO, provider.MODALITY_AUDIO},
			OutputModalities: []provider.Modality{provider.MODALITY_VIDEO}},
		{ID: "MiniMax-H3-Highspeed", Family: "MiniMax-H3",
			Capabilities:     []provider.Capability{provider.CAPABILITY_VIDEO},
			InputModalities:  []provider.Modality{provider.MODALITY_TEXT, provider.MODALITY_IMAGE, provider.MODALITY_VIDEO, provider.MODALITY_AUDIO},
			OutputModalities: []provider.Modality{provider.MODALITY_VIDEO}},
		{ID: "MiniMax-H3-Lite", Family: "MiniMax-H3",
			Capabilities:     []provider.Capability{provider.CAPABILITY_VIDEO},
			InputModalities:  []provider.Modality{provider.MODALITY_TEXT, provider.MODALITY_IMAGE, provider.MODALITY_VIDEO, provider.MODALITY_AUDIO},
			OutputModalities: []provider.Modality{provider.MODALITY_VIDEO}},
		{ID: "MiniMax-H3-Max", Family: "MiniMax-H3",
			Capabilities:     []provider.Capability{provider.CAPABILITY_VIDEO},
			InputModalities:  []provider.Modality{provider.MODALITY_TEXT, provider.MODALITY_IMAGE, provider.MODALITY_VIDEO, provider.MODALITY_AUDIO},
			OutputModalities: []provider.Modality{provider.MODALITY_VIDEO}},

		// Legacy video on /v1/video_generation. Subscription keys (sk-cp-,
		// including M Plan Explore and Token Plan) use these models; calling
		// /v2/video_generation (H3 family) with sk-cp- returns error 2068.
		{ID: "MiniMax-Hailuo-2.3", Family: "MiniMax-Hailuo",
			Capabilities:     []provider.Capability{provider.CAPABILITY_VIDEO},
			InputModalities:  []provider.Modality{provider.MODALITY_TEXT, provider.MODALITY_IMAGE},
			OutputModalities: []provider.Modality{provider.MODALITY_VIDEO}},
		{ID: "MiniMax-Hailuo-2.3-Fast", Family: "MiniMax-Hailuo",
			Capabilities:     []provider.Capability{provider.CAPABILITY_VIDEO},
			InputModalities:  []provider.Modality{provider.MODALITY_TEXT, provider.MODALITY_IMAGE},
			OutputModalities: []provider.Modality{provider.MODALITY_VIDEO}},
		{ID: "MiniMax-Hailuo-02", Family: "MiniMax-Hailuo",
			Capabilities:     []provider.Capability{provider.CAPABILITY_VIDEO},
			InputModalities:  []provider.Modality{provider.MODALITY_TEXT, provider.MODALITY_IMAGE},
			OutputModalities: []provider.Modality{provider.MODALITY_VIDEO}},
		{ID: "S2V-01", Family: "S2V",
			Capabilities:     []provider.Capability{provider.CAPABILITY_VIDEO},
			InputModalities:  []provider.Modality{provider.MODALITY_TEXT, provider.MODALITY_IMAGE},
			OutputModalities: []provider.Modality{provider.MODALITY_VIDEO}},

		// music — music generation models reached through
		// provider.MusicGenerator. music-cover conditions on reference
		// audio; the text models are bounded by prompt/lyrics characters.
		{ID: "music-3.0", Family: "music-3.0",
			Capabilities:     []provider.Capability{provider.CAPABILITY_MUSIC},
			InputModalities:  []provider.Modality{provider.MODALITY_TEXT},
			OutputModalities: []provider.Modality{provider.MODALITY_AUDIO}},
		{ID: "music-2.6", Family: "music-2.6",
			Capabilities:     []provider.Capability{provider.CAPABILITY_MUSIC},
			InputModalities:  []provider.Modality{provider.MODALITY_TEXT},
			OutputModalities: []provider.Modality{provider.MODALITY_AUDIO}},
		{ID: "music-cover", Family: "music-cover",
			Capabilities:     []provider.Capability{provider.CAPABILITY_MUSIC},
			InputModalities:  []provider.Modality{provider.MODALITY_TEXT, provider.MODALITY_AUDIO},
			OutputModalities: []provider.Modality{provider.MODALITY_AUDIO}},

		// speech-* — t2a_v2 voices reached through provider.SpeechGenerator,
		// not through Generate. ContextWindow / MaxTokens stay zero because
		// t2a_v2 bounds a request by characters of input text, not tokens.
		// speech-2.8 is the current generation (40 languages, 7 emotions)
		// and also serves voice clone previews (provider.VoiceManager);
		// older families remain for explicit selection.
		{ID: "speech-2.8-hd", Family: "speech-2.8",
			Capabilities:     []provider.Capability{provider.CAPABILITY_SPEECH, provider.CAPABILITY_VOICE},
			InputModalities:  []provider.Modality{provider.MODALITY_TEXT},
			OutputModalities: []provider.Modality{provider.MODALITY_AUDIO}},
		{ID: "speech-2.8-turbo", Family: "speech-2.8",
			Capabilities:     []provider.Capability{provider.CAPABILITY_SPEECH, provider.CAPABILITY_VOICE},
			InputModalities:  []provider.Modality{provider.MODALITY_TEXT},
			OutputModalities: []provider.Modality{provider.MODALITY_AUDIO}},
		{ID: "speech-2.5-hd-preview", Family: "speech-2.5",
			Capabilities:     []provider.Capability{provider.CAPABILITY_SPEECH},
			InputModalities:  []provider.Modality{provider.MODALITY_TEXT},
			OutputModalities: []provider.Modality{provider.MODALITY_AUDIO}},
		{ID: "speech-2.5-turbo-preview", Family: "speech-2.5",
			Capabilities:     []provider.Capability{provider.CAPABILITY_SPEECH},
			InputModalities:  []provider.Modality{provider.MODALITY_TEXT},
			OutputModalities: []provider.Modality{provider.MODALITY_AUDIO}},
		{ID: "speech-02-hd", Family: "speech-02",
			Capabilities:     []provider.Capability{provider.CAPABILITY_SPEECH},
			InputModalities:  []provider.Modality{provider.MODALITY_TEXT},
			OutputModalities: []provider.Modality{provider.MODALITY_AUDIO}},
		{ID: "speech-02-turbo", Family: "speech-02",
			Capabilities:     []provider.Capability{provider.CAPABILITY_SPEECH},
			InputModalities:  []provider.Modality{provider.MODALITY_TEXT},
			OutputModalities: []provider.Modality{provider.MODALITY_AUDIO}},
		{ID: "speech-01-hd", Family: "speech-01",
			Capabilities:     []provider.Capability{provider.CAPABILITY_SPEECH},
			InputModalities:  []provider.Modality{provider.MODALITY_TEXT},
			OutputModalities: []provider.Modality{provider.MODALITY_AUDIO}},
		{ID: "speech-01-turbo", Family: "speech-01",
			Capabilities:     []provider.Capability{provider.CAPABILITY_SPEECH},
			InputModalities:  []provider.Modality{provider.MODALITY_TEXT},
			OutputModalities: []provider.Modality{provider.MODALITY_AUDIO}},

		// asr-1.0 — speech_to_text, reached through provider.Transcriber.
		{ID: "asr-1.0", Family: "asr",
			Capabilities:     []provider.Capability{provider.CAPABILITY_TRANSCRIBE},
			InputModalities:  []provider.Modality{provider.MODALITY_AUDIO},
			OutputModalities: []provider.Modality{provider.MODALITY_TEXT}},
	}
}

// ---------------------------------------------------------------------------
// live catalog — GET {base}/v1/models
// ---------------------------------------------------------------------------

// ListModels implements provider.ModelLister. minimax mirrors Anthropic's
// catalog shape on its Anthropic-compat surface, so the response is an
// id list; context windows and reasoning flags are merged in from
// DefaultCatalog for ids we ship metadata for.
func (p *Provider) ListModels(ctx context.Context) ([]provider.ModelSpec, error) {
	raw, err := utils.Fetch(ctx, p.client, p.baseURL+"/v1/models", map[string]string{
		"X-Api-Key": p.auth.Token(),
	})
	if err != nil {
		return nil, fmt.Errorf("minimax: list models: %w", err)
	}
	ids, err := utils.DecodeIDList(raw)
	if err != nil {
		return nil, fmt.Errorf("minimax: %w", err)
	}
	return utils.Merge(ids, DefaultCatalog()), nil
}

// Compile-time: ensure Provider satisfies the optional live-catalog port.
var _ provider.ModelLister = (*Provider)(nil)
