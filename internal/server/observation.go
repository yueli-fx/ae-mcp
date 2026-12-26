package server

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
)

type effectPath struct {
	Index              int    `json:"index" jsonschema:"One-based applied effect index from ae_effects."`
	MatchName          string `json:"matchName"`
	ParameterIndex     int    `json:"parameterIndex"`
	ParameterMatchName string `json:"parameterMatchName"`
}
type observedField struct {
	LayerID  int    `json:"layerId"`
	Property string `json:"property"`
}
type expectedValue struct {
	observedField
	Value any `json:"value" jsonschema:"Exact current value, or complete key array for a .keys path."`
}
type observation struct {
	CompID             int             `json:"compId,omitempty" jsonschema:"Required for scripts. Otherwise defaults to the target composition."`
	LayerIDs           []int           `json:"layerIds" jsonschema:"1–32 persistent layer IDs. At most 128 layer/property pairs."`
	Time               *float64        `json:"time,omitempty" jsonschema:"Sample seconds. Defaults to the context time or playhead before writing."`
	Properties         []string        `json:"properties,omitempty" jsonschema:"name, visible, sourceText (plain), opacity, anchorPoint, position, positionX/Y/Z (separated), scale, rotationX/Y/Z or orientation. Append .keys for keys alone."`
	Effects            []effectPath    `json:"effects,omitempty" jsonschema:"Effect parameters to inspect on each layer. Writes reject ambiguous identities."`
	IncludeExpressions bool            `json:"includeExpressions,omitempty" jsonschema:"Include expression source. The SDK only reports evaluation errors."`
	Expected           []expectedValue `json:"expected,omitempty" jsonschema:"Writes only. Require exact values in this scope before mutation."`
}

func (o *observation) paths() []string {
	paths := append([]string{}, o.Properties...)
	for _, f := range o.Effects {
		paths = append(paths, fmt.Sprintf("effects.%d.%d", f.Index, f.ParameterIndex))
	}
	return paths
}

func (o *observation) validate(compID int) error {
	if o == nil {
		return nil
	}
	if o.CompID == 0 {
		o.CompID = compID
	}
	if o.CompID < 1 || compID != 0 && o.CompID != compID {
		return errors.New("observe.compId must identify the same composition, and is required for scripts")
	}
	paths := o.paths()
	if len(o.LayerIDs) < 1 || len(o.LayerIDs) > 32 || len(paths) == 0 || len(paths)*len(o.LayerIDs) > 128 || len(o.Expected) > 128 {
		return errors.New("choose 1–32 observation layer IDs and 1–128 layer/property pairs")
	}
	if o.Time != nil && *o.Time < 0 {
		return errors.New("observe.time must be nonnegative")
	}
	seen := map[string]bool{}
	for _, p := range paths {
		if p == "" || len(p) > 128 || seen[p] {
			return errors.New("provide distinct property paths of 1–128 bytes")
		}
		seen[p] = true
	}
	for _, f := range o.Effects {
		if f.Index < 1 || f.ParameterIndex < 1 || f.MatchName == "" || f.ParameterMatchName == "" {
			return errors.New("use effect and parameter indexes and matchNames from ae_effects")
		}
	}
	return nil
}

type snapshotRows map[observedField]map[string]any

func indexRows(snapshot map[string]any) snapshotRows {
	rows, _ := snapshot["rows"].([]any)
	out := snapshotRows{}
	for _, v := range rows {
		row, _ := v.(map[string]any)
		id, _ := row["layerId"].(float64)
		path, _ := row["property"].(string)
		out[observedField{int(id), path}] = row
	}
	return out
}

func describeSnapshot(d map[string]any, project string, o *observation) error {
	snap, _ := d["snapshot"].(map[string]any)
	if !matchingSample(snap, project, o) {
		return errors.New("AE did not confirm the observed project, composition and time")
	}
	_, _, coverage := inspect(o, snap, nil)
	snap["coverage"] = coverage
	return nil
}

func matchingSample(snap map[string]any, project string, o *observation) bool {
	at, ok := snap["time"].(float64)
	return ok && snap["project"] == project && snap["compId"] == float64(o.CompID) && (o.Time == nil || math.Abs(*o.Time-at) <= 0.000005)
}

func finishObservation(d map[string]any, project string, o *observation) {
	before, _ := d["before"].(map[string]any)
	after, _ := d["after"].(map[string]any)
	delete(d, "before")
	delete(d, "after")
	if !matchingSample(before, project, o) || !matchingSample(after, project, o) || after["time"] != before["time"] {
		// An interrupted inspection has no pair, even when one side was readable.
		after = map[string]any{}
	}
	changes, unchanged, coverage := inspect(o, before, after)
	coverage["project"] = project
	d["coverage"], d["changes"], d["unchanged"], d["outsideScope"] = coverage, changes, unchanged, "unknown"
	if len(changes) > 0 && d["status"] == "failed" && d["sideEffects"] == "unknown" {
		d["status"] = "partial"
	}
}

// A nil second snapshot denotes a read. An empty second snapshot denotes an
// interrupted write inspection, which cannot certify any unchanged fields.
func inspect(o *observation, before, after map[string]any) ([]map[string]any, []observedField, map[string]any) {
	a, b := indexRows(before), indexRows(after)
	changes := []map[string]any{}
	inspected, unchanged := []observedField{}, []observedField{}
	skipped, truncated, unsupported := []map[string]any{}, []map[string]any{}, []map[string]any{}
	paths := o.paths()
	for _, id := range o.LayerIDs {
		for _, path := range paths {
			f := observedField{id, path}
			x, y := a[f], b[f]
			issue := func(reason any) map[string]any {
				return map[string]any{"layerId": id, "property": path, "reason": reason}
			}
			if path == "sourceText" || path == "sourceText.keys" {
				unsupported = append(unsupported, issue("fontRuns and text styles are outside plain text inspection"))
			}
			if x["expressionDiagnostics"] != nil || y["expressionDiagnostics"] != nil {
				unsupported = append(unsupported, issue("expression diagnostics limited to host evaluation errors"))
			}
			check := func(row map[string]any, phase string) bool {
				for _, k := range []string{"skipped", "truncated", "unsupported"} {
					if reason, ok := row[k]; ok {
						entry := issue(reason)
						entry["phase"] = phase
						if row["expressionError"] != nil {
							entry["expressionError"] = row["expressionError"]
						}
						switch k {
						case "truncated":
							truncated = append(truncated, entry)
						case "unsupported":
							unsupported = append(unsupported, entry)
						default:
							skipped = append(skipped, entry)
						}
						return false
					}
				}
				key := "value"
				if strings.HasSuffix(path, ".keys") {
					key = "keys"
				}
				if row["matchName"] == nil || row["type"] == nil || row[key] == nil || row["expressionError"] != nil {
					entry := issue("missing or incomplete sample")
					entry["phase"] = phase
					skipped = append(skipped, entry)
					return false
				}
				return true
			}
			if after == nil {
				if check(x, "read") {
					inspected = append(inspected, f)
				}
				continue
			}
			left, right := check(x, "before"), check(y, "after")
			if !left || !right {
				continue
			}
			if x["matchName"] != y["matchName"] || x["type"] != y["type"] || !reflect.DeepEqual(x["effect"], y["effect"]) {
				skipped = append(skipped, issue("property identity changed"))
				continue
			}
			inspected = append(inspected, f)
			if reflect.DeepEqual(x, y) {
				unchanged = append(unchanged, f)
				continue
			}
			changes = append(changes, map[string]any{"layerId": id, "property": path, "before": x, "after": y})
		}
	}
	coverage := map[string]any{"scope": "selectedProperties", "project": before["project"], "compId": o.CompID, "layerIds": o.LayerIDs, "time": before["time"],
		"inspected": inspected, "skipped": skipped, "truncated": truncated, "unsupported": unsupported, "includeExpressions": o.IncludeExpressions}
	return changes, unchanged, coverage
}
