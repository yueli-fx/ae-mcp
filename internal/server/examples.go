package server

import (
	"context"
	_ "embed"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Embed only the reviewed examples. Resource requests never resolve local
// paths or use the script archive, and reading one never calls After Effects.
var (
	//go:embed examples/captions.jsx
	captionsJSX string

	//go:embed examples/box-text.jsx
	boxTextJSX string

	//go:embed examples/draw-line.jsx
	drawLineJSX string
)

func registerExamples(s *mcp.Server) {
	for _, ex := range []struct{ name, description, source string }{
		{"captions.jsx", "Validate frame ranges, then create editable captions with a caller-supplied text layout.", captionsJSX},
		{"box-text.jsx", "Create and center editable point text inside a rectangle using measured glyph bounds.", boxTextJSX},
		{"draw-line.jsx", "Animate an editable shape stroke with Trim Paths and eased keyframes.", drawLineJSX},
	} {
		r := &mcp.Resource{
			URI:  "ae-mcp://examples/" + ex.name,
			Name: ex.name, Description: ex.description,
			MIMEType: "text/javascript", Size: int64(len(ex.source)),
		}
		s.AddResource(r, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
				URI: r.URI, MIMEType: r.MIMEType, Text: ex.source,
			}}}, nil
		})
	}
}
