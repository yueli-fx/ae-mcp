package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/yueli-fx/ae-mcp/internal/bridge"
)

// Deliberately separate from edit_layers: an older server must never interpret
// a rehearsal as an ordinary write by ignoring an unfamiliar option.
type rehearsalRequest struct {
	target
	BlankProject  string       `json:"blankProject" jsonschema:"Project address of a different, explicitly selected empty untitled AE instance of the same version. This instance will open the copy."`
	IfRenderStamp string       `json:"ifRenderStamp" jsonschema:"Current source stamp from ae_context. Nothing is applied to the source."`
	Changes       []layerEdit  `json:"changes" jsonschema:"1–32 native edits to distinct layer IDs in the source composition. Applied only in the copy."`
	Observe       *observation `json:"observe,omitempty"`
	Times         []float64    `json:"times,omitempty" jsonschema:"1–9 ascending seconds to remember in the copy before editing. Defaults to the playhead."`
	FrameIndices  []int        `json:"frameIndices,omitempty" jsonschema:"1–9 increasing frame numbers from composition start, zero-based. Use instead of times."`
	MaxEdge       int          `json:"maxEdge,omitempty" jsonschema:"Preview size 64–1920. Default 960."`
	RequestID     string       `json:"requestId,omitempty" jsonschema:"32 lowercase hex characters for deduplication and recovery with --receipt-dir."`
}

func registerRehearsal(s *mcp.Server, host Backend, opts Options, frames *frameMemory) {
	register(s, "rehearse_edit", "Try a native edit on a new AEP copy in a second blank AE instance. Leaves the copy open with unsaved edits. External media remain linked. Review impact and pass copyProject as project with referenceId to ae_compare_frame. Never applies to the source.", false, true, false,
		func(ctx context.Context, q rehearsalRequest) (bridge.Result, error) {
			source, _, _ := strings.Cut(q.Project, "/")
			dest, suffix, _ := strings.Cut(q.BlankProject, "/")
			if source == "" || dest == "" || suffix == "" || source == dest {
				return bridge.Result{}, errors.New("select a different empty AE instance with ae_sessions and ae_project")
			}
			if q.CompID < 1 || q.IfRenderStamp == "" || len(q.Changes) == 0 || len(q.Changes) > 32 {
				return bridge.Result{}, errors.New("provide a source compId, ifRenderStamp and 1–32 layer changes")
			}
			if err := q.Observe.validate(q.CompID); err != nil {
				return bridge.Result{}, err
			}
			if err := (previewRequest{Times: q.Times, FrameIndices: q.FrameIndices, MaxEdge: q.MaxEdge}).validateSamples(9); err != nil {
				return bridge.Result{}, err
			}
			// Put all cross-instance calls inside the same request-ID boundary.
			w := writeRequest{project: q.Project, id: q.RequestID, operation: "rehearse_v6", args: q, changes: q.Changes}
			w.perform = func(ctx context.Context, a *writeAttempt) (bridge.Result, error) {
				return q.rehearse(ctx, a, frames, source, dest, opts.ProjectDir)
			}
			return w.submit(ctx, host, opts)
		})
}

func checkInstances(host Backend, source, dest string) error {
	sessions, err := host.Sessions()
	if err != nil {
		return err
	}
	var a, b bridge.Session
	for _, s := range sessions {
		switch s.ID {
		case source:
			a = s
		case dest:
			b = s
		}
	}
	if a.PID <= 0 || b.PID <= 0 || a.PID == b.PID || a.Version == "" || a.Version != b.Version {
		return errors.New("rehearsal needs two visible AE instances of the same version. Check ae_sessions and any --pid restriction")
	}
	return nil
}

func (q rehearsalRequest) rehearse(ctx context.Context, a *writeAttempt, frames *frameMemory, source, dest, base string) (bridge.Result, error) {
	var empty bridge.Result
	host, d := a.host, a.data
	// Reserve two steps for copying and opening, and one for the final
	// edit. Finishing the preview alone must not signal a finished write.
	preview := previewRequest{Times: q.Times, FrameIndices: q.FrameIndices, MaxEdge: q.MaxEdge}
	total := float64(preview.count() + 3)
	d["sourceProject"], d["compId"] = q.Project, q.CompID
	if err := a.enter("destination"); err != nil {
		return empty, err
	}
	if err := checkInstances(host, source, dest); err != nil {
		return empty, err
	}
	blank, err := host.Call(ctx, dest, "project", map[string]int{"offset": 0, "limit": 1})
	if err != nil {
		return empty, err
	}
	b := blank.Data
	if b["project"] != q.BlankProject || b["path"] != "" || b["modified"] != false || b["itemCount"] != float64(0) {
		return empty, errors.New("destination must still be the selected empty, untitled, unmodified AE project")
	}

	if err := progress(ctx, 0, total, "Checking source and saving rehearsal copy"); err != nil {
		return empty, err
	}
	dir := filepath.Join(base, "Rehearsals")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return empty, err
	}
	var token [16]byte
	rand.Read(token[:])
	path := filepath.Join(dir, hex.EncodeToString(token[:])+".aep")
	d["copyPath"] = path
	if err := a.enter("copy"); err != nil {
		return empty, err
	}
	saved, err := a.send(ctx, source, "rehearse_save_v6", struct {
		rehearsalRequest
		Path string `json:"path"`
	}{q, path})
	if err != nil {
		return empty, err
	}
	if saved.Data["status"] == "failed" {
		return saved, nil
	}
	identity, _ := saved.Data["identity"].(map[string]any)
	comp, _ := identity["comp"].(map[string]any)
	layers, _ := identity["layers"].([]any)
	playhead, hasTime := comp["time"].(float64)
	if saved.Data["status"] != "saved" || saved.Data["project"] != q.Project || identity["renderStamp"] != q.IfRenderStamp ||
		comp["id"] != float64(q.CompID) || !hasTime || len(layers) != len(q.Changes) {
		return empty, errors.New("AE did not confirm the source and targets. Inspect the copy before continuing")
	}
	ids := make([]int, len(q.Changes))
	shared := []map[string]any{}
	for i, change := range q.Changes {
		row, _ := layers[i].(map[string]any)
		if row["id"] != float64(change.LayerID) {
			return empty, errors.New("source layer identity changed")
		}
		ids[i] = change.LayerID
		if row["sourceUsage"] != nil {
			shared = append(shared, map[string]any{"layerId": change.LayerID, "sourceItemId": row["sourceItemId"], "usage": row["sourceUsage"]})
		}
	}
	usage := comp["usage"]
	if usage == nil {
		usage = map[string]any{"count": 0, "examples": []any{}}
	}
	d["impact"] = map[string]any{"compUsage": usage, "sharedSources": shared, "scope": "Direct references to the edited comp and shared sources of edited layers. External files remain linked. Expressions and indirect uses are not traced."}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return empty, errors.New("missing or empty rehearsal file. No switch requested")
	}

	if err := a.enter("open"); err != nil {
		return empty, err
	}
	if err := progress(ctx, 1, total, "Opening and verifying rehearsal copy"); err != nil {
		return empty, err
	}
	opened, err := a.send(ctx, dest, "rehearse_open_v6", map[string]string{"project": q.BlankProject, "path": path})
	if err != nil {
		return empty, fmt.Errorf("check the destination before opening another copy: %w", err)
	}
	project, _ := opened.Data["project"].(string)
	openedPath, _ := opened.Data["path"].(string)
	actual, err := os.Stat(openedPath)
	if err != nil || !os.SameFile(info, actual) || !strings.HasPrefix(project, dest+"/") || project == q.BlankProject || opened.Data["modified"] != false {
		return empty, errors.New("AE did not confirm the expected clean copy. Check the destination. No layer edit was sent")
	}
	d["copyProject"] = project
	if err := a.enter("verify"); err != nil {
		return empty, err
	}
	t := target{Project: project, CompID: q.CompID}
	view, err := host.Call(ctx, dest, "context", contextRequest{target: t, LayerIDs: ids, Limit: len(ids), IncludeUsage: true})
	if err != nil {
		return empty, err
	}
	stamp, _ := view.Data["renderStamp"].(string)
	if stamp == "" || !reflect.DeepEqual(view.Data["comp"], comp) || !reflect.DeepEqual(view.Data["layers"], layers) {
		return empty, errors.New("copy differs in composition, target layers or shared references. No layer edit was sent")
	}

	if err := a.enter("preview"); err != nil {
		return empty, err
	}
	preview.target = t
	if q.Times == nil && q.FrameIndices == nil {
		preview.Time = &playhead
	}
	sampling := context.WithValue(ctx, progressKey{}, progressSink(func(_ context.Context, n, _ float64, msg string) error {
		return progress(ctx, n+2, total, msg)
	}))
	seq, err := capture(sampling, host, preview, 9)
	if err != nil {
		return empty, err
	}
	if seq.stamp != stamp {
		return empty, errors.New("copy changed during capture. No layer edit was sent")
	}
	seq.describeFrames(d)
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	if err := frames.remember(seq, d); err != nil {
		return empty, err
	}
	times := make([]float64, len(seq.samples))
	for i, s := range seq.samples {
		times[i] = s.at
	}
	d["times"] = times
	if err := a.enter("edit"); err != nil {
		return empty, err
	}
	edit := editRequest{target: t, Changes: q.Changes, IfRenderStamp: stamp, Observe: q.Observe}
	result, err := a.send(ctx, dest, "rehearse_apply_v6", struct {
		editRequest
		Path     string  `json:"path"`
		Playhead float64 `json:"playhead"`
	}{edit, path, playhead})
	if err != nil {
		return empty, err
	}
	if q.Observe != nil && result.Data != nil {
		finishObservation(result.Data, project, q.Observe)
	}
	if result.Data["status"] == "succeeded" {
		d["stage"] = "complete"
		// Never replace an authoritative write reply with a notification error.
		_ = progress(ctx, total, total, "Rehearsal copy edited")
	}
	return result, nil
}
