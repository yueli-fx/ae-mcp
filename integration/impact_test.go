package integration

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

// The driver has no source link to Relay. Only an expression joins them.
// The output contains two uses of Relay. Control must remain unchanged.
const impactFixture = `(function(){
 var items=app.project.items;
 function comp(n,fps){return items.addComp("MCP "+n,960,540,1,2,fps);}
 function title(c,s,size,x,y,color){
  var l=c.layers.addText(s), p=l.property("ADBE Text Properties").property("ADBE Text Document");
  var doc=p.value;doc.fontSize=size;doc.fillColor=color;doc.applyFill=true;doc.applyStroke=false;
  doc.justification=ParagraphJustification.CENTER_JUSTIFY;p.setValue(doc);
  var b=l.sourceRectAtTime(0,false);l.transform.anchorPoint.setValue([b.left+b.width/2,b.top+b.height/2]);
  l.transform.position.setValue([x,y]);return l;
 }
 var driver=comp("Driver",25),relay=comp("Relay",23.976),out=comp("Output",29.97),control=comp("Control",27);
 var a=title(driver,"Control",90,480,270,[1,1,1]);a.name="Control";
 var slider=a.property("ADBE Effect Parade").addProperty("ADBE Slider Control");
 slider.name="Fade";
 slider.property(1).expression="thisLayer.transform.opacity";
 var b=title(relay,"ECHO",146,480,270,[0.35,0.95,0.89]);
 b.transform.opacity.expression='comp("MCP Driver").layer("Control").effect("Fade")(1)';
 out.layers.addSolid([0.035,0.07,0.16],"Backdrop",960,540,1,2);
 for(var i=0;i<2;i++){
  var l=out.layers.add(relay);l.transform.scale.setValue([76,76]);l.transform.position.setValue([480,192+155*i]);
 }
 title(out,"MOTION      /      02",30,480,65,[1,1,1]);
 title(control,"CONTROL",96,480,270,[1,1,1]);
 return [driver.id,relay.id,out.id,control.id].join(",");
})()`

func checkImpact(t *testing.T, ids string, run func(string, obj) obj) {
	t.Helper()
	names := strings.Split(ids, ",")
	if len(names) != 4 {
		t.Fatal("missing impact fixture")
	}
	var comps []int
	for _, name := range names {
		id, err := strconv.Atoi(name)
		if err != nil || id <= 0 {
			t.Fatal("invalid impact comp ID")
		}
		comps = append(comps, id)
	}
	driver, relay, out, control := comps[0], comps[1], comps[2], comps[3]
	lid := run("context", obj{"compId": driver})["layers"].([]any)[0].(obj)["id"]
	before := run("impact", obj{"compId": driver, "layerId": lid, "maxEdge": 480, "watch": []obj{
		{"compId": relay, "frameIndices": []int{1, 12}, "expect": "changed"},
		{"compId": out, "frameIndices": []int{0, 15}, "expect": "changed"},
		{"compId": control, "frameIndices": []int{10}, "expect": "unchanged"},
	}})
	graph := before["graph"].(obj)
	links, _ := graph["links"].([]any)
	if len(links) != 3 || len(graph["compositions"].([]any)) != 3 || links[0].(obj)["kind"] != "expression" || links[0].(obj)["from"].(obj)["layerId"] != lid ||
		links[0].(obj)["effect"] != "Fade" || links[0].(obj)["parameter"] != json.Number("1") ||
		!strings.Contains(links[0].(obj)["property"].(string), "ADBE Opacity") {
		t.Fatal("missing expression or repeated uses", graph)
	}
	t.Logf("impact issues %v, disabled %v, coverage %v", graph["issueCount"], graph["disabledExpressions"], graph["issues"])
	if r := run("edit_layers", obj{"compId": driver, "changes": []obj{{"layerId": lid, "opacity": 25}}}); r["status"] != "succeeded" {
		t.Fatal(r)
	}
	after := run("compare_impact", obj{"compId": driver, "referenceId": before["referenceId"]})
	checks := after["watch"].([]any)
	if after["complete"] != true || after["graphChanged"] != false || len(after["imageCompIds"].([]any)) != 2 ||
		checks[0].(obj)["verdict"] != "changed" || checks[1].(obj)["verdict"] != "changed" || checks[2].(obj)["verdict"] != "unchanged" ||
		checks[1].(obj)["frames"].([]any)[1].(obj)["frameIndex"] != json.Number("15") {
		t.Fatal(after)
	}
	for _, c := range checks {
		if c.(obj)["needsReview"] != false {
			t.Fatal("unexpected review flag", c)
		}
	}
	t.Log("cross-comp expression, both nested uses and negative control verified")
}
