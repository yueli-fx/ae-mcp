package server

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/yueli-fx/ae-mcp/internal/bridge"
)

type rehearsalHost struct {
	testBackend
	sessions []bridge.Session
}

func (h rehearsalHost) Sessions() ([]bridge.Session, error) { return h.sessions, nil }

// Simulate changes between individual AE main-thread requests. Any call
// to an ordinary edit or arbitrary script is a test failure.
func TestRehearsalBoundary(t *testing.T) {
	type data = map[string]any
	for _, tc := range []struct{ fault, last string }{
		{"one PID", ""}, {"version mismatch", ""}, {"not blank", "project"}, {"dirty", "project"},
		{"wrong source", "rehearse_save_v6"}, {"missing file", "rehearse_save_v6"},
		{"opened elsewhere", "rehearse_open_v6"}, {"wrong project", "rehearse_open_v6"},
		{"wrong layer", "context"}, {"usage changed", "context"}, {"stale preview", "preview"},
		{"cancel between frames", "preview"}, {"interrupted", "rehearse_apply_v6"}, {"ok", "rehearse_apply_v6"},
		{"timeout project", "project"}, {"timeout rehearse_save_v6", "rehearse_save_v6"},
		{"timeout rehearse_open_v6", "rehearse_open_v6"}, {"timeout context", "context"}, {"timeout preview", "preview"},
	} {
		t.Run(tc.fault, func(t *testing.T) {
			dir := t.TempDir()
			host := rehearsalHost{sessions: []bridge.Session{{ID: "source", PID: 1, Version: "25.1"}, {ID: "dest", PID: 2, Version: "25.1"}}}
			if tc.fault == "one PID" {
				host.sessions[1].PID = 1
			}
			if tc.fault == "version mismatch" {
				host.sessions[1].Version = "24"
			}
			var last, path string
			calls := 0
			host.testBackend = func(ctx context.Context, session, op string, args any) (bridge.Result, error) {
				last = op
				calls++
				if tc.fault == "timeout "+op {
					return bridge.Result{}, bridge.UncertainError{Err: context.DeadlineExceeded}
				}
				raw, err := json.Marshal(args)
				if err != nil {
					t.Fatal(err)
				}
				var q data
				if err := json.Unmarshal(raw, &q); err != nil {
					t.Fatal(err)
				}
				if (session == "source") != (op == "rehearse_save_v6") || session != "source" && session != "dest" {
					t.Fatalf("unexpected request %s to %s", op, session)
				}
				comp := data{"id": 3.0, "time": 0.5, "usage": data{"count": 2.0}}
				layer := data{"id": 5.0, "name": "same"}
				view := data{"comp": comp, "layers": []any{layer}, "renderStamp": "source-stamp"}
				var out data
				switch op {
				case "project":
					out = data{"project": "dest/1", "path": "", "itemCount": 0.0, "modified": tc.fault == "dirty"}
					if tc.fault == "not blank" {
						out["itemCount"] = 1.0
					}
				case "rehearse_save_v6":
					path = q["path"].(string)
					if q["project"] != "source/1" || q["ifRenderStamp"] != "source-stamp" || filepath.Dir(path) != filepath.Join(dir, "Rehearsals") {
						t.Fatal(q)
					}
					if tc.fault != "missing file" {
						if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
							t.Fatal(err)
						}
					}
					out = data{"status": "saved", "project": "source/1", "identity": view}
					if tc.fault == "wrong source" {
						out["project"] = "source/2"
					}
				case "rehearse_open_v6":
					if q["project"] != "dest/1" || q["path"] != path {
						t.Fatal(q)
					}
					out = data{"project": "dest/2", "path": path, "modified": false}
					if tc.fault == "opened elsewhere" {
						out["path"] = dir
					}
					if tc.fault == "wrong project" {
						out["project"] = "source/1"
					}
				case "context":
					if q["project"] != "dest/2" || q["includeUsage"] != true {
						t.Fatal(q)
					}
					view["renderStamp"] = "dest-stamp"
					if tc.fault == "wrong layer" {
						layer["id"] = 7.0
					}
					if tc.fault == "usage changed" {
						delete(comp, "usage")
					}
					out = view
				case "preview":
					if q["project"] != "dest/2" || q["time"] != 0.5 {
						t.Fatal(q)
					}
					return sampleBackend(func(at float64, _ *image.NRGBA, r data) error {
						r["renderStamp"] = "dest-stamp"
						if tc.fault == "stale preview" {
							r["renderStamp"] = "later"
						}
						return nil
					})(ctx, session, op, args)
				case "rehearse_apply_v6":
					if q["project"] != "dest/2" || q["ifRenderStamp"] != "dest-stamp" || q["path"] != path || q["playhead"] != 0.5 {
						t.Fatal(q)
					}
					if tc.fault == "interrupted" {
						return bridge.Result{}, bridge.UncertainError{Err: errors.New("response lost")}
					}
					out = data{"status": "succeeded"}
				default:
					t.Fatalf("unexpected operation %s", op)
				}
				return bridge.Result{Data: out}, nil
			}
			opts := Options{Edit: true, ProjectDir: dir, ReceiptDir: t.TempDir()}
			if tc.fault == "cancel between frames" {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				ctx = context.WithValue(ctx, progressKey{}, progressSink(func(_ context.Context, n, total float64, _ string) error {
					if n == total-2 {
						cancel()
					}
					return nil
				}))
				name := "new"
				q := rehearsalRequest{target: target{Project: "source/1", CompID: 3}, BlankProject: "dest/1", IfRenderStamp: "source-stamp", Times: []float64{.5, 1}, Changes: []layerEdit{{LayerID: 5, Name: &name}}, RequestID: strings.Repeat("b", 32)}
				w := writeRequest{project: q.Project, id: q.RequestID, operation: "rehearse_v6", args: q, changes: q.Changes}
				frames := &frameMemory{}
				w.perform = func(ctx context.Context, a *writeAttempt) (bridge.Result, error) {
					return q.rehearse(ctx, a, frames, "source", "dest", dir)
				}
				if _, err := w.submit(ctx, host, opts); err != nil {
					t.Fatal(err)
				}
				rec, err := receipt(opts.ReceiptDir, receiptRequest{RequestID: q.RequestID})
				if err != nil || last != "preview" || rec.Data["stage"] != "preview" || rec.Data["status"] != "failed" || rec.Data["cancelled"] != true || rec.Data["referenceId"] != nil || len(frames.groups) != 0 {
					t.Fatal(last, rec.Data, err)
				}
				if len(rec.Data["targets"].(data)["notExecuted"].([]any)) != 1 {
					t.Fatal(rec.Data)
				}
				return
			}
			client := connectTestClient(t, host, opts)
			q := data{"project": "source/1", "blankProject": "dest/1", "compId": 3, "ifRenderStamp": "source-stamp",
				"changes": []data{{"layerId": 5, "name": "new"}}, "requestId": strings.Repeat("a", 32)}
			call := func() data {
				t.Helper()
				r, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: "ae_rehearse_edit", Arguments: q})
				if err != nil || r.IsError != (tc.fault != "ok") || last != tc.last {
					t.Fatalf("last %q, result %v, error %v", last, r, err)
				}
				return r.StructuredContent.(data)
			}
			result := call()
			if strings.HasPrefix(tc.fault, "timeout ") {
				expected := "failed"
				if last == "rehearse_save_v6" || last == "rehearse_open_v6" {
					expected = "unknown"
				}
				groups := result["targets"].(data)
				if result["status"] != expected || len(groups["notExecuted"].([]any)) != 1 || len(groups["unknown"].([]any)) != 0 {
					t.Fatal("layer edit was never dispatched", result)
				}
			}
			if tc.fault == "interrupted" && (result["status"] != "unknown" || result["copyProject"] != "dest/2" || result["available"] != false) {
				t.Fatal(result)
			}
			if tc.fault == "ok" && (result["status"] != "succeeded" || result["referenceId"] == nil || result["available"] != true) {
				t.Fatal(result)
			}
			n := calls
			if again := call(); calls != n || again["status"] != result["status"] {
				t.Fatal("duplicate dispatched", again)
			}
		})
	}
}

func TestInterruptedRehearsalKeepsLastStage(t *testing.T) {
	for _, stage := range []string{"destination", "copy", "open", "verify", "preview", "edit"} {
		t.Run(stage, func(t *testing.T) {
			dir := t.TempDir()
			q := receiptRequest{RequestID: strings.Repeat("b", 32)}
			r, owner, err := lookup(dir, q, &record{ID: q.RequestID, Project: "source/1", Operation: "rehearse_v6", Digest: "digest", Status: "accepted", PendingLayers: []int{7}})
			if err != nil {
				t.Fatal(err)
			}
			r.Status = "running"
			a := &writeAttempt{rec: r, dir: dir, data: map[string]any{"copyPath": "copy.aep"}}
			if err := a.enter(stage); err != nil {
				owner.Close()
				t.Fatal(err)
			}
			owner.Close()
			out, err := receipt(dir, q)
			if err != nil || out.Data["stage"] != stage || out.Data["copyPath"] != "copy.aep" {
				t.Fatal(out, err)
			}
			group := "notExecuted"
			if stage == "edit" {
				group = "unknown"
			}
			if len(out.Data["targets"].(map[string][]int)[group]) != 1 {
				t.Fatal(out.Data)
			}
		})
	}
}

func TestRehearsalRejectsInvalidInputBeforeDispatch(t *testing.T) {
	type data = map[string]any
	c := connectTestClient(t, nil, Options{Edit: true, ProjectDir: t.TempDir()})
	for key, value := range (data{"blankProject": "source/2", "source": "alert(1)", "times": []int{1, 0}, "maxEdge": 42, "ifRenderStamp": "", "changes": []data{}}) {
		q := data{"project": "source/1", "blankProject": "dest/1", "compId": 3, "ifRenderStamp": "stamp", "changes": []data{{"layerId": 5, "name": "x"}}}
		q[key] = value
		r, err := c.CallTool(t.Context(), &mcp.CallToolParams{Name: "ae_rehearse_edit", Arguments: q})
		if err == nil && !r.IsError {
			t.Errorf("accepted %s", key)
		}
	}
}
