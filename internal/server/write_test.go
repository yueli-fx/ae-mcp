package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yueli-fx/ae-mcp/internal/bridge"
)

type testBackend func(context.Context, string, string, any) (bridge.Result, error)

func (f testBackend) Call(ctx context.Context, s, op string, args any) (bridge.Result, error) {
	return f(ctx, s, op, args)
}
func (testBackend) Sessions() ([]bridge.Session, error) { return nil, nil }

// The in-memory host receives a request immediately. Transport-level tests
// exercise cancellation during connection and while waiting for the reply.
func (f testBackend) Commit(ctx context.Context, s, op string, args any) (bridge.Result, error) {
	if err := ctx.Err(); err != nil {
		return bridge.Result{}, err
	}
	return f(context.WithoutCancel(ctx), s, op, args)
}

func TestReceiptAvailabilityMeansConfirmedResult(t *testing.T) {
	for _, status := range []string{"failed", "partial", "unknown", "running", "succeeded"} {
		rec := record{Operation: "script_v6", Status: status, Data: map[string]any{"message": "check AE"}}
		if rec.result().Data["available"] != false {
			t.Errorf("%s without result would be decoded as a script reply", status)
		}
		rec.Data["result"] = "{}"
		if rec.result().Data["available"] != (status == "succeeded") {
			t.Errorf("unexpected availability for %s", status)
		}
		rec.Acknowledged = true
		if rec.result().Data["available"] != false {
			t.Error("acknowledged reply advertised")
		}
	}
}

func TestDuplicateLayerCannotAppearInTwoGroups(t *testing.T) {
	changes := []layerEdit{{LayerID: 42}, {LayerID: 2}, {LayerID: 42}}
	data := map[string]any{"status": "failed", "progress": map[string]any{"index": 2.0}}
	reportTargets(data, changes)
	want := map[string][]int{"failed": {42}, "notExecuted": {2}, "applied": {}, "unknown": {}}
	if !reflect.DeepEqual(data["targets"], want) {
		t.Fatal(data)
	}
}

func TestWriteOwnershipAcrossClients(t *testing.T) {
	dir := t.TempDir()
	opts := Options{Edit: true, Scripts: true, ScriptDir: dir, ReceiptDir: dir}
	q := scriptRequest{Project: "instance/3", Source: "'saved'", RequestID: strings.Repeat("1", 32)}
	write := writeRequest{project: q.Project, id: q.RequestID, operation: "script_v6", args: q}
	var calls atomic.Int32
	entered, release := make(chan struct{}), make(chan struct{})
	h := testBackend(func(ctx context.Context, session, op string, args any) (bridge.Result, error) {
		if calls.Add(1) == 1 {
			close(entered)
			<-release
		}
		if ctx.Err() != nil {
			t.Error("client cancellation abandoned a dispatched durable write")
		}
		return bridge.Result{Data: map[string]any{"status": "succeeded", "result": "saved"}}, nil
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := write.submit(ctx, h, opts); done <- err }()
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("ended before dispatch: %v", err)
	}
	cancel()
	func() {
		defer close(release)
		data, err := os.ReadFile(filepath.Join(dir, q.RequestID+".json"))
		var r record
		if err != nil || json.Unmarshal(data, &r) != nil || r.Digest == "" || r.Project != q.Project || r.Status != "running" {
			t.Fatalf("missing durable pre-dispatch identity: %s %v", data, err)
		}
		dup, err := write.submit(t.Context(), h, opts)
		if err != nil || dup.Data["status"] != "running" {
			t.Fatalf("duplicate in flight: %v %v", dup.Data, err)
		}
		if _, err := receipt(dir, receiptRequest{RequestID: q.RequestID, Acknowledge: true}); err == nil {
			t.Fatal("acknowledged an active operation")
		}
	}()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	out, err := write.submit(t.Context(), h, opts)
	if err != nil || out.Data["result"] != "saved" {
		t.Fatalf("missing original result: %v %v", out.Data, err)
	}
	if _, err := receipt(dir, receiptRequest{RequestID: q.RequestID, Acknowledge: true}); err != nil {
		t.Fatal(err)
	}
	out, err = write.submit(t.Context(), h, opts)
	if err != nil || out.Data["acknowledged"] != true || out.Data["available"] != false || out.Data["status"] != "succeeded" || out.Data["result"] != nil {
		t.Fatalf("bad tombstone: %v %v", out.Data, err)
	}
	q.Source = "'different'"
	write.args = q
	if _, err := write.submit(t.Context(), h, opts); err == nil {
		t.Fatal("accepted different content with a reused ID")
	}
	if calls.Load() != 1 {
		t.Fatalf("AE invoked %d times", calls.Load())
	}
}

func TestOrphanReceiptNeverReplays(t *testing.T) {
	for _, status := range []string{"accepted", "running"} {
		t.Run(status, func(t *testing.T) {
			dir := t.TempDir()
			q := receiptRequest{RequestID: strings.Repeat("a", 32)}
			r, owner, err := lookup(dir, q, &record{ID: q.RequestID, Digest: "digest", Status: "accepted", Project: "test/1", PendingLayers: []int{11, 12}})
			if err != nil {
				t.Fatal(err)
			}
			r.Status = status
			if err := r.save(dir); err != nil {
				t.Fatal(err)
			}
			owner.Close() // process exited without publishing the reply
			recovered, lease, err := lookup(dir, q, r)
			if err != nil || lease != nil || recovered.Status != "unknown" {
				t.Fatalf("unexpected recovery: %+v %v", recovered, err)
			}
			targets := recovered.Data["targets"].(map[string][]int)
			if !reflect.DeepEqual(targets["unknown"], []int{11, 12}) {
				t.Fatal(targets)
			}
			result, err := receipt(dir, q)
			if err != nil || result.Data["status"] != "unknown" || result.Data["hint"] == nil {
				t.Fatalf("missing recovery guidance: %v %v", result.Data, err)
			}
		})
	}
}

func TestTargetProgress(t *testing.T) {
	changes := []layerEdit{{LayerID: 1}, {LayerID: 2}, {LayerID: 3}}
	for _, tc := range []struct {
		status   string
		progress map[string]any
		want     map[string][]int
	}{
		{"failed", map[string]any{"index": 1.0}, map[string][]int{"failed": {2}, "applied": {}, "notExecuted": {1, 3}, "unknown": {}}},
		{"partial", map[string]any{"completed": 1.0, "index": 1.0, "writing": true}, map[string][]int{"failed": {}, "applied": {1}, "notExecuted": {3}, "unknown": {2}}},
		{"unknown", nil, map[string][]int{"failed": {}, "applied": {}, "notExecuted": {}, "unknown": {1, 2, 3}}},
	} {
		d := map[string]any{"status": tc.status, "progress": tc.progress}
		reportTargets(d, changes)
		if !reflect.DeepEqual(d["targets"], tc.want) {
			t.Fatalf("%s: %v", tc.status, d)
		}
	}
}

func TestObservationOnlyCertifiesCompletePairs(t *testing.T) {
	o := &observation{CompID: 3, LayerIDs: []int{9}, Properties: []string{"opacity.keys", "name", "sourceText", "position", "scale", "rotationX", "rotationY"}}
	snap := func(influence float64) map[string]any {
		rows := []any{}
		for _, p := range o.Properties {
			row := map[string]any{"layerId": 9.0, "property": p, "type": "number", "matchName": p, "value": 1.0}
			switch p {
			case "opacity.keys":
				delete(row, "value")
				row["keys"] = []any{map[string]any{"outEase": map[string]any{"speed": 0, "influence": influence}}}
			case "position":
				row["truncated"] = "too many keys"
			case "scale":
				row["skipped"] = "missing layer"
			case "rotationX":
				row["unsupported"] = "2D layer"
			case "rotationY":
				delete(row, "value")
			}
			rows = append(rows, row)
		}
		return map[string]any{"project": "test/1", "compId": 3.0, "time": 0.0, "rows": rows}
	}
	d := map[string]any{"before": snap(.2), "after": snap(.7), "status": "failed", "sideEffects": "unknown"}
	finishObservation(d, "test/1", o)
	if d["status"] != "partial" || d["outsideScope"] != "unknown" || !reflect.DeepEqual(d["unchanged"], []observedField{{9, "name"}, {9, "sourceText"}}) {
		t.Fatal(d)
	}
	changes := d["changes"].([]map[string]any)
	if len(changes) != 1 || changes[0]["property"] != "opacity.keys" {
		t.Fatal(changes)
	}
	after := snap(.2)
	after["project"] = "another/1"
	d = map[string]any{"before": snap(.2), "after": after}
	finishObservation(d, "test/1", o)
	if len(d["unchanged"].([]observedField)) != 0 {
		t.Fatal("certified a different project")
	}
}
