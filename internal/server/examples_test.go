package server

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestScriptResources(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	private := filepath.Join(dir, "private.jsx")
	if err := os.WriteFile(private, []byte("unlisted"), 0600); err != nil {
		t.Fatal(err)
	}
	const base = "ae-mcp://examples/"
	for _, tc := range []struct {
		name    string
		opts    Options
		enabled bool
	}{
		{"read", Options{}, false},
		{"edit", Options{Edit: true, ProjectDir: dir}, false},
		{"scripts", Options{Edit: true, Scripts: true, ScriptDir: dir}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// A resource read must work without an AE instance or backend.
			c := connectTestClient(t, nil, tc.opts)
			if advertised := c.InitializeResult().Capabilities.Resources != nil; advertised != tc.enabled {
				t.Fatalf("resources advertised: %v", advertised)
			}
			expected := map[string]string{
				base + "captions.jsx": captionsJSX, base + "box-text.jsx": boxTextJSX, base + "draw-line.jsx": drawLineJSX,
			}
			unavailable := []string{base + "private.jsx", base + "../private.jsx", base + "captions.jsx?path=private.jsx", "file:///" + filepath.ToSlash(private)}
			if tc.enabled {
				for r, err := range c.Resources(ctx, nil) {
					if err != nil {
						t.Fatal(err)
					}
					src, ok := expected[r.URI]
					if !ok || src == "" || r.Size != int64(len(src)) || r.Description == "" || r.MIMEType != "text/javascript" {
						t.Fatalf("unexpected resource: %+v", r)
					}
					result, err := c.ReadResource(ctx, &mcp.ReadResourceParams{URI: r.URI})
					if err != nil || len(result.Contents) != 1 {
						t.Fatal(r.URI, err)
					}
					item := result.Contents[0]
					if item.URI != r.URI || item.MIMEType != r.MIMEType || item.Text != src || item.Blob != nil {
						t.Fatal("unexpected source for", r.URI)
					}
					delete(expected, r.URI)
				}
				if len(expected) > 0 {
					t.Fatal("missing examples", len(expected))
				}
			} else {
				for uri := range expected {
					unavailable = append(unavailable, uri)
				}
			}
			for _, uri := range unavailable {
				_, err := c.ReadResource(ctx, &mcp.ReadResourceParams{URI: uri})
				var rpcErr *jsonrpc.Error
				if !errors.As(err, &rpcErr) || rpcErr.Code != mcp.CodeResourceNotFound {
					t.Fatalf("unexpected response to %s: %v", uri, err)
				}
			}
		})
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatal("reading examples changed script archive", files, err)
	}
}
