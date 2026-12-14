// End-to-end test against an explicitly selected, disposable AE instance.
// It leaves the created composition open for inspection, never saves or closes AE.
package integration

import (
	"bytes"
	"encoding/json"
	"flag"
	"image/png"
	"os"
	"os/exec"
	"slices"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var (
	server  = flag.String("server", "", "path to the built ae-mcp executable")
	session = flag.String("session", "", "exact ID of an unsaved, unmodified empty test session")
	other   = flag.String("other", "", "second test session to observe for isolation")
	preview = flag.String("preview", "", "optional new path for the final PNG")
)

type obj = map[string]any

func TestAfterEffects(t *testing.T) {
	if *session == "" && *server == "" {
		t.Skip("real AE requires -server and -session")
	}
	if *server == "" || *session == "" || *other == *session {
		t.Fatal("specify a server and unique test sessions")
	}
	ctx := t.Context()
	connect := func(flags ...string) *mcp.ClientSession {
		t.Helper()
		cmd := exec.Command(*server, flags...)
		cmd.Stderr = os.Stderr
		client := mcp.NewClient(&mcp.Implementation{Name: "ae-integration", Version: "1.0"}, nil)
		cs, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := cs.Close(); err != nil {
				t.Error(err)
			}
		})
		return cs
	}
	ro := connect()
	for tool, err := range ro.Tools(ctx, nil) {
		if err != nil {
			t.Fatal(err)
		}
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Fatalf("default mode exposed %s", tool.Name)
		}
	}
	cs := connect("--allow-edits")
	for tool, err := range cs.Tools(ctx, nil) {
		if err != nil {
			t.Fatal(err)
		}
		if tool.Name == "ae_execute_script" {
			t.Fatal("editing enabled arbitrary scripts")
		}
	}
	var imageBytes []byte
	invoke := func(client *mcp.ClientSession, name string, args obj, wantError bool) obj {
		t.Helper()
		start := time.Now()
		r, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "ae_" + name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		t.Logf("%s %s", name, time.Since(start).Round(time.Millisecond))
		if r.IsError != wantError {
			for _, part := range r.Content {
				if text, ok := part.(*mcp.TextContent); ok {
					t.Log(text.Text)
				}
			}
			t.Fatalf("%s unexpected isError=%v", name, r.IsError)
		}
		if wantError {
			return nil
		}
		for _, part := range r.Content {
			if img, ok := part.(*mcp.ImageContent); ok && img.MIMEType == "image/png" {
				imageBytes = img.Data
			}
		}
		return r.StructuredContent.(obj)
	}
	names := []string{}
	for _, v := range invoke(ro, "sessions", obj{}, false)["sessions"].([]any) {
		names = append(names, v.(obj)["session"].(string))
	}
	blank := func(id string) string {
		t.Helper()
		if !slices.Contains(names, id) {
			t.Fatal("selected session was not advertised")
		}
		p := invoke(ro, "project", obj{"session": id}, false)
		if p["path"] != "" || p["modified"] != false || p["itemCount"] != json.Number("0") {
			t.Fatal("refusing to write: expected an empty, unsaved, unmodified test project")
		}
		return p["project"].(string)
	}
	if *other != "" {
		blank(*other)
	}
	project := blank(*session)
	run := func(name string, args obj) obj {
		t.Helper()
		args["project"] = project
		return invoke(cs, name, args, false)
	}
	comp := run("create_comp", obj{"name": "MCP 验收", "width": 960, "height": 540, "duration": 3, "fps": 25})["id"]
	first := run("add_text", obj{"compId": comp, "text": "FIRST"})["layerId"]
	second := run("add_text", obj{"compId": comp, "text": "SECOND"})["layerId"]
	layers := func() []any { return run("layers", obj{"compId": comp})["layers"].([]any) }
	before := layers()
	if len(before) != 2 || before[0].(obj)["id"] != second || before[1].(obj)["id"] != first {
		t.Fatalf("inserting a layer lost identity: %v", before)
	}
	invoke(cs, "edit_layers", obj{"project": project, "compId": comp, "changes": []obj{
		{"layerId": first, "text": "SHOULD NOT APPLY"}, {"layerId": 2147483600, "name": "missing"},
	}}, true)
	if layers()[1].(obj)["text"] != "FIRST" {
		t.Fatal("rejected batch partially applied")
	}
	run("edit_layers", obj{"compId": comp, "changes": []obj{
		{"layerId": first, "text": "YUELI", "name": "标题 🎬", "opacityKeys": []obj{{"time": 0, "value": 0}, {"time": 1, "value": 100}}},
		{"layerId": second, "visible": false, "position": obj{"x": 250, "y": 120}},
	}})
	run("edit_layers", obj{"compId": comp, "changes": []obj{{"layerId": first, "text": "YUELI FX", "fitText": true}}})
	invoke(cs, "edit_layers", obj{"project": project, "compId": comp, "changes": []obj{{"layerId": first, "opacity": 50}}}, true)
	after := layers()
	a, b := after[1].(obj), after[0].(obj)
	if a["text"] != "YUELI FX" || a["name"] != "标题 🎬" || a["opacityKeys"] != json.Number("2") ||
		b["visible"] != false || b["text"] != "SECOND" ||
		b["position"].([]any)[0] != json.Number("250") || b["position"].([]any)[1] != json.Number("120") {
		t.Fatalf("unexpected revision: %v", after)
	}
	pixels := func(at float64) int {
		t.Helper()
		imageBytes = nil
		run("preview", obj{"compId": comp, "time": at, "maxEdge": 480})
		frame, err := png.Decode(bytes.NewReader(imageBytes))
		if err != nil {
			t.Fatal(err)
		}
		if frame.Bounds().Dx() != 480 || frame.Bounds().Dy() != 270 {
			t.Fatal(frame.Bounds())
		}
		nonzero := 0
		for y := 0; y < 270; y++ {
			for x := 0; x < 480; x++ {
				_, _, _, alpha := frame.At(x, y).RGBA()
				if alpha != 0 {
					if x == 0 || x == 479 || y == 0 || y == 269 {
						t.Fatal("fitted title touches the edge of the frame")
					}
					nonzero++
				}
			}
		}
		return nonzero
	}
	start, end := pixels(0), pixels(1)
	if start != 0 || end == 0 {
		t.Fatalf("expected fade from transparent to visible, got %d and %d visible pixels", start, end)
	}
	if *other != "" {
		blank(*other)
	}
	if *preview != "" {
		f, err := os.OpenFile(*preview, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write(imageBytes); err != nil {
			t.Error(err)
		}
		if err = f.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
