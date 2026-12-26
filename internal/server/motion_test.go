package server

import (
	"context"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/yueli-fx/ae-mcp/internal/bridge"
	"github.com/yueli-fx/ae-mcp/internal/motion"
	"image"
	"reflect"
	"slices"
	"testing"
)

type reviewScene struct {
	stamp   string
	driftAt int
	fixed   bool
	reads   int
	frames  int
}

func (s *reviewScene) call(ctx context.Context, session, op string, args any) (bridge.Result, error) {
	s.reads++
	if op == "motion_cues_v6" {
		return bridge.Result{Data: map[string]any{
			"compId": 3.0, "renderStamp": s.stamp,
			"frameDuration": map[string]any{"value": 1.0, "scale": 25.0},
			"cues":          []motionCue{{LayerID: 88, Frame: 10, Kind: "in", Time: .4}},
		}}, nil
	}
	q := args.(frameRequest)
	if op != "preview" || q.CompID != 3 {
		panic(op)
	}
	s.frames++
	return sampleBackend(func(at float64, im *image.NRGBA, d map[string]any) error {
		d["renderStamp"] = s.stamp
		if s.frames == s.driftAt {
			d["renderStamp"] = "changed"
		}
		i := int(at*25 + .5)
		for p := 0; p < len(im.Pix); p += 4 {
			im.Pix[p] = 100
			im.Pix[p+3] = 255
			if i == 10 && !s.fixed || i == 15 && s.fixed {
				im.Pix[p] = 250
			}
		}
		return nil
	})(ctx, session, op, args)
}
func TestMotionBaselineIncludesUnshownFrames(t *testing.T) {
	s := reviewScene{stamp: "before"}
	h := testBackend(s.call)
	m := &frameMemory{}
	q := motionRequest{target: target{"test/1", 3}, First: 1, Last: 24, Remember: true}
	result, _, err := m.reviewMotion(t.Context(), h, q)
	if err != nil {
		t.Fatal(err)
	}
	d := result.StructuredContent.(map[string]any)
	r := d["motion"].(motion.Report)
	if len(result.Content) != 2 || d["needsReview"] != true || !slices.Equal(r.Excursions, []int{10}) || len(d["nearbyCues"].([]motionCue)) != 1 || slices.Contains(r.Selected, 15) || s.frames != 24 || m.used != 24*32 {
		t.Fatal(d)
	}
	s.stamp = "after"
	s.fixed = true
	check := compareRequest{target: q.target, ReferenceID: d["referenceId"].(string), Regions: []region{{FrameIndex: new(10), Bounds: []int{0, 0, 7, 4}}}}
	for _, bad := range []region{{FrameIndex: new(0)}, {FrameIndex: new(10), Time: new(.4)}, {FrameIndex: new(-1)}} {
		bad.Bounds = []int{0, 0, 7, 4}
		invalid := check
		invalid.Regions = []region{bad}
		if _, _, err := m.compare(t.Context(), h, invalid); err == nil || s.frames != 24 {
			t.Fatal("bad region reached renderer")
		}
	}
	result, _, err = m.compare(t.Context(), h, check)
	if err != nil {
		t.Fatal(err)
	}
	out := result.StructuredContent.(map[string]any)
	want := []motion.Span{{First: 10, Last: 10}, {First: 15, Last: 15}}
	if out["complete"] != true || out["needsReview"] != true || !reflect.DeepEqual(out["changedRanges"], want) || !reflect.DeepEqual(out["reviewRanges"], want[1:]) || out["detailsOmitted"] != 22 || s.frames != 50 {
		t.Fatal(out)
	}
	check.Details = true
	check.Regions[0].FrameIndex = nil
	check.Regions[0].Time = new(.4)
	result, _, err = m.compare(t.Context(), h, check)
	if err != nil || len(result.StructuredContent.(map[string]any)["frames"].([]map[string]any)) != 24 {
		t.Fatal(err)
	}
}
func TestMotionValidationAndCancellation(t *testing.T) {
	s := reviewScene{stamp: "before"}
	m := &frameMemory{}
	h := testBackend(s.call)
	q := motionRequest{target: target{"test/1", 3}, First: 1, Last: 24, Remember: true}
	for _, end := range []int{-1, 1, 2, 97} {
		bad := q
		bad.Last = end
		if _, _, err := m.reviewMotion(t.Context(), h, bad); err == nil || s.reads != 0 {
			t.Fatal("invalid review reached AE")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ctx = context.WithValue(ctx, progressKey{}, progressSink(func(_ context.Context, n, total float64, msg string) error {
		if n == 2 {
			cancel()
		}
		return nil
	}))
	if _, _, err := m.reviewMotion(ctx, h, q); err == nil || m.used != 0 || s.frames != 2 {
		t.Fatal(err, s.frames)
	}
	s.driftAt = 3
	if _, _, err := m.reviewMotion(t.Context(), h, q); err == nil || m.used != 0 || s.frames != 3 {
		t.Fatal("different project from cue scan", s.frames)
	}
	s.frames = 0
	if _, _, err := m.reviewMotion(t.Context(), h, q); err == nil || m.used != 0 || s.frames != 3 {
		t.Fatal("mixed stamps")
	}
}
func TestMotionReadOnlyClient(t *testing.T) {
	s := reviewScene{stamp: "before"}
	client := connectTestClient(t, testBackend(s.call), Options{})
	out, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: "ae_review_motion", Arguments: map[string]any{"project": "test/1", "compId": 3, "firstFrame": 5, "lastFrame": 24, "loop": true}})
	if err != nil || out.IsError || len(out.Content) != 2 {
		t.Fatal(out, err)
	}
	d := out.StructuredContent.(map[string]any)
	if d["referenceId"] != nil || d["watch"] == nil || s.frames != 20 {
		t.Fatal(d)
	}
}
