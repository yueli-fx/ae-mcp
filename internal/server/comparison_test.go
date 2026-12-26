package server

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/yueli-fx/ae-mcp/internal/bridge"
)

func sampleBackend(render func(float64, *image.NRGBA, map[string]any) error) testBackend {
	return func(_ context.Context, _, op string, args any) (bridge.Result, error) {
		q := args.(frameRequest)
		clock := aeTime{0, 120000}
		switch {
		case q.Exact != nil:
			clock = *q.Exact
		case q.Frame != nil:
			clock = aeTime{int64(*q.Frame), 25}
		case q.Time != nil:
			clock.Value = int64(math.Round(*q.Time * 120000))
		default:
			return bridge.Result{}, errors.New("test host needs an explicit time")
		}
		frame := image.NewNRGBA(image.Rect(0, 0, 4, 2))
		data := map[string]any{"time": clock.seconds(), "sampleTime": map[string]any{"value": float64(clock.Value), "scale": float64(clock.Scale)}, "frameDuration": map[string]any{"value": 1.0, "scale": 25.0}, "width": 4.0, "height": 2.0, "compWidth": 7.0, "compHeight": 4.0,
			"downsample": 2.0, "compId": 3.0, "compName": "test", "renderStamp": "before", "pluginMs": 2.0, "renderMs": 1.0,
			"color": map[string]any{"format": "RGBA8 straight", "workingSpace": "profile", "projectBits": 8.0}}
		if err := render(clock.seconds(), frame, data); err != nil {
			return bridge.Result{}, err
		}
		return bridge.Result{Data: data, Image: frame}, nil
	}
}

func TestIsolatedPreviewRequiresHostConfirmation(t *testing.T) {
	id := 8
	q := previewRequest{target: target{Project: "ae/1", CompID: 3}, Times: []float64{0}, LayerID: &id}
	for _, reported := range []any{nil, 7.0, 8.0} {
		host := sampleBackend(func(_ float64, _ *image.NRGBA, d map[string]any) error {
			d["layerId"] = reported
			return nil
		})
		seq, err := capture(t.Context(), host, q, 9)
		if reported != 8.0 {
			if err == nil {
				t.Fatalf("accepted layer %v for %d", reported, id)
			}
			continue
		}
		if err != nil || seq.metadata()["layerId"] != id {
			t.Fatal("missing isolation metadata", err)
		}
	}
	q.LayerID = new(int)
	if _, err := capture(t.Context(), nil, q, 9); err == nil {
		t.Fatal("accepted zero layer ID")
	}
}

func TestSheetOriginalsAndComparison(t *testing.T) {
	var memory frameMemory
	target := target{Project: "test/1", CompID: 3}
	before := sampleBackend(func(_ float64, _ *image.NRGBA, _ map[string]any) error { return nil })
	for _, q := range []previewRequest{{target: target, Time: new(float64), Times: []float64{1}}, {target: target, Times: []float64{}}, {target: target, Times: []float64{1, 0}}, {target: target, Times: make([]float64, 10)}} {
		if _, err := capture(t.Context(), before, q, 9); err == nil {
			t.Fatalf("invalid samples: %+v", q)
		}
	}
	seq, err := capture(t.Context(), before, previewRequest{target: target, Times: []float64{0, 1, 2, 3, 4}}, 9)
	if err != nil {
		t.Fatal(err)
	}
	d, grid := seq.previews(true)
	if len(grid) != 1 || grid[0].Rect != image.Rect(0, 0, 12, 4) {
		t.Fatal("incorrect sheet")
	}
	if err := memory.remember(seq, d); err != nil {
		t.Fatal(err)
	}
	if err := memory.remember(seq, map[string]any{}); err != nil {
		t.Fatal(err)
	}
	q := compareRequest{target: target, ReferenceID: d["referenceId"].(string), Regions: []region{{Bounds: []int{0, 0, 6, 2}}}}
	after := sampleBackend(func(at float64, im *image.NRGBA, d map[string]any) error {
		d["renderStamp"] = "after"
		for i := 0; i < int(at); i++ {
			im.Pix[i*4+3] = 255
		}
		return nil
	})
	result, _, err := memory.compare(t.Context(), after, q)
	if err != nil {
		t.Fatal(err)
	}
	out := result.StructuredContent.(map[string]any)
	if out["complete"] != true || out["needsReview"] != true || !reflect.DeepEqual(out["highlightTimes"], []float64{4, 3, 2}) || len(result.Content) != 4 {
		t.Fatal(out)
	}
	rows := out["frames"].([]map[string]any)
	last := rows[4]["changeFromReference"].(frameDelta)
	if last.Pixels != 4 || last.Ratio != .5 || *last.Bounds != [4]int{0, 0, 7, 2} || *last.Outside != 1 || rows[3]["needsReview"] != false {
		t.Fatal(rows)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(result.Content[1].(*mcp.ImageContent).Data))
	if err != nil || cfg.Width != 4 || cfg.Height != 2 {
		t.Fatal("expected original sample dimensions")
	}
	q.CompID++
	if _, err := memory.get(q); err == nil {
		t.Fatal("accepted a different target")
	}
	q.CompID--
	memory.groups[0].expires = time.Now().Add(-time.Second)
	if _, err := memory.get(q); err == nil || memory.used != memory.groups[0].size {
		t.Fatal("expired reference retained")
	}
	memory.prune(time.Now(), memoryLimit)
	if memory.used != 0 || len(memory.groups) != 0 {
		t.Fatal("did not free memory for incoming reference")
	}
}

func TestDownsampledCellUsesRectangleUnion(t *testing.T) {
	a, b := image.NewNRGBA(image.Rect(0, 0, 1, 1)), image.NewNRGBA(image.Rect(0, 0, 1, 1))
	b.Pix[3] = 255
	g := geometry{compWidth: 4, compHeight: 3, downsample: 4}
	rs := []image.Rectangle{image.Rect(0, 0, 2, 3), image.Rect(2, 0, 4, 2), image.Rect(2, 2, 4, 3)}
	if *difference(a, b, nil, g, 0, rs).Outside != 0 {
		t.Fatal("adjacent rectangles should cover the cell")
	}
	rs[2] = image.Rect(1, 2, 3, 3)
	if *difference(a, b, nil, g, 0, rs).Outside != 1 {
		t.Fatal("missing corner hidden by overlapping rectangles")
	}
}

func TestIncompleteNoisyAndMismatchedSamples(t *testing.T) {
	var memory frameMemory
	ref := target{Project: "test/1", CompID: 3}
	h := sampleBackend(func(_ float64, _ *image.NRGBA, _ map[string]any) error { return nil })
	seq, err := capture(t.Context(), h, previewRequest{target: ref, Times: []float64{0, 1, 2, 3}}, 9)
	if err != nil {
		t.Fatal(err)
	}
	d := map[string]any{}
	if err := memory.remember(seq, d); err != nil {
		t.Fatal(err)
	}
	var calls byte
	after := sampleBackend(func(at float64, im *image.NRGBA, d map[string]any) error {
		d["renderStamp"] = "after"
		switch at {
		case 0:
			return errors.New("host unavailable")
		case 1:
			d["color"].(map[string]any)["workingSpace"] = "changed profile"
		case 2:
			calls++
			im.Pix[3] = calls * 50
		case 3:
			im.Pix[0] = 255
			im.Pix[7] = 2 // hidden RGB and below threshold
		}
		return nil
	})
	out, _, err := memory.compare(t.Context(), after, compareRequest{target: ref, ReferenceID: d["referenceId"].(string), Threshold: 2, DiffLimit: new(int), Regions: []region{{Bounds: []int{4, 0, 7, 4}}}})
	if err != nil {
		t.Fatal(err)
	}
	data := out.StructuredContent.(map[string]any)
	rows := data["frames"].([]map[string]any)
	if reasons, ok := rows[2]["reasons"].([]string); !ok || len(reasons) != 2 {
		t.Fatalf("lost one review reason: %v", rows[2])
	}
	if len(out.Content) != 1 || data["needsReview"] != true || data["complete"] != false || len(rows) != 4 {
		t.Fatal(data)
	}
	for _, row := range rows[:3] {
		if row["reason"] == nil || row["needsReview"] != true {
			t.Fatal(row)
		}
	}
	if rows[0]["changeFromReference"] != nil || rows[1]["changeFromReference"] != nil || rows[3]["changeFromReference"].(frameDelta).Pixels != 0 {
		t.Fatal(rows)
	}
}
