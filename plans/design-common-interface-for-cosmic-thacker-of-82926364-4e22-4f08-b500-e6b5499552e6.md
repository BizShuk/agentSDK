# Plan: Decision model capability (Gemini Decision 2 / Jev / Laya)

## Context

Decision models (System 1 models) are classifiers, not LLMs. You send them a state and a map of typed questions (`choice`, `score`, `noul`), and one forward pass returns calibrated probabilities. No text is generated.

Three such models are available today:

| Model | Endpoint | Auth | Body differences |
| --- | --- | --- | --- |
| Gemini Decision 2 (`gemini-decision-2`, preview) | `POST https://generativelanguage.googleapis.com/v1beta/decisions` | `x-goog-api-key` | Content goes in `input` (text or multimodal blocks). noul criteria use `true_description` / `false_description`. Every answer has `confidence`. Usage is `total_input_tokens`. |
| TypeSafe Jev (`jev-latest`) | `POST https://api.typesafe.ai/v1/systemone` | `Authorization: Bearer` | Content goes in `state`. noul criteria use `"true"` / `"false"`. noul answers have no confidence. Usage is `input_tokens` / `output_tokens`. |
| Laya (local laya-serve, `:8503`) | `POST /v1/systemone`, using the Jev wire format | none | Every answer adds `answer_confidence`. The response adds `routing`. Optional `model` (`fin`). |

agentSDK has no decision surface yet. User decisions:

- Add one provider-neutral interface.
- Implement all three adapters this round.
- Expose them through the library API and `agentsdk provider --type decision`.
- Leave runtime and agent untouched: no tool and no middleware.

## Design

### 1. Canonical contract: new file `provider/decision.go`

This follows the shape of `provider/transcribe.go`.

```go
type Decider interface {
    Decide(ctx context.Context, req DecisionRequest) (DecisionResult, error)
}
type DeciderFactory func(ResolvedConfig) (Decider, error)

type QuestionType string
const (
    QUESTION_TYPE_CHOICE QuestionType = "choice"
    QUESTION_TYPE_SCORE  QuestionType = "score"
    QUESTION_TYPE_NOUL   QuestionType = "noul"
)

type DecisionRequest struct {
    Model     string                // empty → adapter default (laya: server auto-routing)
    State     string                // text content all questions refer to
    Media     []DecisionMedia       // optional image/audio/video/pdf; only google supports it
    Questions map[string]Question   // key ^[A-Za-z0-9_-]{1,64}$
    Auth      core.Auth
}
type DecisionMedia struct { Kind string; Data []byte; URI string; MIMEType string }
type Question struct {
    Type         QuestionType
    Instructions string
    Choices      map[string]string // choice: option id → when to pick it (≥2)
    Levels       []string          // score: ordered low → high (≥2)
    True, False  string            // noul: optional descriptions
}
type Answer struct {
    Type          QuestionType
    Choice        string             // choice
    Score         float64            // score: expected level index
    Noul          float64            // noul: P(yes)
    Probabilities map[string]float64 // choice: per option; score: per level index; noul: {"true","false"}
    Legend        map[string]string  // score
    Confidence    float64            // canonical: probability of the reported answer
}
type DecisionUsage struct { InputTokens int64 }
type DecisionResult struct {
    Model   string
    Answers map[string]Answer
    Usage   DecisionUsage
    Cost    core.Cost
}
```

Design notes:

- **`DecisionRequest.Validate()`** checks provider-independent invariants:
  - at least one question;
  - every key matches the pattern;
  - choice needs at least 2 options and at most 255;
  - score needs 2 to 10 levels (the intersection of the Jev and Gemini limits);
  - `State` or `Media` must be non-empty.
- **`Confidence` is computed by the SDK the same way for every provider**, as the probability of the reported answer:
  - noul: `max(p, 1-p)`;
  - choice: `probabilities[choice]`;
  - score: `max(probabilities)`.

  Vendor confidence values mean different things: Gemini's score confidence is spread-aware, Jev returns no noul confidence, and Laya returns `answer_confidence`. They are decoded but not exposed. This keeps a confidence gate comparable across providers, which matches the gating rule in the inf-laya skill.
- **Naming boundary**: `Decider` is the *external typed classification model* capability. `reasoning.DecisionRule` / `core.Decide` is the *agent planning FSM*. They are unrelated. Record this in `docs/terminology.md` so nobody merges them.

### 2. Registry wiring (`provider/`)

- In `capability.go`, add `CAPABILITY_DECISION = "decision"`. Add it to `Supports` and to the ordered `Capabilities` list.
- In `registry.go`, add `Entry.NewDecider DeciderFactory`. Add it to `hasFactory`. Add `NewDecider(name, Options) (Decider, error)`, mirroring `NewTranscriber` (`registry.go:258`): `UnsupportedCapabilityError` → `resolveOptions` → decorator → accounting.
- In `adapter.go`, add `Metadata.DecisionBaseURLEnv`. Resolve it the same way as `SpeechBaseURLEnv` (see `resolveSpeechOptions`, `registry.go:419`).
- Add the decorator `WithDeciderDecorator` (same pattern as `WithTranscriberDecorator`, reusing `resolveRequestAuth`). It keeps the inner `ModelLister`.
- Add the accounting wrapper `withDecisionAccounting` (pattern in `accounting.go`). It prices `Usage.InputTokens` from `pricing.Default()` and calls `recordUsage`.
- In `pricing/pricing.go:161`, add `laya` to the local `free` set. Gemini and Jev show `unpriced` until the snapshot has them.

### 3. Shared Jev wire codec: new package `provider/protocol/systemone`

Jev and Laya share an observable contract, so they share one codec, following the AGENTS.md rule.

- `EncodeRequest(req, defaultModel)` maps `Question` to Jev criteria (noul → `{"true","false"}`). It returns an error when `Media` is non-empty: images need TypeSafe danger-zone headers, which is out of scope.
- `DecodeResponse(body)` reads `answers` / `usage` / `model`. It tolerates the Laya extras `answer_confidence` and `routing` (it ignores them). It builds the canonical `Answer`, including the computed `Confidence`.
- Error bodies are bounded. The 400 `{"detail":…}` and 422 detail array go into the existing structured API error (`provider/error.go`) with no prompt echo.
- It only uses stdlib and `provider`, like `openaiimage`.

### 4. Adapters

| Adapter | Location | Notes |
| --- | --- | --- |
| google | `provider/google/decision.go` + `register.go` + `config.go` | `NewDecider(cfg)`. Base URL is `https://generativelanguage.googleapis.com/v1beta`, override with `GOOGLE_DECISION_BASE_URL`. Path is `/decisions`. Header is `x-goog-api-key` (the chat path uses Bearer on `/openai`, so it is not reused). Default model is `gemini-decision-2`, with a bare model ID (no `models/` prefix). Local Gemini-specific encode/decode: `input` (text block + media blocks with `data` base64 or `uri`), `true_description` / `false_description`, `total_input_tokens`. A 200 response with `prompt_feedback.block_reason` and no answers is returned as an error. |
| typesafe | new `provider/typesafe/` (`register.go`, `config.go`, `decision.go`, `models.go`) | Decision-only entry, with `New` nil. `APIKeyEnv = TYPESAFE_API_KEY`, `BaseURLEnv = TYPESAFE_BASE_URL`, default `https://api.typesafe.ai`, `CredentialRequired: true`. Bearer auth. Default model `jev-latest`. Uses `protocol/systemone`. |
| laya | new `provider/laya/` (same file set) | Decision-only and keyless, like `funasr/register.go`. `APIKeyEnv = LAYA_API_KEY` (required by the entry rule, unused by default). `BaseURLEnv = LAYA_BASE_URL`, default `http://localhost:8503`. An empty model means server auto-routing (no `model` field sent). Uses `protocol/systemone`. |

Catalog: add `ModelSpec` entries with `Capabilities: [decision]`:

- `gemini-decision-2` and `gemini-decision-1`, with input modalities text/image/audio/video;
- `jev-latest`;
- laya `english` / `multilingual` / `fin`, text only.

Register `typesafe` and `laya` in `provider/all`.

### 5. CLI: `agentsdk provider --type decision`

- New file `cmd/provider/decision.go` (`Decision(ctx, req, out)`), following `cmd/provider/transcribe.go`.
- New flags in `cmd/provider.go`:
  - `--state` (text) or `--state-file`;
  - `--questions-file` (JSON map of canonical `Question`);
  - `--media-file` (repeatable; google only).
- Output is one line per question, `key: <answer> (confidence 0.97)`. `--json` dumps `DecisionResult`.
- Update the type-list error message and the help examples.

### 6. Benchmark

The catalog now declares `decision`, so add a `decision` case set in `benchmark/` (one noul + one choice on a fixed English text) and regenerate with `benchmark/gen`. If gen cannot accept a keyless local provider, mark laya not runnable, the same way as ollama/funasr handling.

### 7. Docs (sync rule in AGENTS.md)

- `AGENTS.md`: update the capability surface list (add `Decider` / `decision`), the tree (`protocol/systemone`, `typesafe/`, `laya/`, `decision.go`), and the provider adapters row.
- `docs/providers.md`: add the endpoint, default model, and wire exceptions for each of the three adapters.
- `docs/cli.md`: document `--type decision` and its flags.
- `docs/terminology.md`: add `Decider`, `Question`, `noul`, and canonical `Confidence`, plus the distinction from `DecisionRule`.
- `docs/CHANGELOG.md` entry. `README.todo`: decision agent tool / middleware gate (deferred), Jev images/`box`, `/v1/systemone/batch`.

## Critical files

- New: `provider/decision.go`, `provider/decision_test.go`, `provider/protocol/systemone/*`, `provider/google/decision.go`, `provider/typesafe/*`, `provider/laya/*`, `cmd/provider/decision.go`
- Edit: `provider/{capability,registry,adapter,accounting}.go`, `provider/pricing/pricing.go`, `provider/google/{register,config,models}.go`, `provider/all/*.go`, `cmd/provider.go`, `benchmark/` case sets, plus the docs above.

## Verification

1. `go test ./provider/... ./cmd/...` must pass these new table-driven tests:
   - `Validate` rejects an empty question map, a bad key, a choice with 1 option, and score levels outside 2 to 10.
   - `protocol/systemone` encode/decode golden tests use the Jev response (noul without confidence) and the Laya response (with `answer_confidence` and `routing`). Both must produce the same canonical `Answer` and `Confidence`.
   - The google decision test runs against an `httptest.Server`. It asserts the path is `/v1beta/decisions`, the header is `x-goog-api-key`, the body uses `input` and `true_description`, and a `prompt_feedback` block becomes an error.
   - The capability test asserts that `Supports(CAPABILITY_DECISION)` is true for google, typesafe, and laya, and that `NewDecider("ollama", …)` fails with `errors.Is(err, ErrUnsupportedCapability)`.
2. `go test ./...` must pass, including the `layering_test.go` invariants. `bash scripts/verify-workspace.sh` must pass.
3. Live run: `GOOGLE_API_KEY=… go run . provider --provider google --type decision --state "The mug arrived cracked" --questions-file ./q.json`. Expect `is_damaged: true (confidence ≥0.9)`.
4. Local Laya: `curl -fsS localhost:8503/health`, then `go run . provider --provider laya --type decision --state "I want a refund or I cancel" --questions-file ./q.json`. Expect the choice to be `billing` and the result to show `cost: free`.
5. Jev: the same command with `--provider typesafe`. This needs `TYPESAFE_API_KEY`; without a key, expect a clear credential error.
