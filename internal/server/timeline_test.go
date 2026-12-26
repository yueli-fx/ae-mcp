package server

import (
	"context"
	"encoding/json"
	"image"
	"reflect"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/yueli-fx/ae-mcp/internal/bridge"
)

func TestExactAETimeSurvivesProfilingAndComparison(t *testing.T) {
	for _, step := range []aeTime{{1, 27}, {1001, 24000}, {1001, 30000}} {
		calls := 0
		h := testBackend(func(ctx context.Context, s, op string, args any) (bridge.Result, error) {
			q := args.(frameRequest)
			calls++
			if calls == 1 {
				if q.Time != nil || q.Exact != nil || q.Frame != nil {
					t.Fatal("expected playhead")
				}
				q.Exact = &step
			} else if q.Exact == nil || *q.Exact != step || q.Time != nil || q.Frame != nil {
				t.Fatal("lost exact timestamp", q)
			}
			return sampleBackend(func(_ float64, _ *image.NRGBA, d map[string]any) error {
				d["frameDuration"] = map[string]any{"value": float64(step.Value * 2), "scale": float64(step.Scale * 2)}
				return nil
			})(ctx, s, op, q)
		})
		runs := 2
		q := previewRequest{target: target{Project: "ae/1", CompID: 3}, ProfileRuns: &runs}
		seq, err := capture(t.Context(), h, q, 9)
		if err != nil {
			t.Fatal(err)
		}
		if n, ok := seq.samples[0].clock.frameIndex(seq.step); !ok || n != 1 {
			t.Fatal(seq.samples[0].clock)
		}
		m := &frameMemory{}
		d := map[string]any{}
		if err = m.remember(seq, d); err != nil {
			t.Fatal(err)
		}
		res, _, err := m.compare(t.Context(), h, compareRequest{target: q.target, ReferenceID: d["referenceId"].(string)})
		if err != nil || calls != 3 || res.StructuredContent.(map[string]any)["complete"] != true {
			t.Fatal(res, calls, err)
		}
	}
}

func TestFrameIndicesAndRepeatEvidence(t *testing.T) {
	type obj = map[string]any
	tgt := target{Project: "ae/1", CompID: 3}
	for _, q := range []previewRequest{
		{FrameIndices: []int{}}, {FrameIndices: []int{-1}}, {FrameIndices: []int{2, 2}}, {FrameIndices: []int{2, 1}},
		{FrameIndices: []int{1}, Time: new(float64)}, {FrameIndices: []int{1}, Times: []float64{0}},
		{FrameIndices: make([]int, 10)},
	} {
		if q.validateSamples(9) == nil {
			t.Fatal("accepted invalid frame selection", q)
		}
	}
	n := 0
	h := sampleBackend(func(_ float64, im *image.NRGBA, d obj) error {
		n++
		if n == 2 {
			im.Pix[3] = 255
		} // visible change in one baseline repeat
		if n == 4 {
			im.Pix[0] = 255
		} // hidden RGB is irrelevant
		if n > 4 {
			d["renderStamp"] = "after"
		}
		return nil
	})
	c := connectTestClient(t, h, Options{})
	invoke := func(name string, args obj) obj {
		t.Helper()
		args["project"], args["compId"] = tgt.Project, tgt.CompID
		r, err := c.CallTool(t.Context(), &mcp.CallToolParams{Name: "ae_" + name, Arguments: args})
		if err != nil || r.IsError {
			t.Fatal(r, err)
		}
		return r.StructuredContent.(obj)
	}
	pre := invoke("preview", obj{"frameIndices": []int{0, 5}, "profileRuns": 2, "remember": true, "output": "timings"})
	rows := pre["frames"].([]any)
	if pre["needsReview"] != true || rows[0].(obj)["repeatStable"] != false || rows[1].(obj)["repeatStable"] != true || rows[1].(obj)["frameIndex"] != json.Number("5") {
		t.Fatal(pre)
	}
	post := invoke("compare_frame", obj{"referenceId": pre["referenceId"]})
	first := post["frames"].([]any)[0].(obj)
	if post["complete"] != true || post["needsReview"] != true || first["needsReview"] != true ||
		!reflect.DeepEqual(first["baselineUnstableRuns"], []any{json.Number("2")}) ||
		first["changeFromReference"].(obj)["changedPixels"] != json.Number("0") {
		t.Fatal(post)
	}
	motion := invoke("preview_frames", obj{"frameIndices": []int{0, 1}})
	if motion["frames"].([]any)[1].(obj)["changeFromPrevious"] == nil {
		t.Fatal(motion)
	}
}

func TestTimingOnlyReleasesPixelsAndRejectsWrongClock(t *testing.T) {
	h := sampleBackend(func(_ float64, _ *image.NRGBA, _ map[string]any) error { return nil })
	runs := 3
	q := previewRequest{target: target{Project: "ae/1", CompID: 3}, FrameIndices: []int{1, 2, 3}, ProfileRuns: &runs, Output: "timings"}
	s, err := capture(t.Context(), h, q, 9)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range s.samples {
		if f.pixels != nil || len(f.timings) != runs {
			t.Fatal("unexpected retained raster or missing timings")
		}
	}
	bad := sampleBackend(func(_ float64, _ *image.NRGBA, d map[string]any) error {
		d["frameDuration"] = map[string]any{"value": 1.0, "scale": 24.0}
		return nil
	})
	if _, err := capture(t.Context(), bad, q, 9); err == nil {
		t.Fatal("accepted frame from another rate")
	}
	q.Remember = true
	s, err = capture(t.Context(), h, q, 9)
	if err != nil {
		t.Fatal(err)
	}
	mem := &frameMemory{}
	d := map[string]any{}
	if err := mem.remember(s, d); err != nil {
		t.Fatal(err)
	}
	out, _, err := mem.compare(t.Context(), bad, compareRequest{target: q.target, ReferenceID: d["referenceId"].(string)})
	if err != nil {
		t.Fatal(err)
	}
	got := out.StructuredContent.(map[string]any)
	if got["complete"] != false || got["needsReview"] != true {
		t.Fatal(got)
	}
}
