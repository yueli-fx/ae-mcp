package impact

import (
	"encoding/json"
	"strings"
	"testing"
)

func expr(body string) Expression {
	return Expression{Path: "ADBE Transform Group/ADBE Opacity", Text: body, Enabled: true}
}
func TestNestedReferencesAndSiblingIsolation(t *testing.T) {
	s := Snapshot{Comps: []Composition{
		{ID: 1, Name: "控件", Layers: []Layer{{ID: 7, Name: "amount"}, {ID: 8, Name: "other"}}},
		{ID: 2, Name: "title", Layers: []Layer{{ID: 4, Expressions: []Expression{expr(`/* comp('Bogus') */ comp("\u63a7件").layer('amount').opacity`)}}, {ID: 5, Parent: 4}}},
		{ID: 3, Name: "out", Layers: []Layer{{ID: 9, Source: 2}, {ID: 6, Source: 2}}},
		{ID: 4, Name: "out2", Layers: []Layer{{ID: 17, Source: 3}}},
		{ID: 5, Name: "no", Layers: []Layer{{ID: 13, Expressions: []Expression{expr(`var str="comp('控件')"; /layer\(4\)/; comp('控件').layer(2).opacity`)}}}},
	}}
	r, err := Analyze(t.Context(), s, Node{1, 7})
	if err != nil || r.IssueCount != 0 || len(r.Links) != 5 || len(r.Consumers) != 4 || len(r.Consumers[3].Via) != 3 {
		t.Fatal(r, err)
	}
	if e := r.Links[0]; e.From != (Node{1, 7}) || e.To != (Node{2, 4}) || e.Selector != "name" || e.Kind != "expression" {
		t.Fatal(e)
	}
	r, err = Analyze(t.Context(), s, Node{1, 8})
	if err != nil || len(r.Consumers) != 2 || r.Consumers[1].ID != 5 || r.Links[0].Selector != "index" {
		t.Fatal(r, err)
	}
	r, err = Analyze(t.Context(), s, Node{2, 4})
	if err != nil || len(r.Inputs) != 1 || r.Inputs[0].From != (Node{1, 7}) {
		t.Fatal(r, err)
	}
	r, err = Analyze(t.Context(), s, Node{Comp: 1})
	if err != nil || len(r.Consumers) != 5 {
		t.Fatal(r, err)
	}
}
func TestEffectControlEvidence(t *testing.T) {
	s := Snapshot{Comps: []Composition{{ID: 3, Name: "Rig", Layers: []Layer{
		{ID: 11, Name: "Master"},
		{ID: 12, Name: "Caption", Parent: 11, Expressions: []Expression{
			expr(`thisComp.layer("Master").effect("Fade")("Slider") + effect(1)(1) + parent.effect("Offset")(1)`),
		}},
	}}}}
	r, err := Analyze(t.Context(), s, Node{3, 12})
	if err != nil || len(r.Inputs) != 4 || r.IssueCount != 0 {
		t.Fatal(err, r)
	}
	controls := map[string]Link{}
	for _, e := range r.Inputs {
		controls[e.Selector] = e
	}
	if controls["name"].Effect != "Fade" || controls["name"].Parameter != "Slider" || controls["self"].Effect != 1 || controls["parent"].Parameter != 1 {
		t.Fatal(controls)
	}
}

func TestAmbiguityDynamicDisabledAndCycles(t *testing.T) {
	disabled := expr("thisComp.layer(1)")
	disabled.Enabled = false
	s := Snapshot{Comps: []Composition{
		{ID: 1, Name: "dup", Layers: []Layer{
			{ID: 8, Name: "A", Expressions: []Expression{expr("thisComp.layer(2).opacity")}},
			{ID: 9, Name: "A", Expressions: []Expression{expr("layer(1).opacity"), disabled}},
			{ID: 10, Expressions: []Expression{expr(`comp("dup").layer(1);layer("A"); thisComp.layer(index+1); comp(userInput); layer(50);`), expr("1+"), expr("var layer=function(){};layer(1)")}},
		}},
		{ID: 2, Name: "dup", Layers: []Layer{}},
	}}
	r, err := Analyze(t.Context(), s, Node{1, 8})
	if err != nil || r.Disabled != 1 || r.IssueCount != 7 || len(r.Links) != 2 || len(r.Consumers) != 1 {
		t.Fatal(r, err)
	}
	raw, _ := json.Marshal(r)
	if strings.Contains(string(raw), "userInput") {
		t.Fatal("raw expression escaped the parser")
	}
	if _, err := Analyze(t.Context(), s, Node{1, 42}); err == nil {
		t.Fatal("missing target accepted")
	}
}
