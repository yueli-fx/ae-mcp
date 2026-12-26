package integration

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
)

// The title comp is used twice in the intro and once in the outro. Its
// nested source also appears directly in the intro.
const rehearsalFixture = `(function () {
  var items = app.project.items;
  function comp(name) {return items.addComp(name, 960, 540, 1, 3, 25);}
  var title = comp("MCP 原始标题");
  var text = title.layers.addText("ORIGINAL");
  text.name = "标题";
  text.transform.position.setValue([120, 205]);
  var other = title.layers.addText("UNCHANGED");
  other.name = "标题";
  other.transform.position.setValue([120, 405]);
  var end = comp("MCP 共享来源");
  var logo = title.layers.add(end);
  logo.name = "共享层";
  var parent = comp("MCP 片头");
  parent.layers.add(title);
  parent.layers.add(title);
  parent.layers.add(end);
  comp("MCP 片尾").layers.add(title);
  title.time = 0.4;
  return String(title.id);
})()`

func checkRehearsal(t *testing.T, source, blank, id string, call func(string, obj, bool) obj) {
	t.Helper()
	comp, err := strconv.Atoi(id)
	if err != nil || comp < 1 {
		t.Fatalf("invalid fixture ID %q", id)
	}
	project := func(session string) obj { return call("project", obj{"session": session}, false) }
	layers := func(p any) obj {
		return call("context", obj{"project": p, "compId": comp, "includeUsage": true}, false)
	}
	original, before := project(*session), layers(source)
	rows := before["layers"].([]any)
	nested, sibling, title := rows[0].(obj), rows[1].(obj), rows[2].(obj)
	if title["name"] != sibling["name"] || title["text"] != "ORIGINAL" || nested["visible"] != true {
		t.Fatal("invalid source fixture")
	}
	const requestID = "abcd1234abcd1234abcd1234abcd1234"
	// End-exclusive frame 75 must fail on the source, before saving or opening.
	call("rehearse_edit", obj{"project": source, "blankProject": blank, "compId": comp,
		"ifRenderStamp": before["renderStamp"], "frameIndices": []int{0, 75},
		"changes": []obj{{"layerId": title["id"], "text": "INVALID"}}}, true)
	if project(*other)["project"] != blank {
		t.Fatal("invalid frames switched the destination")
	}
	q := obj{
		"project": source, "blankProject": blank, "compId": comp, "ifRenderStamp": before["renderStamp"],
		"frameIndices": []int{0, 12, 25}, "maxEdge": 480, "requestId": requestID,
		"changes": []obj{{"layerId": title["id"], "text": "REHEARSED"}, {"layerId": nested["id"], "visible": false}},
		"observe": obj{"layerIds": []any{title["id"], sibling["id"]}, "properties": []string{"sourceText", "position"},
			"expected": []obj{{"layerId": title["id"], "property": "sourceText", "value": "ORIGINAL"}}},
	}
	result := call("rehearse_edit", q, false)
	copyID := result["copyProject"]
	copyDoc := project(*other)
	if result["status"] != "succeeded" || result["sourceProject"] != source || copyID == blank || copyID != copyDoc["project"] ||
		copyDoc["modified"] != true || len(result["changes"].([]any)) != 1 || len(result["unchanged"].([]any)) != 3 {
		t.Fatal("expected an unsaved native edit in the copy", result)
	}
	impact := result["impact"].(obj)
	shared := impact["sharedSources"].([]any)
	if impact["compUsage"].(obj)["count"] != json.Number("3") || len(shared) != 1 ||
		shared[0].(obj)["sourceItemId"] != nested["sourceItemId"] || shared[0].(obj)["usage"].(obj)["count"] != json.Number("2") {
		t.Fatal("incorrect shared-source impact", impact)
	}
	copied := layers(copyID)["layers"].([]any)
	if copied[0].(obj)["visible"] != false || copied[1].(obj)["text"] != "UNCHANGED" || copied[2].(obj)["text"] != "REHEARSED" {
		t.Fatal("wrong copy edit", copied)
	}
	diff := obj{"project": source, "compId": comp, "referenceId": result["referenceId"]}
	call("compare_frame", diff, true)
	diff["project"] = copyID
	verified := call("compare_frame", diff, false)
	frames := verified["frames"].([]any)
	if len(frames) != 3 || verified["complete"] != true {
		t.Fatal(verified)
	}
	for i, f := range frames {
		if f.(obj)["frameIndex"] != json.Number([]string{"0", "12", "25"}[i]) {
			t.Fatal("changed frame index", f)
		}
		if f.(obj)["changeFromReference"].(obj)["changedPixels"] == json.Number("0") {
			t.Fatal(f)
		}
	}
	if again := call("rehearse_edit", q, false); again["referenceId"] != result["referenceId"] || again["copyProject"] != copyID {
		t.Fatal("replayed the rehearsal")
	}
	q["blankProject"] = copyID
	q["requestId"] = "1234abcd1234abcd1234abcd1234abcd"
	call("rehearse_edit", q, true)
	files, err := os.ReadDir(filepath.Join(*rehearsalDir, "Rehearsals"))
	if err != nil || len(files) != 1 || files[0].Name() != filepath.Base(result["copyPath"].(string)) {
		t.Fatal(files, err)
	}
	if !reflect.DeepEqual(project(*session), original) || !reflect.DeepEqual(layers(source), before) {
		t.Fatal("source state changed during rehearsal")
	}
}
