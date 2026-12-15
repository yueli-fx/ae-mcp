package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type framesRequest struct {
	target
	Times     []float64   `json:"times" jsonschema:"One to nine strictly increasing seconds within the composition, before its end."`
	MaxEdge   int         `json:"maxEdge,omitempty" jsonschema:"Maximum dimension in pixels, 64–1920. Default 960."`
	Reference *savedFrame `json:"reference,omitempty" jsonschema:"For clients retaining local PNGs only. Compare a matching time in times; a final PNG highlights the changed pixels. For agents use ae_preview with remember, then ae_compare_frame."`
}

type frameDelta struct {
	Pixels int     `json:"changedPixels"`
	Bounds *[4]int `json:"bounds,omitempty"`
}

// Compare visible RGBA only. Bounds are half-open in preview pixels.
func compareFrames(before, after, highlight *image.NRGBA) frameDelta {
	width, height := after.Rect.Dx(), after.Rect.Dy()
	left, top, right, bottom := width, height, 0, 0
	var delta frameDelta
	for y := 0; y < height; y++ {
		a, b := before.Pix[y*before.Stride:], after.Pix[y*after.Stride:]
		for x := 0; x < width; x++ {
			i := x * 4
			if highlight != nil {
				// Keep unchanged pixels subdued, including fully transparent areas.
				shade := uint8(24 + ((int(b[i])+2*int(b[i+1])+int(b[i+2]))*int(b[i+3]))/(4*255*3))
				copy(highlight.Pix[y*highlight.Stride+i:], []byte{shade, shade, shade, 255})
			}
			if a[i+3] == b[i+3] && (a[i+3] == 0 || (a[i] == b[i] && a[i+1] == b[i+1] && a[i+2] == b[i+2])) {
				continue
			}
			left, top, right, bottom = min(left, x), min(top, y), max(right, x+1), max(bottom, y+1)
			delta.Pixels++
			if highlight != nil {
				copy(highlight.Pix[y*highlight.Stride+i:], []byte{255, 98, 175, 255})
			}
		}
	}
	if delta.Pixels > 0 {
		delta.Bounds = &[4]int{left, top, right, bottom}
	}
	return delta
}

func registerFrames(server *mcp.Server, host Backend) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "ae_preview_frames",
		Description: "Inspect animation without moving the playhead. Returns ordered PNGs with changed pixels and bounds [left,top,right,bottom) versus the preceding preview. Change coordinates are preview pixels. downsample is the number of composition pixels per preview pixel on each axis. Equal samples do not rule out motion between them.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: new(bool)},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, q framesRequest) (*mcp.CallToolResult, any, error) {
		result, err := captureFrames(ctx, host, q)
		return result, nil, err
	})
}

func captureFrames(ctx context.Context, host Backend, q framesRequest) (*mcp.CallToolResult, error) {
	session, _, ok := strings.Cut(q.Project, "/")
	if !ok || q.CompID < 1 {
		return nil, errors.New("choose a project and compId from ae_project")
	}
	if len(q.Times) == 0 || len(q.Times) > 9 && !(q.Reference != nil && len(q.Times) == 10) {
		return nil, errors.New("choose 1–9 preview times plus an optional reference sample")
	}
	for i, t := range q.Times {
		if t < 0 || math.IsNaN(t) || math.IsInf(t, 0) || (i > 0 && t <= q.Times[i-1]) {
			return nil, errors.New("preview times must be non-negative and strictly increasing")
		}
	}
	if q.MaxEdge == 0 {
		q.MaxEdge = 960
	}
	if q.MaxEdge < 64 || q.MaxEdge > 1920 {
		return nil, errors.New("maxEdge must be 64–1920 pixels")
	}
	var previous *image.NRGBA
	var highlight *image.NRGBA
	var stamp, name string
	var compWidth, compHeight, downsample float64
	rows := make([]map[string]any, 0, len(q.Times))
	content := make([]mcp.Content, 1, len(q.Times)+1)
	for _, t := range q.Times {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		frame, err := host.Call(ctx, session, "preview", previewRequest{target: q.target, Time: &t, MaxEdge: q.MaxEdge})
		if err != nil {
			return nil, fmt.Errorf("preview at %g s: %w", t, err)
		}
		current, _ := frame.Data["renderStamp"].(string)
		comp, _ := frame.Data["compName"].(string)
		w, _ := frame.Data["compWidth"].(float64)
		h, _ := frame.Data["compHeight"].(float64)
		scale, _ := frame.Data["downsample"].(float64)
		if frame.Image == nil || current == "" || frame.Data["compId"] != float64(q.CompID) || w < 1 || h < 1 || scale < 1 {
			return nil, errors.New("incomplete frame metadata; check that the matching AE MCP plugin is loaded")
		}
		row := map[string]any{"time": frame.Data["time"], "width": frame.Image.Rect.Dx(), "height": frame.Image.Rect.Dy()}
		if previous != nil {
			if current != stamp || comp != name || w != compWidth || h != compHeight || scale != downsample || frame.Image.Rect != previous.Rect {
				return nil, errors.New("the AE project changed between previews; capture the sequence again")
			}
			row["changeFromPrevious"] = compareFrames(previous, frame.Image, nil)
		}
		if ref := q.Reference; ref != nil && t == ref.Time {
			if ref.Project != q.Project || ref.CompID != q.CompID || float64(ref.CompWidth) != w || float64(ref.CompHeight) != h ||
				float64(ref.Downsample) != scale || frame.Data["time"] != ref.Time {
				return nil, errors.New("the reference and preview must use the same project, composition, time, dimensions and sampling")
			}
			before, err := ref.pixels(frame.Image.Rect)
			if err != nil {
				return nil, err
			}
			highlight = image.NewNRGBA(frame.Image.Rect)
			row["changeFromReference"] = compareFrames(before, frame.Image, highlight)
		}
		previous, stamp, name = frame.Image, current, comp
		compWidth, compHeight, downsample = w, h, scale
		rows = append(rows, row)
		var encoded bytes.Buffer
		if err := png.Encode(&encoded, previous); err != nil {
			return nil, err
		}
		content = append(content, &mcp.ImageContent{Data: encoded.Bytes(), MIMEType: "image/png"})
	}
	data := map[string]any{"compId": q.CompID, "compName": name, "renderStamp": stamp, "frames": rows,
		"compWidth": compWidth, "compHeight": compHeight, "downsample": downsample}
	if q.Reference != nil {
		if highlight == nil {
			return nil, errors.New("include the reference time in times")
		}
		var encoded bytes.Buffer
		if err := png.Encode(&encoded, highlight); err != nil {
			return nil, err
		}
		data["highlightTime"] = q.Reference.Time
		content = append(content, &mcp.ImageContent{Data: encoded.Bytes(), MIMEType: "image/png"})
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	content[0] = &mcp.TextContent{Text: string(raw)}
	return &mcp.CallToolResult{Content: content, StructuredContent: data}, nil
}
