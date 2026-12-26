package server

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/yueli-fx/ae-mcp/internal/bridge"
)

func TestProfileAndProgressOverMCP(t *testing.T) {
	type object = map[string]any
	var calls atomic.Int32
	host := sampleBackend(func(at float64, im *image.NRGBA, d object) error {
		i := calls.Add(1)
		d["renderMs"] = float64(i) / 10
		if i > 4 {
			d["renderStamp"] = "after"
			if at > 0 {
				im.Pix[3] = 255
			}
		}
		return nil
	})
	ch := make(chan *mcp.ProgressNotificationParams, 32)
	c := connectClientWithOptions(t, host, Options{}, &mcp.ClientOptions{
		ProgressNotificationHandler: func(_ context.Context, r *mcp.ProgressNotificationClientRequest) { ch <- r.Params },
	})
	call := func(name string, q object, token string, steps []float64) *mcp.CallToolResult {
		t.Helper()
		q["project"], q["compId"] = "ae/1", 3
		params := &mcp.CallToolParams{Name: "ae_" + name, Arguments: q}
		if token != "" {
			params.SetProgressToken(token)
		}
		r, err := c.CallTool(t.Context(), params)
		if err != nil || r.IsError {
			t.Fatal(name, r, err)
		}
		for _, n := range steps {
			select {
			case p := <-ch:
				if p.ProgressToken != token || p.Total != steps[len(steps)-1] || p.Progress != n || p.Message == "" {
					t.Fatal(name, p)
				}
			case <-time.After(3 * time.Second):
				t.Fatalf("no progress for %s at %v", name, n)
			}
		}
		return r
	}
	times := []int{0, 1}
	r := call("preview", object{"times": times, "profileRuns": 2, "remember": true, "output": "timings"}, "first", []float64{0, 1, 2, 3, 4})
	d := r.StructuredContent.(object)
	perf := d["performance"].(object)
	if len(r.Content) != 1 || perf["runs"] != json.Number("4") || perf["checkouts"] != json.Number("4") || perf["cacheHit"] != "unknown" {
		t.Fatal(d)
	}
	slowest := perf["slowest"].(object)
	if slowest["time"] != json.Number("1") || slowest["run"] != json.Number("2") || slowest["renderMs"] != json.Number("0.4") {
		t.Fatal(slowest)
	}
	rows := d["frames"].([]any)
	if len(rows) != 2 || len(rows[0].(object)["timings"].([]any)) != 2 {
		t.Fatal(rows)
	}
	diff := call("compare_frame", object{"referenceId": d["referenceId"], "diffLimit": 0}, "second", []float64{0, 1, 1.5, 2}).StructuredContent.(object)
	rows = diff["frames"].([]any)
	if diff["performance"].(object)["runs"] != json.Number("3") || len(rows[0].(object)["timings"].([]any)) != 1 || len(rows[1].(object)["timings"].([]any)) != 2 {
		t.Fatal(diff)
	}
	call("preview", object{"time": 0}, "", nil)
	motion := call("preview_frames", object{"times": times, "profileRuns": 2}, "motion", []float64{0, 1, 2, 3, 4})
	if len(motion.Content) != 3 || calls.Load() != 12 {
		t.Fatal("wrong image count or unsolicited repeat")
	}
}

func TestProfileRejectsInvalidTiming(t *testing.T) {
	for _, d := range []map[string]any{{"pluginMs": 1.0}, {"pluginMs": 1.0, "renderMs": nil}, {"pluginMs": 0.5, "renderMs": 0.6}, {"pluginMs": 1.0, "renderMs": -1.0}} {
		if _, err := readTiming(d, false, time.Millisecond); err == nil {
			t.Fatal(d)
		}
	}
	empty, err := readTiming(map[string]any{"renderMs": nil, "pluginMs": 0.75}, true, 2*time.Millisecond)
	if err != nil || empty.RenderMS != nil || empty.PluginMS != .75 || empty.RoundTripMS != 2 {
		t.Fatal(empty, err)
	}
	for _, runs := range []int{0, -1, 6} {
		if _, err := capture(t.Context(), nil, previewRequest{ProfileRuns: &runs}, 9); err == nil {
			t.Fatal("accepted invalid profileRuns", runs)
		}
	}
}

func TestProfilePinsTimeAndFirstImage(t *testing.T) {
	var seen []float64
	host := testBackend(func(ctx context.Context, session, op string, args any) (bridge.Result, error) {
		q := args.(frameRequest)
		if q.Time == nil && q.Exact == nil {
			at := 0.25 + float64(len(seen))
			q.Time = &at
		}
		return sampleBackend(func(at float64, img *image.NRGBA, d map[string]any) error {
			seen = append(seen, at)
			img.Pix[3] = byte(len(seen))
			return nil
		})(ctx, session, op, q)
	})
	runs := 3
	s, err := capture(t.Context(), host, previewRequest{target: target{Project: "ae/1", CompID: 3}, ProfileRuns: &runs}, 9)
	if err != nil || !reflect.DeepEqual(seen, []float64{.25, .25, .25}) || len(s.samples) != 1 || s.samples[0].pixels.Pix[3] != 1 {
		t.Fatal(seen, err)
	}
}

func TestCancelStopsBeforeComparisonRepeat(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ref := target{Project: "ae/1", CompID: 3}
	seq, err := capture(ctx, sampleBackend(func(float64, *image.NRGBA, map[string]any) error { return nil }), previewRequest{target: ref, Times: []float64{0, 1}}, 9)
	if err != nil {
		t.Fatal(err)
	}
	mem := &frameMemory{}
	data := map[string]any{}
	if err := mem.remember(seq, data); err != nil {
		t.Fatal(err)
	}
	ctx = context.WithValue(ctx, progressKey{}, progressSink(func(_ context.Context, n, total float64, _ string) error {
		if n == .5 {
			cancel()
		}
		return nil
	}))
	calls := 0
	after := sampleBackend(func(_ float64, im *image.NRGBA, d map[string]any) error { calls++; im.Pix[3] = 255; return nil })
	res, _, err := mem.compare(ctx, after, compareRequest{target: ref, ReferenceID: data["referenceId"].(string)})
	if !errors.Is(err, context.Canceled) || res != nil || calls != 1 {
		t.Fatal(res, err, calls)
	}
}

func TestMCPClientCancellationStopsBatch(t *testing.T) {
	var calls atomic.Int32
	started, stopped := make(chan struct{}), make(chan struct{})
	host := testBackend(func(ctx context.Context, session, op string, args any) (bridge.Result, error) {
		n := calls.Add(1)
		if n == 2 {
			close(started)
			select {
			case <-ctx.Done():
				close(stopped)
			case <-time.After(5 * time.Second):
				return bridge.Result{}, errors.New("peer cancellation never arrived")
			}
		}
		// Simulate an in-flight frame completing even after cancellation.
		return sampleBackend(func(float64, *image.NRGBA, map[string]any) error { return nil })(ctx, session, op, args)
	})
	c := connectTestClient(t, host, Options{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := c.CallTool(ctx, &mcp.CallToolParams{Name: "ae_preview", Arguments: map[string]any{"project": "ae/1", "compId": 3, "times": []int{0, 1, 2}, "remember": true}})
		done <- err
	}()
	select {
	case <-started:
		cancel()
	case <-time.After(4 * time.Second):
		t.Fatal("second sample did not start")
	}
	select {
	case <-stopped:
	case <-time.After(4 * time.Second):
		t.Fatal("tool context not cancelled")
	}
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("client did not cancel: %v", err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Fatal("dispatched a later frame after cancellation")
	}
}
