package integration

import (
	"bytes"
	"encoding/json"
	"image/png"
	"strconv"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func checkExamples(t *testing.T, setup, ro *mcp.ClientSession, project string, invoke func(*mcp.ClientSession, string, obj, bool) obj) {
	t.Helper()
	var script strings.Builder
	script.WriteString("(function () {\n")
	for _, name := range []string{"captions.jsx", "box-text.jsx", "draw-line.jsx"} {
		uri := "ae-mcp://examples/" + name
		r, err := setup.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: uri})
		if err != nil || len(r.Contents) != 1 || r.Contents[0].URI != uri || r.Contents[0].Text == "" {
			t.Fatal("missing bundled example", uri, err)
		}
		script.WriteString(r.Contents[0].Text)
		script.WriteString("\n")
	}
	script.WriteString(`
  var c = app.project.items.addComp("AE MCP Examples", 960, 540, 1, 2, 25);
  function caption(s) { return aeBoxText(c, s, [200, 328, 560, 64], 42); }
  function reject(fn) {
    var caught = false;
    try { fn(); } catch (e) { caught = true; }
    if (!caught || c.numLayers !== 0) throw new Error("Invalid input added layers");
  }
  reject(function () { aeCaptions(c, [[0, 12, "one"], [11, 15, "two"]], caption); });
  reject(function () { aeCaptions(c, [[0, 10, "one"], [10, 51, "two"]], caption); });
  reject(function () { aeBoxText(c, "invalid", [0,0,0,100], 50); });
  reject(function () { aeDrawLine(c, [0,0], [10,0], 3, 3, 6, [1,1,1]); });
  aeBoxText(c, "KINETIC TYPE", [120, 140, 720, 120], 96);
  aeCaptions(c, [[0, 25, "Frame by frame"], [25, 50, "A longer caption in the same space"]], caption);
  aeDrawLine(c, [180, 285], [780, 285], 0, 16, 6, [0.1, 0.8, 1]);
  return String(c.id);
})()`)
	res := invoke(setup, "execute_script", obj{"project": project, "source": script.String()}, false)
	comp, err := strconv.Atoi(res["result"].(string))
	if err != nil || comp < 1 {
		t.Fatal("missing example comp", err)
	}
	rows := invoke(ro, "context", obj{"project": project, "compId": comp, "time": 1.2}, false)["layers"].([]any)
	if len(rows) != 4 || rows[0].(obj)["type"] != "shape" || rows[3].(obj)["text"] != "KINETIC TYPE" {
		t.Fatal("unexpected example layers", rows)
	}
	for i, label := range []string{"Frame by frame", "A longer caption in the same space"} {
		row := rows[2-i].(obj)
		if row["text"] != label || row["in"] != json.Number(strconv.Itoa(i)) || row["out"] != json.Number(strconv.Itoa(i+1)) {
			t.Fatal("unexpected caption timing", row)
		}
	}
	// Read visible pixels at the start, midpoint and end of the reveal, and
	// after the caption switches. Avoid depending on a particular font.
	result, err := ro.CallTool(t.Context(), &mcp.CallToolParams{Name: "ae_preview", Arguments: obj{
		"project": project, "compId": comp, "times": []float64{0, .32, .64, 1.2}, "maxEdge": 960,
	}})
	if err != nil || result.IsError {
		t.Fatal("preview failed", err)
	}
	var widths []int
	for _, part := range result.Content {
		im, ok := part.(*mcp.ImageContent)
		if !ok {
			continue
		}
		f, err := png.Decode(bytes.NewReader(im.Data))
		if err != nil || f.Bounds().Dx() != 960 || f.Bounds().Dy() != 540 {
			t.Fatal("bad preview", err)
		}
		n := 0
		for x := 0; x < 960; x++ {
			if _, _, _, a := f.At(x, 285).RGBA(); a > 32767 {
				n++
			}
		}
		widths = append(widths, n)
		left, right := 960, -1
		for y := 310; y < 540; y++ {
			for x := 0; x < 960; x++ {
				if _, _, _, a := f.At(x, y).RGBA(); a > 32767 {
					left = min(left, x)
					right = max(right, x)
				}
			}
		}
		if right < left || left < 198 || right > 761 || left+right < 952 || left+right > 968 {
			t.Fatalf("caption missing, off center or outside its box: %d..%d", left, right)
		}
	}
	if len(widths) != 4 || widths[0] > 1 || widths[1] <= 0 || widths[1] >= widths[2] || widths[2] < 598 || widths[2] != widths[3] {
		t.Fatal("unexpected line reveal", widths)
	}
	t.Log("verified editable captions, text bounds and stroke widths", widths)
}
