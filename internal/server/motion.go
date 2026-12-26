package server

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"math"
	"sort"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/yueli-fx/ae-mcp/internal/motion"
)

type motionRequest struct {
	target
	First      int  `json:"firstFrame" jsonschema:"First frame, zero-based from composition start. Choose 3–96 consecutive frames."`
	Last       int  `json:"lastFrame" jsonschema:"Last frame inclusive. All frames in the interval will be rendered."`
	LayerID    *int `json:"layerId,omitempty" jsonschema:"Optional isolated 2D layer. Omit to inspect the actual output."`
	MaxEdge    int  `json:"maxEdge,omitempty" jsonschema:"128–384 preview pixels. Default 256."`
	HoldFrames int  `json:"holdFrames,omitempty" jsonschema:"Report exact stills of this many frames or longer. Default 4, minimum 2."`
	Loop       bool `json:"loop,omitempty" jsonschema:"Also inspect the last-to-first transition. Use only for a loop."`
	Remember   bool `json:"remember,omitempty" jsonschema:"Retain every original in the interval for ae_compare_frame, including frames not shown in the sheet."`
}
type motionCue struct {
	LayerID int     `json:"layerId"`
	Frame   int     `json:"frameIndex"`
	Kind    string  `json:"kind"`
	Time    float64 `json:"time"`
}
type motionClock struct {
	CompID      int
	LayerID     int
	RenderStamp string
	Cues        []motionCue
	Limited     bool
}

func (q motionRequest) inspect(ctx context.Context, host Backend) (motionClock, aeTime, error) {
	var clock motionClock
	var step aeTime
	session, key, _ := strings.Cut(q.Project, "/")
	if session == "" || key == "" || q.CompID <= 0 || q.LayerID != nil && *q.LayerID <= 0 {
		return clock, step, errors.New("select a project and composition, with an optional layer ID")
	}
	if q.First < 0 || q.Last < q.First || q.Last > math.MaxInt32 || q.Last-q.First < 2 || q.Last-q.First >= 96 {
		return clock, step, errors.New("choose 3–96 consecutive frames including firstFrame and lastFrame")
	}
	if q.HoldFrames < 2 || q.HoldFrames > 96 || q.MaxEdge < 128 || q.MaxEdge > 384 {
		return clock, step, errors.New("choose holdFrames 2–96 and maxEdge 128–384")
	}
	r, err := host.Call(ctx, session, "motion_cues_v6", q)
	if err != nil {
		return clock, step, err
	}
	raw, err := json.Marshal(r.Data)
	if err != nil {
		return clock, step, err
	}
	step, valid := readTime(r.Data["frameDuration"])
	want := 0
	if q.LayerID != nil {
		want = *q.LayerID
	}
	if json.Unmarshal(raw, &clock) != nil || !valid || step.Value == 0 || clock.RenderStamp == "" || clock.CompID != q.CompID || clock.LayerID != want || clock.Cues == nil {
		return clock, step, errors.New("incomplete motion timing. Install the matching AE MCP plugin and restart AE")
	}
	for _, c := range clock.Cues {
		if c.Frame < q.First || c.Frame > q.Last || c.LayerID <= 0 || want != 0 && c.LayerID != want || c.Kind != "in" && c.Kind != "out" && c.Kind != "opacityKey" {
			return clock, step, errors.New("unexpected motion timeline cue")
		}
	}
	return clock, step, nil
}

// Prioritize events immediately next to a visual finding. Do not imply
// causation: layers can be occluded, expression-driven or used as mattes.
func (c motionClock) nearby(r motion.Report) ([]motionCue, bool) {
	focus := map[int]bool{}
	for _, s := range r.Runs {
		focus[s.First] = true
		focus[s.Last+1] = true
	}
	for _, f := range r.Excursions {
		focus[f] = true
	}
	for _, t := range r.Largest {
		focus[t.To] = true
	}
	if r.Loop != nil {
		focus[r.Loop.To] = true
		focus[r.Loop.From] = true
	}
	cues := []motionCue{}
	for _, e := range c.Cues {
		if focus[e.Frame] || focus[e.Frame-1] || focus[e.Frame+1] {
			cues = append(cues, e)
		}
	}
	sort.SliceStable(cues, func(i, j int) bool {
		if focus[cues[i].Frame] != focus[cues[j].Frame] {
			return focus[cues[i].Frame]
		}
		return cues[i].Frame < cues[j].Frame
	})
	limited := c.Limited || len(cues) > 48
	cues = cues[:min(48, len(cues))]
	sort.SliceStable(cues, func(i, j int) bool { return cues[i].Frame < cues[j].Frame })
	return cues, limited
}

func (m *frameMemory) reviewMotion(ctx context.Context, host Backend, q motionRequest) (*mcp.CallToolResult, any, error) {
	if q.MaxEdge == 0 {
		q.MaxEdge = 256
	}
	if q.HoldFrames == 0 {
		q.HoldFrames = 4
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	clock, step, err := q.inspect(ctx, host)
	if err != nil {
		return nil, nil, err
	}
	indices := make([]int, q.Last-q.First+1)
	for i := range indices {
		indices[i] = q.First + i
	}
	seq, err := captureChecked(ctx, host, previewRequest{target: q.target, MaxEdge: q.MaxEdge, LayerID: q.LayerID, FrameIndices: indices}, 96, clock.RenderStamp)
	if err != nil {
		return nil, nil, err
	}
	if step != seq.step {
		return nil, nil, errors.New("frame duration changed since timeline inspection. Scan again")
	}
	seq.motionReview = true
	pixels := make([]*image.NRGBA, len(indices))
	perf := newPerformance()
	for i, s := range seq.samples {
		pixels[i] = s.pixels
		perf.record(s.at, 1, s.timings[0])
	}
	report, err := motion.Analyze(ctx, pixels, q.First, q.HoldFrames, q.Loop)
	if err != nil {
		return nil, nil, err
	}
	data := seq.metadata()
	data["firstFrame"], data["lastFrame"], data["frameCount"] = q.First, q.Last, len(indices)
	data["motion"], data["needsReview"], data["performance"] = report, report.Review(), perf
	data["nearbyCues"], data["cuesLimited"] = clock.nearby(report)
	data["scope"] = "All frames in this interval at preview resolution. The chart shows relative adjacent changes. A return, hold or seam is a review cue, not proof of a defect. Nearby layer events are timing only."
	if q.LayerID == nil {
		data["watch"] = impactWatch{CompID: q.CompID, FrameIndices: report.Selected, Expect: "inspect"}
	}
	sheet := report.Sheet(pixels, q.First)
	content, err := encodeImages(ctx, []*image.NRGBA{sheet})
	if err == nil && q.Remember {
		err = m.remember(seq, data)
	}
	return imageResult(data, content, err)
}

func (m *frameMemory) registerMotion(s *mcp.Server, host Backend) {
	mcp.AddTool(s, readTool("review_motion", "Scan every frame in a short interval for flashes, transparent or solid frames, holds and optional loop seams. Returns a numbered sheet, nearby timeline events and a suggested ae_impact watch entry for a full comp. Remember all frames to verify a fix with ae_compare_frame."),
		func(ctx context.Context, req *mcp.CallToolRequest, q motionRequest) (*mcp.CallToolResult, any, error) {
			return m.reviewMotion(withProgress(ctx, req), host, q)
		})
}

func addFrame(spans []motion.Span, f int) []motion.Span {
	if n := len(spans); n > 0 && spans[n-1].Last+1 == f {
		spans[n-1].Last = f
		return spans
	}
	return append(spans, motion.Span{First: f, Last: f})
}

// Keep long reviews usable within a model's context window. The comparison
// itself has already processed every frame, not just the illustration.
func summarizeReview(d map[string]any, details bool) {
	rows := d["frames"].([]map[string]any)
	changed, uncompared, review := []motion.Span{}, []motion.Span{}, []motion.Span{}
	highlights := d["highlightTimes"].([]float64)
	ids := make([]int, len(highlights))
	keep := []map[string]any{}
	for _, row := range rows {
		f := int(row["frameIndex"].(int64))
		delta, ok := row["changeFromReference"].(frameDelta)
		if !ok {
			uncompared = addFrame(uncompared, f)
		} else if delta.Pixels > 0 {
			changed = addFrame(changed, f)
		}
		if row["needsReview"] == true {
			review = addFrame(review, f)
		}
		selected := false
		for i, t := range highlights {
			if row["time"] == t {
				ids[i] = f
				selected = true
			}
		}
		if selected || row["needsReview"] == true && len(keep) < 9 {
			keep = append(keep, row)
		}
	}
	d["changedRanges"], d["uncomparedRanges"], d["reviewRanges"] = changed, uncompared, review
	d["firstFrame"], d["lastFrame"], d["frameCount"] = rows[0]["frameIndex"], rows[len(rows)-1]["frameIndex"], len(rows)
	d["highlightFrameIndices"] = ids
	d["scope"] = "Inclusive ranges over the full motion baseline. Each PNG shows before, after and highlight. Request details=true for every frame row."
	if !details {
		d["frames"], d["detailsOmitted"] = keep, len(rows)-len(keep)
	}
}
