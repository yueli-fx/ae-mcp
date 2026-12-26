package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/yueli-fx/ae-mcp/internal/bridge"
)

type writeRequest struct {
	project, id, operation string
	args                   any
	scope                  *observation
	changes                []layerEdit
	perform                func(context.Context, *writeAttempt) (bridge.Result, error)
}

// A rehearsal can save and open a file before any layer edit is sent.
// Journal these boundaries separately from the final mutation.
type writeAttempt struct {
	host Backend
	rec  *record
	dir  string
	data map[string]any
}

func (a *writeAttempt) enter(stage string) error {
	a.data["stage"] = stage
	if a.rec == nil {
		return nil
	}
	a.rec.Data = map[string]any{}
	for _, key := range []string{"stage", "sourceProject", "compId", "copyPath", "copyProject"} {
		if v, ok := a.data[key]; ok {
			a.rec.Data[key] = v
		}
	}
	if err := a.rec.save(a.dir); err != nil {
		return fmt.Errorf("could not record %s stage, step not sent: %w", stage, err)
	}
	return nil
}

func (a *writeAttempt) send(ctx context.Context, session, op string, args any) (bridge.Result, error) {
	if err := ctx.Err(); err != nil {
		return bridge.Result{}, err
	}
	if a.rec != nil {
		return a.host.Commit(ctx, session, op, args)
	}
	return a.host.Call(ctx, session, op, args)
}

func inspectionStage(stage any) bool {
	return stage == "destination" || stage == "verify" || stage == "preview"
}

func (w writeRequest) submit(ctx context.Context, host Backend, opts Options) (bridge.Result, error) {
	session, _, ok := strings.Cut(w.project, "/")
	if !ok || session == "" {
		return bridge.Result{}, errors.New("choose a project using ae_project first")
	}
	if err := ctx.Err(); err != nil {
		return bridge.Result{}, err
	}
	var rec *record
	if w.id != "" {
		payload, err := json.Marshal(w.args)
		if err != nil {
			return bridge.Result{}, err
		}
		digest := fmt.Sprintf("%x", sha256.Sum256(append([]byte(w.operation+"\n"), payload...)))
		candidate := &record{
			ID: w.id, Project: w.project, Operation: w.operation, Digest: digest, Status: "accepted",
		}
		if w.operation == "rehearse_v6" {
			candidate.Data = map[string]any{"stage": "destination"}
		}
		pending := make(map[int]bool)
		for _, c := range w.changes {
			if !pending[c.LayerID] {
				candidate.PendingLayers = append(candidate.PendingLayers, c.LayerID)
				pending[c.LayerID] = true
			}
		}
		entry, owner, err := lookup(opts.ReceiptDir, receiptRequest{RequestID: w.id}, candidate)
		if err != nil {
			return bridge.Result{}, err
		}
		if owner == nil {
			return entry.result(), nil
		}
		defer owner.Close()
		rec = entry
	}
	d := map[string]any{}
	attempt := &writeAttempt{host: host, rec: rec, dir: opts.ReceiptDir, data: d}
	run := func() error {
		if q, scripted := w.args.(scriptRequest); scripted {
			path, err := saveScript(opts.ScriptDir, q.Source, w.id)
			if err != nil {
				return fmt.Errorf("source could not be saved, script not sent: %w", err)
			}
			d["scriptPath"] = path
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if rec != nil {
			rec.Status = "running"
			if err := rec.save(opts.ReceiptDir); err != nil {
				return fmt.Errorf("write not sent: %w", err)
			}
		}
		var out bridge.Result
		var err error
		if w.perform != nil {
			out, err = w.perform(ctx, attempt)
		} else {
			out, err = attempt.send(ctx, session, w.operation, w.args)
		}
		if err != nil {
			return err
		}
		for key, v := range out.Data {
			d[key] = v
		}
		switch d["status"] {
		case "succeeded", "partial", "failed":
			return nil
		default:
			d["status"], d["sideEffects"], d["message"] = "unknown", "unknown", "missing write confirmation from the AE plugin"
			return nil
		}
	}
	if err := run(); err != nil {
		d["status"], d["message"] = "failed", err.Error()
		var uncertain bridge.UncertainError
		if errors.As(err, &uncertain) && !inspectionStage(d["stage"]) {
			d["status"], d["sideEffects"] = "unknown", "unknown"
		} else if errors.Is(err, context.Canceled) {
			d["cancelled"] = true
		}
	}
	if w.scope != nil {
		finishObservation(d, w.project, w.scope)
	}
	if w.operation == "edit_v6" || w.operation == "rehearse_v6" {
		reportTargets(d, w.changes)
	}
	if rec == nil {
		d["durable"] = false
		d["hint"] = "No durable result or duplicate protection. Inspect AE before retrying. Use --receipt-dir and requestId for future writes."
		return bridge.Result{Data: d}, nil
	}
	rec.Status = d["status"].(string)
	delete(d, "status")
	rec.PendingLayers = nil
	rec.Data = d
	if err := rec.save(opts.ReceiptDir); err != nil {
		// The pending entry still blocks replay even if the final result could not be stored.
		out := rec.result()
		out.Data["durable"] = false
		out.Data["hint"] = "Could not save the final result. Save this reply, inspect AE and do not repeat the write: " + err.Error()
		return out, nil
	}
	return rec.result(), nil
}

func reportTargets(d map[string]any, changes []layerEdit) {
	progress, _ := d["progress"].(map[string]any)
	delete(d, "progress")
	completed, _ := progress["completed"].(float64)
	current, indexed := progress["index"].(float64)
	indexed = indexed && current >= 0 && current < float64(len(changes)) && current == float64(int(current))
	groups := map[string][]int{"applied": {}, "failed": {}, "notExecuted": {}, "unknown": {}}
	// Progress is indexed by operation, but the public groups identify layers.
	// On duplicate preflight rejection, report the failing ID exactly once.
	seen := make(map[int]bool)
	for i, c := range changes {
		if seen[c.LayerID] {
			continue
		}
		seen[c.LayerID] = true
		group := "notExecuted"
		switch {
		case d["status"] == "unknown" && (d["stage"] == "copy" || d["stage"] == "open"):
			// The file operation may have run, but no layer edit could have.
			group = "notExecuted"
		case d["status"] == "unknown":
			group = "unknown"
		case d["status"] == "succeeded" || i < int(completed):
			group = "applied"
		case indexed && c.LayerID == changes[int(current)].LayerID:
			group = "failed"
			if progress["writing"] == true {
				group = "unknown"
			}
		}
		groups[group] = append(groups[group], c.LayerID)
	}
	d["targets"] = groups
}
