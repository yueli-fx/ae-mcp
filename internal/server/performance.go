package server

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The progress token belongs to one tools/call, never to an AE session or a
// remembered sequence. Requests without a token still honour cancellation.
type progressKey struct{}
type progressSink func(context.Context, float64, float64, string) error

func withProgress(ctx context.Context, req *mcp.CallToolRequest) context.Context {
	token := req.Params.GetProgressToken()
	if token == nil {
		return ctx
	}
	send := func(ctx context.Context, done, total float64, message string) error {
		return req.Session.NotifyProgress(ctx, &mcp.ProgressNotificationParams{
			ProgressToken: token, Progress: done, Total: total, Message: message,
		})
	}
	return context.WithValue(ctx, progressKey{}, progressSink(send))
}

func progress(ctx context.Context, done, total float64, message string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if send, ok := ctx.Value(progressKey{}).(progressSink); ok {
		if err := send(ctx, done, total, message); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// Nested wall-clock intervals, not additive. A transparent layer may have
// bypassed the SDK checkout altogether, represented by a null renderMs.
type frameTiming struct {
	RenderMS    *float64 `json:"renderMs"`
	PluginMS    float64  `json:"pluginMs"`
	RoundTripMS float64  `json:"roundTripMs"`
}

func millis(ms float64) float64 { return math.Round(ms*1000) / 1000 }

func readTiming(d map[string]any, layer bool, elapsed time.Duration) (frameTiming, error) {
	plugin, ok := d["pluginMs"].(float64)
	raw, present := d["renderMs"]
	invalid := errors.New("invalid preview timings. Install the matching AE MCP plugin and restart AE")
	if !ok || !present || plugin < 0 || math.IsNaN(plugin) || math.IsInf(plugin, 0) {
		return frameTiming{}, invalid
	}
	timing := frameTiming{PluginMS: millis(plugin), RoundTripMS: millis(float64(elapsed) / float64(time.Millisecond))}
	if layer && raw == nil {
		return timing, nil
	}
	render, ok := raw.(float64)
	if !ok || render < 0 || render > plugin || math.IsNaN(render) {
		return frameTiming{}, invalid
	}
	value := millis(render)
	timing.RenderMS = &value
	return timing, nil
}

type slowestRun struct {
	Time     float64 `json:"time"`
	Run      int     `json:"run"`
	RenderMS float64 `json:"renderMs"`
}

type performance struct {
	Runs        int         `json:"runs"`
	Checkouts   int         `json:"checkouts"`
	FailedRuns  int         `json:"failedRuns"`
	Slowest     *slowestRun `json:"slowest"`
	CachePolicy string      `json:"cachePolicy"`
	CacheHit    string      `json:"cacheHit"`
}

func newPerformance() *performance {
	return &performance{CachePolicy: "AE managed, no cache purge", CacheHit: "unknown"}
}

func (p *performance) record(at float64, run int, timing frameTiming) {
	p.Runs++
	if timing.RenderMS == nil {
		return
	}
	p.Checkouts++
	if p.Slowest == nil || *timing.RenderMS > p.Slowest.RenderMS {
		p.Slowest = &slowestRun{at, run, *timing.RenderMS}
	}
}

func (s *sequence) describeFrames(data map[string]any) {
	perf := newPerformance()
	rows := make([]map[string]any, 0, len(s.samples))
	review := false
	for _, f := range s.samples {
		row := f.row(s.step)
		row["width"], row["height"], row["timings"] = s.width, s.height, f.timings
		if len(f.timings) > 1 {
			row["repeatStable"] = len(f.unstableRuns) == 0
			if len(f.unstableRuns) > 0 {
				row["unstableRuns"] = f.unstableRuns
				review = true
			}
		}
		rows = append(rows, row)
		for i, timing := range f.timings {
			perf.record(f.at, i+1, timing)
		}
	}
	data["frames"], data["performance"] = rows, perf
	data["needsReview"] = review
}
