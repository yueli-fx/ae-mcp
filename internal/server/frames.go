package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type framesRequest struct {
	target
	ProfileRuns  *int        `json:"profileRuns,omitempty" jsonschema:"1–5 renders per time for profiling. Defaults to 1. Motion comparison uses the first image at each time."`
	Times        []float64   `json:"times,omitempty" jsonschema:"One to nine strictly increasing seconds within the composition, before its end."`
	FrameIndices []int       `json:"frameIndices,omitempty" jsonschema:"1–9 increasing frame numbers from composition start, zero-based. Use instead of times."`
	MaxEdge      int         `json:"maxEdge,omitempty" jsonschema:"Maximum dimension in pixels, 64–1920. Default 960."`
	Reference    *savedFrame `json:"reference,omitempty" jsonschema:"For clients retaining local PNGs only. Compare a matching time in times; a final PNG highlights the changed pixels. For agents use ae_preview with remember, then ae_compare_frame."`
}

type sample struct {
	at           float64
	clock        aeTime
	pixels       *image.NRGBA
	timings      []frameTiming
	unstableRuns []int
}
type geometry struct {
	width, height, compWidth, compHeight, downsample int
	format, workingSpace                             string
	bits                                             int
	step                                             aeTime
}
type sequence struct {
	target
	geometry
	name, stamp  string
	maxEdge      int
	layerID      *int
	samples      []sample
	motionReview bool
}

func (s *sequence) metadata() map[string]any {
	d := map[string]any{"project": s.Project, "compId": s.CompID, "compName": s.name, "renderStamp": s.stamp,
		"width": s.width, "height": s.height, "compWidth": s.compWidth, "compHeight": s.compHeight, "downsample": s.downsample,
		"frameDuration": s.step, "maxEdge": s.maxEdge, "color": map[string]any{"format": s.format, "workingSpace": s.workingSpace, "projectBits": s.bits}}
	if s.layerID != nil {
		d["layerId"] = *s.layerID
		d["isolation"] = "2D layer on transparency, sampled at composition coordinates. Visibility, masks and opacity apply. Check cross-layer effects and final compositing separately."
	}
	return d
}

func render(ctx context.Context, host Backend, t target, edge int, point samplePoint, layerID *int) (*sequence, error) {
	session, _, ok := strings.Cut(t.Project, "/")
	if !ok || t.CompID < 1 {
		return nil, errors.New("choose a project and compId from ae_project")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	op := "preview"
	if layerID != nil {
		if *layerID < 1 {
			return nil, errors.New("choose a positive layerId from ae_layers")
		}
		op = "preview_layer_v6"
	}
	start := time.Now()
	r, err := host.Call(ctx, session, op, frameRequest{target: t, samplePoint: point, MaxEdge: edge, LayerID: layerID})
	elapsed := time.Since(start)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	d := r.Data
	if layerID != nil && d["layerId"] != float64(*layerID) || layerID == nil && d["layerId"] != nil {
		return nil, errors.New("AE did not confirm the requested layer or composition scope")
	}
	clock, step, err := point.confirm(d)
	if err != nil {
		return nil, err
	}
	stamp, _ := d["renderStamp"].(string)
	name, _ := d["compName"].(string)
	number := func(k string) int { n, _ := d[k].(float64); return int(n) }
	color, _ := d["color"].(map[string]any)
	format, _ := color["format"].(string)
	space, hasSpace := color["workingSpace"].(string)
	bits, _ := color["projectBits"].(float64)
	g := geometry{number("width"), number("height"), number("compWidth"), number("compHeight"), number("downsample"), format, space, int(bits), step}
	if stamp == "" || number("compId") != t.CompID || g.compWidth < 1 || g.compHeight < 1 || g.downsample < 1 || g.width < 1 || g.height < 1 || g.width > edge || g.height > edge ||
		r.Image == nil || r.Image.Rect != image.Rect(0, 0, g.width, g.height) || format != "RGBA8 straight" || !hasSpace || bits == 0 {
		return nil, errors.New("incomplete frame metadata. Install the matching AE MCP plugin and restart AE")
	}
	timing, err := readTiming(d, layerID != nil, elapsed)
	if err != nil {
		return nil, err
	}
	f := sample{at: clock.seconds(), clock: clock, pixels: r.Image, timings: []frameTiming{timing}}
	return &sequence{target: t, geometry: g, name: name, stamp: stamp, maxEdge: edge, layerID: layerID, samples: []sample{f}}, nil
}

func (q previewRequest) validateSamples(limit int) error {
	if q.ProfileRuns != nil && (*q.ProfileRuns < 1 || *q.ProfileRuns > 5) {
		return errors.New("profileRuns must be 1–5")
	}
	if q.MaxEdge != 0 && (q.MaxEdge < 64 || q.MaxEdge > 1920) {
		return errors.New("maxEdge must be 64–1920 pixels")
	}
	if q.FrameIndices != nil {
		if q.Time != nil || q.Times != nil || len(q.FrameIndices) == 0 || len(q.FrameIndices) > limit {
			return errors.New("choose only one of time, times or frameIndices, with 1–9 samples")
		}
		for i, n := range q.FrameIndices {
			if n < 0 || n > math.MaxInt32 || i > 0 && n <= q.FrameIndices[i-1] {
				return errors.New("frameIndices must be nonnegative and strictly increasing")
			}
		}
		return nil
	}
	if q.Times == nil {
		if q.Time != nil && *q.Time < 0 {
			return errors.New("choose a nonnegative time")
		}
		return nil
	}
	if q.Time != nil || len(q.Times) < 1 || len(q.Times) > limit {
		return errors.New("choose time or 1–9 times plus an optional client reference sample")
	}
	for i, t := range q.Times {
		if t < 0 || math.IsNaN(t) || math.IsInf(t, 0) || i > 0 && t <= q.Times[i-1] {
			return errors.New("preview times must be nonnegative and strictly increasing")
		}
	}
	return nil
}

func capture(ctx context.Context, host Backend, q previewRequest, limit int) (*sequence, error) {
	return captureChecked(ctx, host, q, limit, "")
}

func captureChecked(ctx context.Context, host Backend, q previewRequest, limit int, stamp string) (*sequence, error) {
	if err := q.validateSamples(limit); err != nil {
		return nil, err
	}
	if q.MaxEdge == 0 {
		q.MaxEdge = 960
	}
	runs := 1
	if q.ProfileRuns != nil {
		runs = *q.ProfileRuns
	}
	count := q.count()
	total := float64(count * runs)
	if err := progress(ctx, 0, total, "Starting AE preview samples"); err != nil {
		return nil, err
	}
	var seq *sequence
	for i := range count {
		point := q.point(i)
		for run := range runs {
			next, err := render(ctx, host, q.target, q.MaxEdge, point, q.LayerID)
			if err != nil {
				return nil, fmt.Errorf("preview frame %d/%d, run %d: %w", i+1, count, run+1, err)
			}
			if stamp != "" && next.stamp != stamp {
				return nil, errors.New("project changed after timeline inspection. Scan again")
			}
			frame := next.samples[0]
			switch {
			case seq == nil:
				seq = next
			case seq.stamp != next.stamp || seq.name != next.name || seq.geometry != next.geometry:
				return nil, errors.New("project or sampling changed between previews. Capture again")
			case run > 0:
				first := &seq.samples[i]
				if !bytes.Equal(first.pixels.Pix, frame.pixels.Pix) && difference(first.pixels, frame.pixels, nil, seq.geometry, 0, nil).Pixels > 0 {
					first.unstableRuns = append(first.unstableRuns, run+1)
				}
				first.timings = append(first.timings, frame.timings[0])
			case frame.at <= seq.samples[i-1].at:
				return nil, errors.New("times resolve to the same AE sample")
			default:
				seq.samples = append(seq.samples, frame)
			}
			// Repeats use the confirmed time, even when the first request
			// used the playhead and the user subsequently moved it.
			point = samplePoint{Exact: &seq.samples[i].clock}
			msg := fmt.Sprintf("Frame %d/%d at %g s, run %d/%d", i+1, count, frame.at, run+1, runs)
			if err := progress(ctx, float64(i*runs+run+1), total, msg); err != nil {
				return nil, err
			}
		}
		if q.Output == "timings" && !q.Remember {
			// Retain only the current time point until its repeats finish.
			seq.samples[i].pixels = nil
		}
	}
	return seq, nil
}

// Encode first so a cancelled preview cannot evict a usable reference while
// the PNGs are still being prepared.
func encodeImages(ctx context.Context, images []*image.NRGBA) ([]mcp.Content, error) {
	content := make([]mcp.Content, 1, 1+len(images))
	for _, im := range images {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, im); err != nil {
			return nil, err
		}
		content = append(content, &mcp.ImageContent{Data: buf.Bytes(), MIMEType: "image/png"})
	}
	return content, ctx.Err()
}

func imageResult(data map[string]any, content []mcp.Content, err error) (*mcp.CallToolResult, any, error) {
	if err != nil {
		return nil, nil, err
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, nil, err
	}
	content[0] = &mcp.TextContent{Text: string(raw)}
	return &mcp.CallToolResult{StructuredContent: data, Content: content}, nil, nil
}

func (s *sequence) previews(sheet bool) (map[string]any, []*image.NRGBA) {
	d := s.metadata()
	s.describeFrames(d)
	images := []*image.NRGBA{}
	var grid *image.NRGBA
	columns := int(math.Ceil(math.Sqrt(float64(len(s.samples)))))
	if sheet {
		grid = image.NewNRGBA(image.Rect(0, 0, columns*s.width, ((len(s.samples)+columns-1)/columns)*s.height))
		d["sheetColumns"] = columns
		images = append(images, grid)
	}
	for i, f := range s.samples {
		if sheet {
			rect := f.pixels.Rect.Add(image.Pt(i%columns*s.width, i/columns*s.height))
			draw.Draw(grid, rect, f.pixels, image.Point{}, draw.Src)
		} else if f.pixels != nil {
			images = append(images, f.pixels)
		}
	}
	if len(s.samples) == 1 {
		d["time"] = s.samples[0].at
	}
	return d, images
}

func readTool(name, description string) *mcp.Tool {
	return &mcp.Tool{Name: "ae_" + name, Description: description, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: new(bool)}}
}

func registerFrames(server *mcp.Server, host Backend) {
	mcp.AddTool(server, readTool("preview_frames", "Inspect motion. Returns ordered PNGs and changeFromPrevious in preview pixels [left,top,right,bottom). Equal samples do not rule out motion between them."),
		func(ctx context.Context, req *mcp.CallToolRequest, q framesRequest) (*mcp.CallToolResult, any, error) {
			ctx = withProgress(ctx, req)
			limit := 9
			if q.Reference != nil {
				limit++
			}
			if len(q.Times) == 0 && len(q.FrameIndices) == 0 {
				return nil, nil, errors.New("supply preview times or frameIndices")
			}
			seq, err := capture(ctx, host, previewRequest{target: q.target, Times: q.Times, FrameIndices: q.FrameIndices, MaxEdge: q.MaxEdge, ProfileRuns: q.ProfileRuns}, limit)
			if err != nil {
				return nil, nil, err
			}
			data, images := seq.previews(false)
			rows := data["frames"].([]map[string]any)
			unit := geometry{downsample: 1, compWidth: seq.width, compHeight: seq.height}
			for i, f := range seq.samples {
				if err := ctx.Err(); err != nil {
					return nil, nil, err
				}
				if i > 0 {
					rows[i]["changeFromPrevious"] = difference(images[i-1], f.pixels, nil, unit, 0, nil)
				}
				if ref := q.Reference; ref != nil && math.Abs(ref.Time-f.at) <= 1e-9 {
					if ref.target != q.target || ref.CompWidth != seq.compWidth || ref.CompHeight != seq.compHeight || ref.Downsample != seq.downsample {
						return nil, nil, errors.New("reference and preview must share project, composition, time, dimensions and sampling")
					}
					before, err := ref.pixels(f.pixels.Rect)
					if err != nil {
						return nil, nil, err
					}
					highlight := image.NewNRGBA(f.pixels.Rect)
					rows[i]["changeFromReference"] = difference(before, f.pixels, highlight, unit, 0, nil)
					data["highlightTime"] = f.at
					images = append(images, highlight)
				}
			}
			if q.Reference != nil && data["highlightTime"] == nil {
				return nil, nil, errors.New("include the reference time in times")
			}
			content, err := encodeImages(ctx, images)
			return imageResult(data, content, err)
		})
}
