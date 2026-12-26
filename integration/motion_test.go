package integration

import (
	"encoding/json"
	"strconv"
	"testing"
)

const motionFixture = `(function(){
 var c=app.project.items.addComp("MCP Motion",960,540,1,2,23.976);
 var step=c.frameDuration;
 var bg=c.layers.addSolid([0.035,0.055,0.13],"Night",960,540,1,2);
 function title(s,size,x,y,color){
  var l=c.layers.addText(s), p=l.property("ADBE Text Properties").property("ADBE Text Document");
  var d=p.value;d.fontSize=size;d.font="Arial-BoldMT";d.fillColor=color;d.applyFill=true;d.applyStroke=false;
  d.justification=ParagraphJustification.CENTER_JUSTIFY;p.setValue(d);
  var b=l.sourceRectAtTime(0,false);l.transform.anchorPoint.setValue([b.left+b.width/2,b.top+b.height/2]);
  l.transform.position.setValue([x,y]);return l;
 }
 var ice=[0.37,0.95,0.86],white=[0.92,0.96,1];
 title("S T U D I O     /     0 1",28,480,105,ice);
 var text=title("ORBIT",164,480,256,white);
 text.transform.position.setValueAtTime(0,[480,315]);
 text.transform.position.setValueAtTime(5*step,[480,256]);
 text.transform.opacity.setValueAtTime(0,0);
 text.transform.opacity.setValueAtTime(5*step,100);
 var accent=c.layers.addSolid(ice,"Accent",620,12,1,2);
 accent.transform.position.setValue([480,390]);
 accent.transform.scale.setValueAtTime(12*step,[10,100]);
 accent.transform.scale.setValueAtTime(23*step,[100,100]);
 var flash=c.layers.addSolid([1,1,1],"Flash",960,540,1,2);
 flash.inPoint=8*step;
 flash.outPoint=9*step;
 flash.transform.opacity.setValueAtTime(8*step,100);
 c.time=11*step;
 return String(c.id);
})()`

func checkMotion(t *testing.T, id string, run func(string, obj) obj, saveSheet func()) {
	t.Helper()
	comp, err := strconv.Atoi(id)
	if err != nil || comp <= 0 {
		t.Fatal("invalid motion fixture ID")
	}
	before := run("context", obj{"compId": comp})
	var flash any
	for _, v := range before["layers"].([]any) {
		layer := v.(obj)
		if layer["name"] == "Flash" {
			flash = layer["id"]
		}
	}
	if flash == nil {
		t.Fatal("flash layer missing")
	}
	report := run("review_motion", obj{"compId": comp, "firstFrame": 0, "lastFrame": 23, "maxEdge": 320, "remember": true})
	saveSheet()
	r := report["motion"].(obj)
	pops := r["singleFrameReturns"].([]any)
	if len(pops) != 1 || pops[0] != json.Number("8") || report["frameCount"] != json.Number("24") || report["needsReview"] != true || report["cuesLimited"] != false {
		t.Fatal("expected isolated flash", report)
	}
	cues := map[string]any{}
	for _, v := range report["nearbyCues"].([]any) {
		e := v.(obj)
		if e["layerId"] == flash {
			cues[e["kind"].(string)] = e["frameIndex"]
		}
	}
	if cues["in"] != json.Number("8") || cues["out"] != json.Number("9") || cues["opacityKey"] != json.Number("8") {
		t.Fatal("missing timeline evidence", cues)
	}
	after := run("context", obj{"compId": comp})
	if after["comp"].(obj)["time"] != before["comp"].(obj)["time"] || after["renderStamp"] != report["renderStamp"] {
		t.Fatal("scan disturbed AE")
	}
	edit := run("edit_layers", obj{"compId": comp, "ifRenderStamp": report["renderStamp"], "changes": []obj{{"layerId": flash, "visible": false}}})
	if edit["status"] != "succeeded" {
		t.Fatal(edit)
	}
	check := run("compare_frame", obj{"compId": comp, "referenceId": report["referenceId"], "regions": []obj{{"frameIndex": 8, "bounds": []int{0, 0, 960, 540}}}})
	spans := check["changedRanges"].([]any)
	if check["complete"] != true || check["needsReview"] != false || check["frameCount"] != json.Number("24") || len(spans) != 1 ||
		spans[0].(obj)["firstFrame"] != json.Number("8") || spans[0].(obj)["lastFrame"] != json.Number("8") {
		t.Fatal("unexpected deltas", check)
	}
	fixed := run("review_motion", obj{"compId": comp, "firstFrame": 6, "lastFrame": 10, "maxEdge": 320})
	if len(fixed["motion"].(obj)["singleFrameReturns"].([]any)) != 0 {
		t.Fatal("flash persisted", fixed)
	}
	t.Logf("one-frame flash at 8, AE cues %v, sheet %v, all 24 frames rechecked", cues, r["frameIndices"])
}
