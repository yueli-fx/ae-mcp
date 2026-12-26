package integration

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"testing"
)

// Ask the actual AE host for a one-frame playhead position at rates that
// expose rounding errors. Frame 0 is empty and text enters at frame 1.
func checkTimeline(t *testing.T, create func(string) string, run func(string, obj) obj) {
	t.Helper()
	for _, rate := range []string{"27", "23.976", "29.97"} {
		source := fmt.Sprintf(`(function () {
			var c=app.project.items.addComp("MCP Clock %s",640,360,1,2,%s);
			var layer=c.layers.addText("FRAME");
			layer.inPoint=c.frameDuration;
			c.time=c.frameDuration;
			return String(c.id);
		})()`, rate, rate)
		id, err := strconv.Atoi(create(source))
		if err != nil || id <= 0 {
			t.Fatal("missing clock fixture", id, err)
		}
		p := run("preview", obj{"compId": id, "profileRuns": 3, "remember": true, "output": "timings"})
		f := p["frames"].([]any)[0].(obj)
		if f["repeatStable"] != true || f["frameIndex"] != json.Number("1") {
			t.Fatalf("playhead at %s fps: %v", rate, f)
		}
		ref := run("compare_frame", obj{"compId": id, "referenceId": p["referenceId"]})
		if ref["complete"] != true || ref["needsReview"] != false {
			t.Fatal("exact replay", ref)
		}
		motion := run("preview_frames", obj{"compId": id, "frameIndices": []int{0, 1, 2}})
		rows := motion["frames"].([]any)
		if rows[1].(obj)["sampleTime"] == nil || rows[1].(obj)["time"] != f["time"] ||
			rows[1].(obj)["changeFromPrevious"].(obj)["changedPixels"] == json.Number("0") ||
			rows[2].(obj)["changeFromPrevious"].(obj)["changedPixels"] != json.Number("0") {
			t.Fatalf("wrong frame boundary at %s fps: %v", rate, rows)
		}
		layer := run("context", obj{"compId": id})["layers"].([]any)[0].(obj)
		at, err := f["time"].(json.Number).Float64()
		if err != nil {
			t.Fatal(err)
		}
		lid := layer["id"]
		edited := run("edit_layers", obj{"compId": id, "changes": []obj{{"layerId": lid, "opacityKeys": []obj{
			{"time": 0, "value": 0}, {"time": at, "value": 50}, {"time": 2 * at, "value": 100},
		}}}})
		if edited["status"] != "succeeded" {
			t.Fatal(edited)
		}
		view := run("context", obj{"compId": id, "observe": obj{"layerIds": []any{lid}, "properties": []string{"opacity.keys"}}})
		keys := view["snapshot"].(obj)["rows"].([]any)[0].(obj)["keys"].([]any)
		if len(keys) != 3 {
			t.Fatal(keys)
		}
		for i, k := range keys {
			v, err := k.(obj)["time"].(json.Number).Float64()
			if err != nil || math.Abs(v-float64(i)*at) > 1e-9 {
				t.Fatalf("time drift at %s fps: %v", rate, k)
			}
		}
		t.Logf("%s fps, playhead and keys match frame clock %v", rate, p["frameDuration"])
	}
}
