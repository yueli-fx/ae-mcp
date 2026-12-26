package integration

import (
	"encoding/json"
	"slices"
	"strconv"
	"testing"
)

// Only setup needs scripting. The editor and verifier use the native tools.
const reviewFixture = `(function () {
  var c = app.project.items.addComp("AE MCP Review", 960, 540, 1, 3, 25);
  function label(text, size, x, y) {
    var l = c.layers.addText(text);
    var prop = l.property("ADBE Text Properties").property("ADBE Text Document");
    var d = prop.value;
    d.resetCharStyle();
    d.font = "MicrosoftYaHei";
    d.fontSize = size;
    d.applyFill = true;
    d.fillColor = [1, 1, 1];
    d.applyStroke = false;
    d.justification = ParagraphJustification.LEFT_JUSTIFY;
    prop.setValue(d);
    l.name = "标题";
    l.transform.position.setValue([x, y]);
    return l;
  }
  var other = label("保留", 36, 70, 410);
  other.property("ADBE Text Properties").property("ADBE Text Document").expression = "value";
  other.threeDLayer = true;
  var title = label("晚风", 92, 320, 238);
  var fade = title.transform.opacity;
  fade.setValueAtTime(0, 0);
  fade.setValueAtTime(1, 100);
  fade.setTemporalEaseAtKey(1, [new KeyframeEase(0, 33)], [new KeyframeEase(0, 67)]);
  var logo = c.layers.addSolid([0.1, 0.8, 0.95], "标志", 54, 36, 1, 3);
  logo.transform.opacity.setValue(85);
  logo.transform.position.setValueAtTime(0, [810, 475]);
  logo.transform.position.setValueAtTime(2, [910, 475]);
  c.time = 0.4;
  for (var i = 1; i <= c.numLayers; ++i) c.layer(i).selected = false;
  title.selected = true;
  return String(c.id);
})()`

func checkRevisionScene(t *testing.T, id string, call func(string, obj, bool) obj) {
	t.Helper()
	comp, err := strconv.Atoi(id)
	if err != nil || comp < 1 {
		t.Fatalf("fixture returned an invalid comp ID %q", id)
	}
	run := func(name string, args obj) obj { return call(name, args, false) }
	before := run("context", obj{"compId": comp})
	layers := before["layers"].([]any)
	logo := layers[0].(obj)["id"]
	title, other := layers[1].(obj), layers[2].(obj)
	selected := before["selectedLayerIds"].([]any)
	if title["name"] != other["name"] || title["text"] != "晚风" || other["text"] != "保留" ||
		!slices.Equal(selected, []any{title["id"]}) {
		t.Fatal("expected one selected title and a second layer with the same name")
	}

	// This unselected title is 3D and has expression-driven text. Neither
	// isolation nor a native text edit may silently bypass those boundaries.
	call("preview", obj{"compId": comp, "layerId": other["id"]}, true)
	call("edit_layers", obj{"compId": comp, "changes": []obj{
		{"layerId": other["id"], "text": "SHOULD NOT APPLY", "fitText": false},
	}}, true)
	times := []float64{0, .5, 1, 2}
	baseline := func(layer any) obj {
		q := obj{"compId": comp, "times": times, "maxEdge": 480, "output": "sheet", "remember": true}
		if layer != nil {
			q["layerId"] = layer
		}
		return run("preview", q)
	}
	tracked := run("project", obj{"watchCompId": comp})
	whole, mark, isolated := baseline(nil), baseline(logo), baseline(title["id"])
	scope := obj{
		"layerIds":   []any{title["id"], other["id"]},
		"properties": []string{"name", "sourceText", "opacity.keys", "position", "scale", "anchorPoint"},
		"expected":   []obj{{"layerId": title["id"], "property": "sourceText", "value": "晚风"}},
	}
	edit := run("edit_layers", obj{"compId": comp, "observe": scope, "ifRenderStamp": whole["renderStamp"],
		"requestId": "aabcdef0123456789abcdef012345678",
		"changes":   []obj{{"layerId": title["id"], "text": "月灵", "fitText": false}}})
	changed := edit["changes"].([]any)
	if len(changed) != 1 || changed[0].(obj)["layerId"] != title["id"] ||
		changed[0].(obj)["property"] != "sourceText" || len(edit["unchanged"].([]any)) != 11 {
		t.Fatal(edit)
	}
	delta := run("project", obj{"sinceRevision": tracked["revision"]})
	rows := delta["changes"].(obj)["layers"].(obj)["changed"].([]any)
	if len(rows) != 1 || rows[0].(obj)["id"] != title["id"] || !slices.Contains(rows[0].(obj)["fields"].([]any), any("text")) {
		t.Fatal(delta)
	}
	next := run("project", obj{"sinceRevision": delta["revision"]})
	if len(next["changes"].(obj)["layers"].(obj)["changed"].([]any)) != 0 {
		t.Fatal(next)
	}

	// Deliberately move the expected region for just one sample.
	titleBox := []int{280, 110, 630, 295}
	var regions []obj
	for _, at := range times {
		box := titleBox
		if at == 1 {
			box = []int{0, 0, 100, 100}
		}
		regions = append(regions, obj{"time": at, "bounds": box})
	}
	for _, ref := range []obj{whole, mark, isolated} {
		diff := run("compare_frame", obj{"compId": comp, "referenceId": ref["referenceId"], "regions": regions, "diffLimit": 0})
		frames := diff["frames"].([]any)
		if diff["complete"] != true || diff["layerId"] != ref["layerId"] || len(frames) != len(times) {
			t.Fatal(diff)
		}
		for i, f := range frames {
			row := f.(obj)
			visibleChange := ref["layerId"] != logo && times[i] > 0
			pixelsChanged := row["changeFromReference"].(obj)["changedPixels"] != json.Number("0")
			if pixelsChanged != visibleChange || row["needsReview"] != (visibleChange && times[i] == 1) {
				t.Fatalf("layer %v at %gs: %v", ref["layerId"], times[i], row)
			}
		}
	}
	valid := run("compare_frame", obj{"compId": comp, "referenceId": whole["referenceId"], "regions": []obj{{"bounds": titleBox}}})
	if valid["complete"] != true || valid["needsReview"] != false {
		t.Fatal(valid)
	}
	after := run("context", obj{"compId": comp})
	layers = after["layers"].([]any)
	if !slices.Equal(selected, after["selectedLayerIds"].([]any)) || after["comp"].(obj)["time"] != before["comp"].(obj)["time"] ||
		layers[1].(obj)["text"] != "月灵" || layers[2].(obj)["text"] != "保留" {
		t.Fatal("unexpected playhead, selection or title change")
	}
	pick := run("pick_layer", obj{"compId": comp, "time": 1, "x": 860, "y": 475, "ifRenderStamp": after["renderStamp"]})
	if pick["layerId"] != logo {
		t.Fatal(pick)
	}
}
