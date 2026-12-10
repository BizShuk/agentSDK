// Package usagemetric pushes every agentsdk chat call's token usage and cost
// to a Prometheus remote-write endpoint (VictoriaMetrics) as the workspace
// llm_tokens / llm_cost_usd metrics.
//
// A service calls Install once at startup; every adapter built by
// provider.New afterwards reports without further wiring.
package usagemetric

import (
	"context"
	"log/slog"
	"strconv"
	"time"

	"github.com/bizshuk/agentsdk/core"
	"github.com/bizshuk/agentsdk/provider"
	gosdkmetric "github.com/bizshuk/gosdk/v2/metric"
)

// PUSH_TIMEOUT covers mDNS resolution of *.local (~2.4s) plus the remote
// write; it bounds one background push so a slow metric store never
// piles up goroutines.
const PUSH_TIMEOUT = 15 * time.Second

// Sender is the subset of gosdk's MetricService the recorder needs.
type Sender interface {
	SendLLMTokenUsage(ctx context.Context, u gosdkmetric.LLMTokenUsage) error
	SendMultiContext(ctx context.Context, metrics []gosdkmetric.Metric) error
}

// Recorder converts provider.UsageRecord into gosdk LLMTokenUsage samples.
type Recorder struct {
	Service string
	Sender  Sender
}

// Install routes all chat usage of this process to url under the given
// service label. An empty url disables recording.
func Install(service, url string) {
	if url == "" || service == "" {
		provider.SetUsageRecorder(nil)
		return
	}
	provider.SetUsageRecorder(&Recorder{Service: service, Sender: gosdkmetric.NewMetricService(url)})
}

// RecordUsage pushes in the background; failures only log.
func (r *Recorder) RecordUsage(ctx context.Context, rec provider.UsageRecord) {
	usage := Convert(r.Service, rec)
	go func() {
		pushCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), PUSH_TIMEOUT)
		defer cancel()
		if err := r.Sender.SendLLMTokenUsage(pushCtx, usage); err != nil {
			slog.Warn("usagemetric: send llm token metric failed",
				"service", usage.Service, "provider", usage.Provider,
				"model", usage.Model, "operation", usage.Operation, "err", err)
		}
		if rec.Status != "" {
			reqTags := map[string]string{
				"service":   r.Service,
				"provider":  rec.Provider,
				"model":     rec.Model,
				"operation": rec.Operation,
				"status":    rec.Status,
			}
			for k, v := range rec.Tags {
				if k != "" && v != "" {
					if _, exists := reqTags[k]; !exists {
						reqTags[k] = v
					}
				}
			}
			if err := r.Sender.SendMultiContext(pushCtx, []gosdkmetric.Metric{{
				Name:  "llm_requests",
				Time:  time.Now(),
				Value: 1,
				Tags:  reqTags,
			}}); err != nil {
				slog.Warn("usagemetric: send llm_requests metric failed",
					"service", r.Service, "provider", rec.Provider,
					"model", rec.Model, "operation", rec.Operation, "status", rec.Status, "err", err)
			}
		}
	}()
}

// Convert maps an agentsdk record onto the metric contract: input excludes
// cache reads, cost is sent only when the provider or price table knows it.
func Convert(service string, rec provider.UsageRecord) gosdkmetric.LLMTokenUsage {
	u := rec.Usage
	return gosdkmetric.LLMTokenUsage{
		Service:         service,
		Provider:        rec.Provider,
		Model:           rec.Model,
		Operation:       rec.Operation,
		InputTokens:     int64(u.InputTokens - u.InputCacheReadTokens),
		OutputTokens:    int64(u.OutputTokens),
		CacheReadTokens: int64(u.InputCacheReadTokens),
		CostUSD:         costUSD(rec.Cost),
		Tags:            rec.Tags,
	}
}

func costUSD(c core.Cost) float64 {
	if c.Status != core.COST_STATUS_EXACT && c.Status != core.COST_STATUS_ESTIMATED {
		return 0
	}
	v, err := strconv.ParseFloat(c.AmountUSD, 64)
	if err != nil {
		return 0
	}
	return v
}
