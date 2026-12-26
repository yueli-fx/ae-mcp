package motion

import (
	"context"
	"image"
	"image/color"
	"slices"
	"testing"
)

func sample(v, a byte) *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, 8, 4))
	for y := range 4 {
		for x := range 8 {
			im.SetNRGBA(x, y, color.NRGBA{v, v, v, a})
		}
	}
	return im
}
func TestVisibleDistanceAndReturns(t *testing.T) {
	transparent, hidden := sample(0, 0), sample(255, 0)
	if distance(transparent, hidden) != 0 || distance(transparent, sample(0, 255)) != 255 || distance(sample(255, 1), sample(0, 1)) != 1 {
		t.Fatal("alpha distance")
	}
	var clip []*image.NRGBA
	for _, level := range []int{40, 40, 40, 40, 255, 40, 40, 0, 0, 160, 170, 180} {
		clip = append(clip, sample(byte(level), 255))
	}
	r, err := Analyze(t.Context(), clip, 11, 4, false)
	if err != nil || !slices.Equal(r.Excursions, []int{15}) || r.Loop != nil || !r.Review() {
		t.Fatal(r, err)
	}
	want := []Run{{Span{11, 14}, "hold"}, {Span{15, 15}, "white"}, {Span{18, 19}, "black"}}
	if !slices.Equal(r.Runs, want) || len(r.Selected) > 9 || !slices.IsSorted(r.Selected) {
		t.Fatal(r)
	}
	for _, f := range []int{11, 14, 15, 16, 22} {
		if !slices.Contains(r.Selected, f) {
			t.Fatal("missing evidence", r)
		}
	}
	r, err = Analyze(t.Context(), []*image.NRGBA{transparent, hidden, transparent}, 12, 3, false)
	if err != nil || len(r.Runs) != 1 || r.Runs[0] != (Run{Span{12, 14}, "transparent"}) || len(r.Largest) != 0 {
		t.Fatal(r)
	}
}
func TestMotionLoopAndCuts(t *testing.T) {
	for _, tc := range []struct {
		level        []byte
		jump, repeat bool
	}{
		{[]byte{20, 40, 60, 80, 100, 120}, true, false},
		{[]byte{20, 50, 80, 85, 55, 20}, false, true},
		{[]byte{40, 40, 40, 170, 170, 170}, false, false},
		{[]byte{20, 20, 20, 20, 20}, false, false},
	} {
		var frames []*image.NRGBA
		for _, v := range tc.level {
			frames = append(frames, sample(v, 255))
		}
		r, err := Analyze(t.Context(), frames, 2, 4, true)
		if err != nil || r.Loop.LargeJump != tc.jump || r.Loop.RepeatedEndpoint != tc.repeat || len(r.Excursions) != 0 {
			t.Fatal(r, err)
		}
	}
}
func TestReviewCancellationAndMixedGeometry(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	frames := []*image.NRGBA{sample(90, 255), sample(100, 255), sample(120, 255)}
	if _, err := Analyze(ctx, frames, 1, 4, true); err != context.Canceled {
		t.Fatal(err)
	}
	frames[2] = image.NewNRGBA(image.Rect(0, 0, 4, 6))
	if _, err := Analyze(t.Context(), frames, 1, 4, false); err == nil {
		t.Fatal("mixed geometry")
	}
}
