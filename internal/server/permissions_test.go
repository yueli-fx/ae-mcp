package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/yueli-fx/ae-mcp/internal/bridge"
)

// Exercise the public MCP transport and schemas without starting After Effects.
func connectTestClient(t *testing.T, host Backend, opts Options) *mcp.ClientSession {
	t.Helper()
	return connectClientWithOptions(t, host, opts, nil)
}

func connectClientWithOptions(t *testing.T, host Backend, opts Options, clientOpts *mcp.ClientOptions) *mcp.ClientSession {
	t.Helper()
	serverSide, clientSide := mcp.NewInMemoryTransports()
	s, err := New(host, opts).Connect(t.Context(), serverSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, clientOpts)
	c, err := client.Connect(t.Context(), clientSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestToolPermissions(t *testing.T) {
	const read = "sessions project layers context preview preview_frames pick_layer dependencies effects compare_frame impact compare_impact review_motion"
	const edit = " edit_layers"
	const create = " create_comp add_text"
	const backups = " checkpoint checkpoints restore_checkpoint rehearse_edit"
	const script = " execute_script"
	dir := t.TempDir()
	for _, tc := range []struct {
		name string
		opts Options
		want string
	}{
		{"read", Options{}, read},
		{"edit", Options{Edit: true}, read + edit + create},
		{"edit receipts", Options{Edit: true, ReceiptDir: dir}, read + edit + create + " script_receipt"},
		{"versions", Options{Edit: true, ProjectDir: dir}, read + edit + create + backups},
		{"scripts", Options{Edit: true, Scripts: true, ScriptDir: dir}, read + edit + script},
		{"all", Options{Edit: true, ProjectDir: dir, Scripts: true, ScriptDir: dir, ReceiptDir: dir}, read + edit + script + backups + " script_receipt"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := connectTestClient(t, nil, tc.opts)
			var got []string
			for tool, err := range c.Tools(t.Context(), nil) {
				if err != nil {
					t.Fatal(err)
				}
				if !tc.opts.Edit && (tool.Annotations == nil || !tool.Annotations.ReadOnlyHint) {
					t.Errorf("default mode exposed a write tool: %s", tool.Name)
				}
				got = append(got, tool.Name)
			}
			want := strings.Fields(tc.want)
			for i := range want {
				want[i] = "ae_" + want[i]
			}
			slices.Sort(want)
			slices.Sort(got)
			if !slices.Equal(got, want) {
				t.Fatalf("tools = %v, want %v", got, want)
			}
		})
	}
}

func TestCreationToolsAreExclusive(t *testing.T) {
	dir := t.TempDir()
	native := connectTestClient(t, nil, Options{Edit: true})
	scripts := connectTestClient(t, nil, Options{Edit: true, Scripts: true, ScriptDir: dir})
	for _, tc := range []struct {
		client *mcp.ClientSession
		name   string
		args   map[string]any
	}{
		{scripts, "ae_create_comp", map[string]any{"project": "test/1", "name": "Title", "width": 960, "height": 540, "fps": 25, "duration": 3}},
		{scripts, "ae_add_text", map[string]any{"project": "test/1", "compId": 1, "text": "Title"}},
		{native, "ae_execute_script", map[string]any{"project": "test/1", "source": "1+1"}},
		{native, "ae_rehearse_edit", map[string]any{}},
	} {
		_, err := tc.client.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.name, Arguments: tc.args})
		var rpcErr *jsonrpc.Error
		if !errors.As(err, &rpcErr) || rpcErr.Code != jsonrpc.CodeInvalidParams {
			t.Errorf("expected direct call to unavailable %s to be rejected, got %v", tc.name, err)
		}
	}
}

type checkpointHost struct {
	modified bool
	opens    int
}

func (*checkpointHost) Sessions() ([]bridge.Session, error) { return nil, nil }

func (*checkpointHost) Commit(context.Context, string, string, any) (bridge.Result, error) {
	panic("checkpoint operations do not have durable receipts")
}

func (h *checkpointHost) Call(_ context.Context, _ string, op string, args any) (bridge.Result, error) {
	data := map[string]any{"project": "test/1", "modified": h.modified}
	switch op {
	case "checkpoint":
		if err := os.WriteFile(args.(map[string]string)["path"], []byte("original"), 0600); err != nil {
			return bridge.Result{}, err
		}
	case "project":
	case "open_checkpoint":
		h.opens++
		data["project"] = "test/2"
	default:
		panic("unexpected operation: " + op)
	}
	return bridge.Result{Data: data}, nil
}

func TestRestoreProtectsModifiedProjectAndChecksIntegrity(t *testing.T) {
	dir := t.TempDir()
	host := &checkpointHost{modified: true}
	c := connectTestClient(t, host, Options{Edit: true, ProjectDir: dir})
	call := func(name string, args map[string]any, wantError bool) map[string]any {
		t.Helper()
		r, err := c.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		if r.IsError != wantError {
			t.Fatalf("%s: unexpected error status %v", name, r.IsError)
		}
		if wantError {
			return nil
		}
		return r.StructuredContent.(map[string]any)
	}
	saved := call("ae_checkpoint", map[string]any{"project": "test/1", "label": "before"}, false)
	args := map[string]any{"project": "test/1", "id": saved["checkpoint"].(map[string]any)["id"], "openCopy": true}
	call("ae_restore_checkpoint", args, true)
	args["openCopy"] = false
	copyPath := call("ae_restore_checkpoint", args, false)["path"].(string)
	if filepath.Dir(copyPath) != filepath.Join(dir, "Projects") || host.opens != 0 {
		t.Fatal("restoring a copy must leave the modified project open")
	}
	host.modified = false
	args["openCopy"] = true
	call("ae_restore_checkpoint", args, false)
	if host.opens != 1 {
		t.Fatal("expected one explicit open")
	}
	if err := os.WriteFile(saved["path"].(string), []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	call("ae_restore_checkpoint", args, true)
	files, err := os.ReadDir(filepath.Join(dir, "Projects"))
	if err != nil || len(files) != 2 || host.opens != 1 {
		t.Fatalf("failed restore left a file or opened a project: files=%d opens=%d err=%v", len(files), host.opens, err)
	}
	if data, err := os.ReadFile(copyPath); err != nil || string(data) != "original" {
		t.Fatal("existing restored project changed")
	}
}
