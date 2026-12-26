package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"reflect"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/yueli-fx/ae-mcp/internal/bridge"
	"github.com/yueli-fx/ae-mcp/internal/impact"
)

type impactWatch struct {
	CompID       int    `json:"compId" jsonschema:"Output or control composition ID. Use each ID once."`
	FrameIndices []int  `json:"frameIndices" jsonschema:"1–9 increasing zero-based frames in this composition's own timeline."`
	Expect       string `json:"expect,omitempty" jsonschema:"changed requires at least one sampled change. unchanged forbids changes. inspect reports deltas without an expectation."`
}
type impactRequest struct {
	target
	LayerID int           `json:"layerId,omitempty" jsonschema:"Trace this layer and its consumers. Omit to start at every layer in the composition."`
	Watch   []impactWatch `json:"watch,omitempty" jsonschema:"Optional pre-edit baseline. Up to 6 distinct compositions and 18 frames total. Include unrelated controls to detect collateral changes."`
	MaxEdge int           `json:"maxEdge,omitempty" jsonschema:"64–960 pixels per watch image, default 480."`
}
type verifyImpactRequest struct {
	target
	ReferenceID string `json:"referenceId" jsonschema:"Process-local ID returned by ae_impact with watch. Use the same project and starting compId."`
	Threshold   int    `json:"threshold,omitempty" jsonschema:"Visible channel tolerance from 0 to 255. Default 0."`
}
type impactBaseline struct {
	root    target
	layer   int
	report  impact.Report
	samples []*sequence
	expect  []string
}

func readImpact(ctx context.Context, host Backend, t target, layer int) (impact.Snapshot, impact.Report, error) {
	var snapshot impact.Snapshot
	var report impact.Report
	session, key, _ := strings.Cut(t.Project, "/")
	if session == "" || key == "" || t.CompID <= 0 || layer < 0 {
		return snapshot, report, errors.New("choose a project, composition and optional layer ID")
	}
	result, err := host.Call(ctx, session, "impact_v6", t)
	if err != nil {
		return snapshot, report, err
	}
	raw, err := json.Marshal(result.Data)
	if err != nil {
		return snapshot, report, err
	}
	if json.Unmarshal(raw, &snapshot) != nil || snapshot.Project != t.Project || snapshot.RenderStamp == "" || snapshot.Comps == nil {
		return snapshot, report, errors.New("incomplete impact snapshot. Install the matching plugin and restart After Effects")
	}
	report, err = impact.Analyze(ctx, snapshot, impact.Node{Comp: t.CompID, Layer: layer})
	return snapshot, report, err
}

func watchProgress(ctx context.Context, i, n int) context.Context {
	return context.WithValue(ctx, progressKey{}, progressSink(func(_ context.Context, done, total float64, msg string) error {
		if i > 0 && done == 0 {
			return ctx.Err()
		}
		return progress(ctx, float64(i)+done/total, float64(n), fmt.Sprintf("Composition %d/%d. %s", i+1, n, msg))
	}))
}
func unwatched(r impact.Report, seqs []*sequence) []int {
	ids := []int{}
	watched := map[int]bool{}
	for _, s := range seqs {
		watched[s.CompID] = true
	}
	for _, c := range r.Consumers {
		if !watched[c.ID] {
			ids = append(ids, c.ID)
		}
	}
	return ids
}

func (m *frameMemory) inspectImpact(ctx context.Context, host Backend, q impactRequest) (bridge.Result, error) {
	var empty bridge.Result
	if q.MaxEdge == 0 {
		q.MaxEdge = 480
	}
	if q.MaxEdge < 64 || q.MaxEdge > 960 || len(q.Watch) > 6 {
		return empty, errors.New("choose at most 6 watches and maxEdge 64–960")
	}
	seen := map[int]bool{}
	total := 0
	for _, w := range q.Watch {
		total += len(w.FrameIndices)
		if w.CompID <= 0 || seen[w.CompID] || len(w.FrameIndices) == 0 || total > 18 {
			return empty, errors.New("choose distinct watch compositions with at least one frame each, up to 18 frames total")
		}
		if err := (previewRequest{FrameIndices: w.FrameIndices}).validateSamples(9); err != nil {
			return empty, err
		}
		if w.Expect != "" && w.Expect != "inspect" && w.Expect != "changed" && w.Expect != "unchanged" {
			return empty, errors.New("expect must be changed, unchanged or inspect")
		}
		seen[w.CompID] = true
	}
	snapshot, report, err := readImpact(ctx, host, q.target, q.LayerID)
	if err != nil {
		return empty, err
	}
	for _, c := range snapshot.Comps {
		delete(seen, c.ID)
	}
	if len(seen) != 0 {
		return empty, errors.New("watch composition not found. Refresh ae_project")
	}
	d := map[string]any{"project": q.Project, "compId": q.CompID, "layerId": q.LayerID, "renderStamp": snapshot.RenderStamp, "graph": report,
		"scope": "Static candidates, not proof of changed pixels. Links point from source to consumer. Check issues across the project. Dynamic code, indirect controls and plugin dependencies may be absent."}
	review := report.Limited || report.IssueCount != 0
	base := &impactBaseline{root: q.target, layer: q.LayerID, report: report}
	rows := []map[string]any{}
	size := 0
	for i, w := range q.Watch {
		// Capture twice to detect an unstable baseline before risking a false pass.
		runs := 2
		s, err := capture(watchProgress(ctx, i, len(q.Watch)), host, previewRequest{target: target{q.Project, w.CompID}, FrameIndices: w.FrameIndices, MaxEdge: q.MaxEdge, ProfileRuns: &runs}, 9)
		if err != nil {
			return empty, fmt.Errorf("watch comp %d: %w", w.CompID, err)
		}
		if s.stamp != snapshot.RenderStamp {
			return empty, errors.New("project changed between scan and capture. Start a new impact check")
		}
		if w.Expect == "" {
			w.Expect = "inspect"
		}
		row := s.metadata()
		s.describeFrames(row)
		review = review || row["needsReview"] == true
		row["expect"] = w.Expect
		rows = append(rows, row)
		size += s.byteSize()
		base.samples = append(base.samples, s)
		base.expect = append(base.expect, w.Expect)
	}
	d["needsReview"] = review
	if len(rows) > 0 {
		d["watch"], d["unwatchedCompIds"] = rows, unwatched(report, base.samples)
		if err := ctx.Err(); err != nil {
			return empty, err
		}
		if err := m.store(reference{size: size, impact: base}, d); err != nil {
			return empty, err
		}
	}
	return bridge.Result{Data: d}, nil
}

func (m *frameMemory) compareImpact(ctx context.Context, host Backend, q verifyImpactRequest) (*mcp.CallToolResult, any, error) {
	b := m.lookupReference(q.ReferenceID).impact
	if b == nil || b.root != q.target {
		return nil, nil, errors.New("impact reference expired, evicted or belongs to another project or starting composition")
	}
	if q.Threshold < 0 || q.Threshold > 255 {
		return nil, nil, errors.New("choose threshold 0–255")
	}
	snap, report, err := readImpact(ctx, host, b.root, b.layer)
	if err != nil {
		return nil, nil, err
	}
	changedGraph := !reflect.DeepEqual(b.report.Links, report.Links) || !reflect.DeepEqual(b.report.Inputs, report.Inputs)
	d := map[string]any{"project": q.Project, "compId": q.CompID, "referenceId": q.ReferenceID, "renderStamp": snap.RenderStamp, "graphChanged": changedGraph, "unwatchedCompIds": unwatched(report, b.samples),
		"scope": "Only watched frames at this threshold. Each PNG shows before, after and highlight of the largest sampled change for one composition, in imageCompIds order."}
	complete := true
	review := changedGraph || b.report.Limited || report.Limited || b.report.IssueCount > 0 || report.IssueCount > 0
	if review {
		d["graph"] = report
		d["baselineIssueCount"] = b.report.IssueCount
	}
	images := []*image.NRGBA{}
	ids := []int{}
	rows := []map[string]any{}
	for i, s := range b.samples {
		limit := 1
		row, pics, err := compareSequence(watchProgress(ctx, i, len(b.samples)), host, compareRequest{target: s.target, ReferenceID: q.ReferenceID, Threshold: q.Threshold, DiffLimit: &limit}, s, true)
		if err != nil {
			return nil, nil, err
		}
		row["expect"] = b.expect[i]
		if stamp, ok := row["renderStamp"].(string); ok && stamp != snap.RenderStamp {
			return nil, nil, errors.New("project changed between watched compositions. Compare again")
		}
		if row["complete"] != true {
			row["verdict"] = "incomplete"
			complete = false
			review = true
		} else {
			changed := len(pics) > 0
			row["verdict"] = "unchanged"
			if changed {
				row["verdict"] = "changed"
			}
			if (b.expect[i] == "changed" && !changed) || (b.expect[i] == "unchanged" && changed) {
				row["expectationMissed"], row["needsReview"] = true, true
			}
		}
		if len(pics) > 0 {
			images = append(images, pics[0])
			ids = append(ids, s.CompID)
		}
		review = review || row["needsReview"] == true
		rows = append(rows, row)
	}
	d["watch"], d["imageCompIds"], d["complete"], d["needsReview"] = rows, ids, complete, review
	content, err := encodeImages(ctx, images)
	return imageResult(d, content, err)
}

func (m *frameMemory) registerImpact(s *mcp.Server, host Backend) {
	register(s, "impact", "Trace consumers of a layer or comp through nested precomps, parents and static expression references. Inspect graph.issues. Optionally watch selected output and control compositions before editing, then call ae_compare_impact.", true, false, false,
		func(ctx context.Context, q impactRequest) (bridge.Result, error) {
			return m.inspectImpact(ctx, host, q)
		})
	mcp.AddTool(s, readTool("compare_impact", "Recheck an ae_impact baseline across compositions. Reports missed expectations, changed graph, unwatched candidates and before/after/highlight PNGs. Check complete and needsReview."),
		func(ctx context.Context, req *mcp.CallToolRequest, q verifyImpactRequest) (*mcp.CallToolResult, any, error) {
			return m.compareImpact(withProgress(ctx, req), host, q)
		})
}
