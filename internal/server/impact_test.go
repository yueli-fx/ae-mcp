package server

import (
	"bytes"
	"context"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/yueli-fx/ae-mcp/internal/bridge"
	"github.com/yueli-fx/ae-mcp/internal/impact"
	"image"
	"image/png"
	"testing"
	"time"
)

type watchScene struct {
	stamp  string
	change map[int]bool
	drift  int
	linked bool
	calls  int
}

func (scene *watchScene) backend() testBackend {
	return func(ctx context.Context, session, op string, args any) (bridge.Result, error) {
		scene.calls++
		if op == "impact_v6" {
			var source int
			if scene.linked {
				source = 3
			}
			return bridge.Result{Data: map[string]any{"project": "test/1", "renderStamp": scene.stamp, "comps": []impact.Composition{
				{ID: 3, Layers: []impact.Layer{{ID: 1}}}, {ID: 4, Layers: []impact.Layer{{ID: 2, Source: source}}},
			}}}, nil
		}
		q := args.(frameRequest)
		return sampleBackend(func(_ float64, im *image.NRGBA, d map[string]any) error {
			d["compId"] = float64(q.CompID)
			d["renderStamp"] = scene.stamp
			if q.CompID == scene.drift {
				d["renderStamp"] = "unexpected"
			}
			im.Pix[3] = 255
			if scene.change[q.CompID] {
				im.Pix[1] = 255
			}
			return nil
		})(ctx, session, op, args)
	}
}
func TestImpactAtomicCaptureAndReview(t *testing.T) {
	ctx := t.Context()
	mem := &frameMemory{}
	scene := &watchScene{stamp: "before", linked: true, drift: 4}
	h := scene.backend()
	q := impactRequest{target: target{"test/1", 3}, LayerID: 1, Watch: []impactWatch{{3, []int{1}, "changed"}, {4, []int{0, 2}, "unchanged"}}}
	if _, err := mem.inspectImpact(ctx, h, q); err == nil || mem.used != 0 {
		t.Fatal("stored inconsistent group", err)
	}
	scene.drift = 0
	r, err := mem.inspectImpact(ctx, h, q)
	if err != nil || len(mem.groups) != 1 || mem.used != 96 {
		t.Fatal(err, mem.used)
	}
	verify := verifyImpactRequest{target: q.target, ReferenceID: r.Data["referenceId"].(string)}
	if _, err := mem.get(compareRequest{target: q.target, ReferenceID: verify.ReferenceID}); err == nil {
		t.Fatal("watch ID accepted as frame ID")
	}
	wrong := verify
	wrong.Project = "test/2"
	if _, _, err := mem.compareImpact(ctx, h, wrong); err == nil {
		t.Fatal("wrong project")
	}
	scene.stamp = "after"
	scene.change = map[int]bool{4: true}
	got, _, err := mem.compareImpact(ctx, h, verify)
	if err != nil {
		t.Fatal(err)
	}
	data := got.StructuredContent.(map[string]any)
	rows := data["watch"].([]map[string]any)
	if data["complete"] != true || data["needsReview"] != true || data["graphChanged"] != false || rows[0]["expectationMissed"] != true || rows[1]["expectationMissed"] != true || len(got.Content) != 2 {
		t.Fatal(data)
	}
	im, err := png.Decode(bytes.NewReader(got.Content[1].(*mcp.ImageContent).Data))
	if err != nil || im.Bounds().Dx() != 12 {
		t.Fatal(err)
	}
	_, before, _, _ := im.At(0, 0).RGBA()
	_, after, _, _ := im.At(4, 0).RGBA()
	red, _, _, _ := im.At(8, 0).RGBA()
	if before != 0 || after != 65535 || red != 65535 {
		t.Fatal("before/after/highlight not aligned")
	}
	scene.change = map[int]bool{3: true}
	scene.linked = false
	got, _, err = mem.compareImpact(ctx, h, verify)
	if err != nil || got.StructuredContent.(map[string]any)["graphChanged"] != true || got.StructuredContent.(map[string]any)["needsReview"] != true {
		t.Fatal(err)
	}
	scene.drift = 4
	if _, _, err := mem.compareImpact(ctx, h, verify); err == nil {
		t.Fatal("inconsistent render state")
	}
	mem.groups[0].expires = time.Now().Add(-time.Second)
	if _, _, err := mem.compareImpact(ctx, h, verify); err == nil || mem.used != 0 {
		t.Fatal("expired reference still available")
	}
}
func TestImpactPreflightAndCancel(t *testing.T) {
	mem := &frameMemory{}
	scene := &watchScene{stamp: "before"}
	h := scene.backend()
	q := impactRequest{target: target{"test/1", 3}}
	for _, bad := range [][]impactWatch{{{3, []int{1, 1}, ""}}, {{4, []int{0}, "maybe"}}, {{3, []int{1}, ""}, {3, []int{0}, ""}}} {
		q.Watch = bad
		if _, err := mem.inspectImpact(t.Context(), h, q); err == nil || scene.calls != 0 {
			t.Fatal("bad watch reached host")
		}
	}
	q.Watch = []impactWatch{{3, []int{0}, ""}, {4, []int{1}, ""}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ctx = context.WithValue(ctx, progressKey{}, progressSink(func(_ context.Context, n, total float64, msg string) error {
		if n >= 1 {
			cancel()
		}
		return nil
	}))
	if _, err := mem.inspectImpact(ctx, h, q); err == nil || scene.calls != 3 || mem.used != 0 {
		t.Fatal("partial baseline survived cancellation", scene.calls)
	}
}
