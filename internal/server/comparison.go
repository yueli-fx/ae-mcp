package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Clients with an artifact store can supply the original PNG after a restart.
// An agent only needs the opaque ID returned by ae_preview(remember:true).
type savedFrame struct {
	target
	Time       float64 `json:"time"`
	CompWidth  int     `json:"compWidth"`
	CompHeight int     `json:"compHeight"`
	Downsample int     `json:"downsample"`
	PNG        string  `json:"png" jsonschema:"Original base64-encoded AE MCP preview PNG. No file paths."`
}

func (f *savedFrame) pixels(bounds image.Rectangle) (*image.NRGBA, error) {
	raw, err := base64.StdEncoding.DecodeString(f.PNG)
	if err != nil {
		return nil, errors.New("supply a base64-encoded preview PNG")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width != bounds.Dx() || cfg.Height != bounds.Dy() {
		return nil, errors.New("reference PNG must have the same preview dimensions")
	}
	src, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	if n, ok := src.(*image.NRGBA); ok {
		return n, nil
	}
	out := image.NewNRGBA(bounds)
	draw.Draw(out, bounds, src, image.Point{}, draw.Src)
	return out, nil
}

const (
	referenceTTL = 15 * time.Minute
	memoryLimit  = 160 << 20
	groupLimit   = 16
)

type reference struct {
	id      string
	expires time.Time
	size    int
	*sequence
	impact *impactBaseline
}
type frameMemory struct {
	mu     sync.Mutex
	groups []reference // oldest first
	used   int
}

func (m *frameMemory) prune(now time.Time, extra int) {
	for len(m.groups) > 0 && (!now.Before(m.groups[0].expires) || m.used+extra > memoryLimit || extra > 0 && len(m.groups) >= groupLimit) {
		m.used -= m.groups[0].size
		m.groups[0] = reference{}
		m.groups = m.groups[1:]
	}
}

func (m *frameMemory) remember(s *sequence, d map[string]any) error {
	return m.store(reference{size: s.byteSize(), sequence: s}, d)
}

func (s *sequence) byteSize() int {
	n := 0
	for _, f := range s.samples {
		n += cap(f.pixels.Pix)
	}
	return n
}

func (m *frameMemory) store(ref reference, d map[string]any) error {
	n := ref.size
	if n > memoryLimit {
		return errors.New("reference exceeds memory budget. Reduce maxEdge or time count")
	}
	var token [16]byte
	rand.Read(token[:])
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	m.prune(now, n)
	ref.id, ref.expires = hex.EncodeToString(token[:]), now.Add(referenceTTL)
	m.groups = append(m.groups, ref)
	m.used += n
	d["referenceId"], d["expiresAt"] = ref.id, ref.expires.UTC()
	return nil
}

func (m *frameMemory) lookupReference(id string) reference {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prune(time.Now(), 0)
	for _, r := range m.groups {
		if id == r.id {
			return r
		}
	}
	return reference{}
}

func (m *frameMemory) get(q compareRequest) (*sequence, error) {
	if r := m.lookupReference(q.ReferenceID); r.sequence != nil && q.target == r.target {
		return r.sequence, nil
	}
	return nil, errors.New("reference expired, evicted, or unavailable for this project and composition. Capture ae_preview with remember:true before editing")
}

type region struct {
	Time       *float64 `json:"time,omitempty" jsonschema:"A remembered sample in seconds. Use either time or frameIndex. Omit both for all samples."`
	FrameIndex *int     `json:"frameIndex,omitempty" jsonschema:"An exact remembered frame number from composition start, zero-based."`
	Bounds     []int    `json:"bounds" jsonschema:"[left,top,right,bottom) in full composition pixels. Allow margin for blur, shadows and downsampling."`
}

type compareRequest struct {
	target
	ReferenceID string   `json:"referenceId" jsonschema:"ID from ae_preview or ae_review_motion with remember:true in this process."`
	Details     bool     `json:"details,omitempty" jsonschema:"For a motion review baseline include every frame row in addition to the range summary."`
	Regions     []region `json:"regions,omitempty" jsonschema:"Union of expected change rectangles. When supplied, frames without a matching region allow no changes."`
	Threshold   int      `json:"threshold,omitempty" jsonschema:"Count pixels with a visible channel difference greater than this 0–255 tolerance. Default 0."`
	DiffLimit   *int     `json:"diffLimit,omitempty" jsonschema:"0–9 pink highlight PNGs for largest changes, default 3. Set 0 for data only."`
}

func (q compareRequest) regions(s *sequence) ([][]image.Rectangle, error) {
	if len(q.Regions) > 32 {
		return nil, errors.New("choose up to 32 expected regions")
	}
	result := make([][]image.Rectangle, len(s.samples))
	if len(q.Regions) > 0 {
		for i := range result {
			result[i] = []image.Rectangle{}
		}
	}
	for _, r := range q.Regions {
		if r.FrameIndex != nil && (r.Time != nil || *r.FrameIndex < 0) {
			return nil, errors.New("use either a nonnegative frameIndex or a time for a region")
		}
		b := r.Bounds
		if len(b) != 4 || b[0] < 0 || b[1] < 0 || b[2] > s.compWidth || b[3] > s.compHeight || b[0] >= b[2] || b[1] >= b[3] {
			return nil, errors.New("bounds must be nonempty half-open rectangles in original composition pixels")
		}
		found := false
		for i, f := range s.samples {
			if r.FrameIndex != nil {
				n, ok := f.clock.frameIndex(s.step)
				if !ok || n != int64(*r.FrameIndex) {
					continue
				}
			} else if r.Time != nil && math.Abs(*r.Time-f.at) > 0.000005 {
				continue
			}
			result[i] = append(result[i], image.Rect(b[0], b[1], b[2], b[3]))
			found = true
		}
		if !found {
			return nil, errors.New("region frameIndex or time must match a remembered sample")
		}
	}
	return result, nil
}

type frameDelta struct {
	Pixels  int     `json:"changedPixels"`
	Ratio   float64 `json:"changedRatio"`
	Bounds  *[4]int `json:"bounds,omitempty"`
	Outside *int    `json:"outsidePixels,omitempty"`
}

// Sweep each vertical strip where rectangle membership is constant. The
// rectangles are sorted by top, so even overlaps cannot fill an actual gap.
func covered(cell image.Rectangle, regions []image.Rectangle) bool {
	for x := cell.Min.X; x < cell.Max.X; {
		next, y := cell.Max.X, cell.Min.Y
		for _, r := range regions {
			if r.Min.Y > y {
				break
			}
			if x < r.Min.X || x >= r.Max.X || r.Max.Y <= y {
				continue
			}
			y = r.Max.Y
			next = min(next, r.Max.X)
			if y >= cell.Max.Y {
				break
			}
		}
		if y < cell.Max.Y {
			return false
		}
		x = next
	}
	return true
}

// Count preview samples, reporting their footprints in the caller's coordinate system.
func difference(before, after, highlight *image.NRGBA, g geometry, threshold int, regions []image.Rectangle) frameDelta {
	var delta frameDelta
	if regions != nil {
		delta.Outside = new(int)
		sort.Slice(regions, func(i, j int) bool { return regions[i].Min.Y < regions[j].Min.Y })
	}
	var bounds image.Rectangle
	scale := g.downsample
	for y := 0; y < after.Rect.Dy(); y++ {
		a, b := before.Pix[y*before.Stride:], after.Pix[y*after.Stride:]
		for x := 0; x < after.Rect.Dx(); x++ {
			i := x * 4
			if highlight != nil {
				shade := uint8(24 + ((int(b[i])+2*int(b[i+1])+int(b[i+2]))*int(b[i+3]))/(4*255*3))
				copy(highlight.Pix[y*highlight.Stride+i:], []byte{shade, shade, shade, 255})
			}
			if a[i+3] == 0 && b[i+3] == 0 {
				continue
			}
			changed := false
			for j := i; j < i+4; j++ {
				v := int(a[j]) - int(b[j])
				if v > threshold || v < -threshold {
					changed = true
					break
				}
			}
			if !changed {
				continue
			}
			cell := image.Rect(x*scale, y*scale, min((x+1)*scale, g.compWidth), min((y+1)*scale, g.compHeight))
			bounds = bounds.Union(cell)
			delta.Pixels++
			if regions != nil && !covered(cell, regions) {
				(*delta.Outside)++
			}
			if highlight != nil {
				copy(highlight.Pix[y*highlight.Stride+i:], []byte{255, 98, 175, 255})
			}
		}
	}
	if delta.Pixels > 0 {
		delta.Bounds = &[4]int{bounds.Min.X, bounds.Min.Y, bounds.Max.X, bounds.Max.Y}
		delta.Ratio = float64(delta.Pixels) / float64(after.Rect.Dx()*after.Rect.Dy())
	}
	return delta
}

func (m *frameMemory) compare(ctx context.Context, host Backend, q compareRequest) (*mcp.CallToolResult, any, error) {
	ref, err := m.get(q)
	if err != nil {
		return nil, nil, err
	}
	data, images, err := compareSequence(ctx, host, q, ref, ref.motionReview)
	if err != nil {
		return nil, nil, err
	}
	if ref.motionReview {
		summarizeReview(data, q.Details)
	}
	content, err := encodeImages(ctx, images)
	return imageResult(data, content, err)
}

func compareSequence(ctx context.Context, host Backend, q compareRequest, ref *sequence, strip bool) (map[string]any, []*image.NRGBA, error) {
	limit := 3
	if q.DiffLimit != nil {
		limit = *q.DiffLimit
	}
	if limit < 0 || limit > 9 || q.Threshold < 0 || q.Threshold > 255 {
		return nil, nil, errors.New("choose diffLimit 0–9 and threshold 0–255")
	}
	regions, err := q.regions(ref)
	if err != nil {
		return nil, nil, err
	}
	data := ref.metadata()
	data["referenceId"], data["referenceStamp"] = q.ReferenceID, ref.stamp
	delete(data, "renderStamp")
	data["threshold"] = q.Threshold
	data["boundsUnit"] = "composition pixels [left,top,right,bottom)"
	data["countUnit"] = "sampled pixels"
	data["scope"] = "Only these samples and threshold. Check possible particle or noise changes visually."
	rows := []map[string]any{}
	type change struct {
		index, count int
		image        *image.NRGBA
	}
	var top []change
	complete, review := true, false
	var stamp string
	perf := newPerformance()
	data["performance"] = perf
	total := float64(len(ref.samples))
	for i, before := range ref.samples {
		if err := progress(ctx, float64(i), total, fmt.Sprintf("Comparing frame %d/%d at %g s", i+1, len(ref.samples), before.at)); err != nil {
			return nil, nil, err
		}
		row := before.row(ref.step)
		row["needsReview"] = false
		rows = append(rows, row)
		var timings []frameTiming
		resample := func() (*sequence, error) {
			current, err := render(ctx, host, q.target, ref.maxEdge, samplePoint{Exact: &before.clock}, ref.layerID)
			if err != nil {
				perf.FailedRuns++
				return nil, err
			}
			timing := current.samples[0].timings[0]
			timings = append(timings, timing)
			row["timings"] = timings
			perf.record(before.at, len(timings), timing)
			return current, nil
		}
		var reasons []string
		flag := func(reason string) {
			reasons = append(reasons, reason)
			row["needsReview"], row["reasons"], row["reason"], review = true, reasons, strings.Join(reasons, ". "), true
		}
		if len(before.unstableRuns) > 0 {
			row["baselineUnstableRuns"] = before.unstableRuns
			flag("baseline repeat samples differed before editing")
		}
		now, err := resample()
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		if err != nil {
			flag(err.Error())
			complete = false
			continue
		}
		if now.geometry != ref.geometry {
			flag("frame duration, dimensions, downsample or color settings changed")
			complete = false
			continue
		}
		if stamp == "" {
			stamp = now.stamp
			data["renderStamp"], data["compName"] = stamp, now.name
		}
		if now.stamp != stamp {
			flag("project changed between samples")
			complete = false
			continue
		}
		pixels := now.samples[0].pixels
		delta := difference(before.pixels, pixels, nil, ref.geometry, q.Threshold, regions[i])
		row["changeFromReference"] = delta
		if delta.Pixels == 0 {
			continue
		}
		if delta.Outside != nil && *delta.Outside > 0 {
			flag("changes outside expected regions")
		}
		// One independent request can expose non-repeatable renders. A cached hit
		// cannot prove deterministic output or rule out particles between frames.
		if err := progress(ctx, float64(i)+0.5, total, fmt.Sprintf("Rechecking frame %d/%d at %g s", i+1, len(ref.samples), before.at)); err != nil {
			return nil, nil, err
		}
		again, err := resample()
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		switch {
		case err != nil:
			flag("repeat sample failed: " + err.Error())
			complete = false
		case again.geometry != ref.geometry || again.stamp != stamp:
			flag("conditions changed on resampling")
			complete = false
		case difference(pixels, again.samples[0].pixels, nil, ref.geometry, q.Threshold, nil).Pixels > 0:
			flag("unstable repeat sample, possible noise or particles")
		case stamp == ref.stamp:
			flag("pixels changed without a render stamp change, check for noise or particles")
		}
		if limit > 0 {
			top = append(top, change{i, delta.Pixels, pixels})
			sort.SliceStable(top, func(i, j int) bool { return top[i].count > top[j].count })
			if len(top) > limit {
				top[limit] = change{}
				top = top[:limit]
			}
		}
	}
	images := []*image.NRGBA{}
	times := []float64{}
	for _, item := range top {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		i := item.index
		highlight := image.NewNRGBA(item.image.Rect)
		difference(ref.samples[i].pixels, item.image, highlight, ref.geometry, q.Threshold, nil)
		if strip {
			panel := image.NewNRGBA(image.Rect(0, 0, 3*ref.width, ref.height))
			for col, im := range []*image.NRGBA{ref.samples[i].pixels, item.image, highlight} {
				draw.Draw(panel, im.Rect.Add(image.Pt(col*ref.width, 0)), im, image.Point{}, draw.Src)
			}
			highlight = panel
		}
		images = append(images, highlight)
		times = append(times, ref.samples[i].at)
	}
	data["complete"], data["needsReview"], data["frames"], data["highlightTimes"] = complete, review, rows, times
	if err := progress(ctx, total, total, fmt.Sprintf("Processed %d time points, %d failed samples", len(rows), perf.FailedRuns)); err != nil {
		return nil, nil, err
	}
	return data, images, nil
}

func (m *frameMemory) register(s *mcp.Server, host Backend) {
	mcp.AddTool(s, readTool("preview", "Preview a composition or 2D layer without moving the playhead. Use output=timings and profileRuns to locate slow frames. AE cache hits are unknown. Remember originals before an edit for ae_compare_frame."),
		func(ctx context.Context, req *mcp.CallToolRequest, q previewRequest) (*mcp.CallToolResult, any, error) {
			ctx = withProgress(ctx, req)
			if q.Output != "" && q.Output != "frames" && q.Output != "sheet" && q.Output != "timings" {
				return nil, nil, errors.New("choose output frames, sheet or timings")
			}
			seq, err := capture(ctx, host, q, 9)
			if err != nil {
				return nil, nil, err
			}
			d, images := seq.previews(q.Output == "sheet")
			if q.Output == "timings" {
				images = nil
			}
			content, err := encodeImages(ctx, images)
			if err == nil && q.Remember {
				err = m.remember(seq, d)
			}
			return imageResult(d, content, err)
		})
	mcp.AddTool(s, readTool("compare_frame", "Resample a remembered set after editing. Motion review references cover the full interval and return changedRanges with before/after/highlight strips. Preview references return per-time deltas and pink highlights. Equality only covers sampled times and threshold."),
		func(ctx context.Context, req *mcp.CallToolRequest, q compareRequest) (*mcp.CallToolResult, any, error) {
			return m.compare(withProgress(ctx, req), host, q)
		})
}
