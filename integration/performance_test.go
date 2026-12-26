package integration

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func checkPerformance(t *testing.T, client *mcp.ClientSession, events <-chan *mcp.ProgressNotificationParams, project string, comp, hidden any, run func(string, obj) obj) {
	t.Helper()
	event := func(token string, n, total float64) {
		t.Helper()
		select {
		case p := <-events:
			if p.ProgressToken != token || p.Progress != n || p.Total != total || p.Message == "" {
				t.Fatalf("unexpected progress: %+v", p)
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("no progress for %s at %v", token, n)
		}
	}
	before := run("context", obj{"compId": comp})
	byFrame := run("preview", obj{"compId": comp, "frameIndices": []int{0, 1, 24}, "profileRuns": 2, "output": "timings", "remember": true, "maxEdge": 480})
	for i, want := range []string{"0", "1", "24"} {
		row := byFrame["frames"].([]any)[i].(obj)
		if row["frameIndex"] != json.Number(want) || row["repeatStable"] != true {
			t.Fatal(row)
		}
	}
	checked := run("compare_frame", obj{"compId": comp, "referenceId": byFrame["referenceId"]})
	if checked["complete"] != true || checked["needsReview"] != false {
		t.Fatal(checked)
	}
	q := &mcp.CallToolParams{Name: "ae_preview", Arguments: obj{"project": project, "compId": comp, "times": []float64{0, .5, 1}, "output": "timings", "profileRuns": 2, "maxEdge": 480}}
	q.SetProgressToken("profile")
	r, err := client.CallTool(t.Context(), q)
	if err != nil || r.IsError || len(r.Content) != 1 {
		t.Fatal("expected a timings-only response", r, err)
	}
	for i := range 7 {
		event("profile", float64(i), 6)
	}
	d := r.StructuredContent.(obj)
	perf := d["performance"].(obj)
	frames := d["frames"].([]any)
	if len(frames) != 3 || perf["runs"] != json.Number("6") || perf["checkouts"] != json.Number("6") || perf["failedRuns"] != json.Number("0") || perf["cacheHit"] != "unknown" {
		t.Fatal(perf)
	}
	var slowest float64
	for _, frame := range frames {
		runs := frame.(obj)["timings"].([]any)
		if len(runs) != 2 {
			t.Fatal(runs)
		}
		for _, sample := range runs {
			s := sample.(obj)
			render, _ := s["renderMs"].(json.Number).Float64()
			plugin, _ := s["pluginMs"].(json.Number).Float64()
			trip, _ := s["roundTripMs"].(json.Number).Float64()
			if render < 0 || plugin < render || trip+0.01 < plugin {
				t.Fatal(s)
			}
			slowest = max(slowest, render)
		}
	}
	reported, _ := perf["slowest"].(obj)["renderMs"].(json.Number).Float64()
	if slowest != reported {
		t.Fatal(perf)
	}
	t.Logf("6 AE checkouts, slowest %+v, 7 progress events", perf["slowest"])
	isolated := run("preview", obj{"compId": comp, "layerId": hidden, "time": 1, "output": "timings"})
	if isolated["performance"].(obj)["checkouts"] != json.Number("0") || isolated["frames"].([]any)[0].(obj)["timings"].([]any)[0].(obj)["renderMs"] != nil {
		t.Fatal("hidden layer reported a render", isolated)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	batch := &mcp.CallToolParams{Name: "ae_preview", Arguments: obj{"project": project, "compId": comp, "times": []float64{0, .25, .5, .75, 1, 1.25, 1.5, 1.75, 2}, "output": "timings", "profileRuns": 3}}
	batch.SetProgressToken("stop")
	done := make(chan error, 1)
	go func() {
		_, err := client.CallTool(ctx, batch)
		done <- err
	}()
	event("stop", 0, 27)
	event("stop", 1, 27)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal("expected cancelled call", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("client did not return after cancellation")
	}
	after := run("context", obj{"compId": comp})
	if before["comp"].(obj)["time"] != after["comp"].(obj)["time"] || !slices.Equal(before["selectedLayerIds"].([]any), after["selectedLayerIds"].([]any)) {
		t.Fatal("profiling or cancellation changed playhead or selection")
	}
	t.Log("cancelled after first of 27 samples, playhead and selection intact")
}
