package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/yueli-fx/ae-mcp/internal/bridge"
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
	image      *image.NRGBA
}

func (f *savedFrame) pixels(bounds image.Rectangle) (*image.NRGBA, error) {
	if f.image != nil {
		if f.image.Rect != bounds {
			return nil, errors.New("preview dimensions changed")
		}
		return f.image, nil
	}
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

type frameMemory struct {
	mu        sync.Mutex
	id        string
	reference *savedFrame
	maxEdge   int
}

func (m *frameMemory) remember(q previewRequest, r bridge.Result) error {
	t, ok := r.Data["time"].(float64)
	w, _ := r.Data["compWidth"].(float64)
	h, _ := r.Data["compHeight"].(float64)
	d, _ := r.Data["downsample"].(float64)
	if !ok || w < 1 || h < 1 || d < 1 || r.Image == nil || r.Data["compId"] != float64(q.CompID) {
		return errors.New("incomplete AE preview metadata")
	}
	var token [16]byte
	rand.Read(token[:])
	m.mu.Lock()
	defer m.mu.Unlock()
	m.id, m.maxEdge = hex.EncodeToString(token[:]), q.MaxEdge
	m.reference = &savedFrame{target: q.target, Time: t, CompWidth: int(w), CompHeight: int(h), Downsample: int(d), image: r.Image}
	r.Data["referenceId"] = m.id
	return nil
}

type compareRequest struct {
	target
	ReferenceID string `json:"referenceId" jsonschema:"ID returned by ae_preview with remember:true in this server process."`
}

func (m *frameMemory) register(s *mcp.Server, host Backend) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "ae_compare_frame",
		Description: "Render the exact remembered sample after an edit. Returns the current frame then a highlight PNG (pink = changed). frames[0].changeFromReference gives changed pixels and half-open bounds in preview pixels. Checks one sample only.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: new(bool)},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, q compareRequest) (*mcp.CallToolResult, any, error) {
		m.mu.Lock()
		id, edge, ref := m.id, m.maxEdge, m.reference
		m.mu.Unlock()
		if ref == nil || id != q.ReferenceID || ref.target != q.target {
			return nil, nil, errors.New("this comparison reference is unavailable for the selected project and comp; capture ae_preview with remember:true before editing")
		}
		result, err := captureFrames(ctx, host, framesRequest{target: q.target, Times: []float64{ref.Time}, MaxEdge: edge, Reference: ref})
		return result, nil, err
	})
}
