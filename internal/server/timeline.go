package server

import (
	"errors"
	"math"
)

// AE uses a rational A_Time. Seconds are for display and user input, never
// the address for rechecking a frame returned by the host.
type aeTime struct {
	Value int64 `json:"value"`
	Scale int64 `json:"scale"`
}

func readTime(raw any) (aeTime, bool) {
	m, _ := raw.(map[string]any)
	v, vok := m["value"].(float64)
	s, sok := m["scale"].(float64)
	if !vok || !sok || v < 0 || v > math.MaxInt32 || s < 1 || s > math.MaxUint32 || math.Trunc(v) != v || math.Trunc(s) != s {
		return aeTime{}, false
	}
	// Reduce equivalent fractions, including zero. Products of a signed
	// 32-bit value and an unsigned 32-bit scale fit in int64.
	a, b := int64(v), int64(s)
	for b != 0 {
		a, b = b, a%b
	}
	return aeTime{int64(v) / a, int64(s) / a}, true
}

func (t aeTime) seconds() float64 { return float64(t.Value) / float64(t.Scale) }

func (t aeTime) frameIndex(step aeTime) (int64, bool) {
	n, d := t.Value*step.Scale, step.Value*t.Scale
	if d <= 0 || n%d != 0 {
		return 0, false
	}
	return n / d, true
}

// Only the host transport accepts exact ticks. Tool clients specify a
// playhead, seconds or zero-based frame numbers.
type samplePoint struct {
	Time  *float64 `json:"time,omitempty"`
	Frame *int     `json:"frame,omitempty"`
	Exact *aeTime  `json:"exact,omitempty"`
}

type frameRequest struct {
	target
	samplePoint
	MaxEdge int  `json:"maxEdge"`
	LayerID *int `json:"layerId,omitempty"`
}

func (p samplePoint) confirm(d map[string]any) (aeTime, aeTime, error) {
	t, ok := readTime(d["sampleTime"])
	step, valid := readTime(d["frameDuration"])
	if !ok || !valid || step.Value == 0 {
		return aeTime{}, aeTime{}, errors.New("missing AE time base. Install the matching AE MCP plugin and restart AE")
	}
	s, ok := d["time"].(float64)
	index, onFrame := t.frameIndex(step)
	if !ok || math.IsNaN(s) || math.Abs(t.seconds()-s) > 1e-9 ||
		p.Time != nil && math.Abs(t.seconds()-*p.Time) > 0.000005 ||
		p.Frame != nil && (!onFrame || index != int64(*p.Frame)) ||
		p.Exact != nil && *p.Exact != t {
		return aeTime{}, aeTime{}, errors.New("AE did not confirm the requested sample time or frame")
	}
	return t, step, nil
}

func (f sample) row(step aeTime) map[string]any {
	row := map[string]any{"time": f.at, "sampleTime": f.clock}
	if n, ok := f.clock.frameIndex(step); ok {
		row["frameIndex"] = n
	}
	return row
}

func (q previewRequest) count() int { return max(1, len(q.Times), len(q.FrameIndices)) }

func (q previewRequest) point(i int) samplePoint {
	if q.FrameIndices != nil {
		return samplePoint{Frame: &q.FrameIndices[i]}
	}
	if q.Times != nil {
		return samplePoint{Time: &q.Times[i]}
	}
	return samplePoint{Time: q.Time}
}
