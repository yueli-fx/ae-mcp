package server

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/yueli-fx/ae-mcp/internal/bridge"
)

type receiptRequest struct {
	RequestID   string `json:"requestId" jsonschema:"The requestId used for ae_execute_script, ae_edit_layers or ae_rehearse_edit."`
	Acknowledge bool   `json:"acknowledge,omitempty" jsonschema:"Discard a finished result after saving it. Retain the ID and status to prevent replay."`
}

var validID = regexp.MustCompile("^[0-9a-f]{32}$")

func validateReceipt(dir, id string) error {
	if dir == "" || !validID.MatchString(id) {
		return errors.New("durable writes require --receipt-dir and 32 lowercase hex characters in requestId")
	}
	return os.MkdirAll(dir, 0700)
}

func publishReceipt(dir, id string, data *record) error {
	f, err := os.CreateTemp(dir, ".reply-*")
	if err != nil {
		return err
	}
	if err = errors.Join(json.NewEncoder(f).Encode(data), f.Sync(), f.Close()); err == nil {
		err = os.Rename(f.Name(), filepath.Join(dir, id+".json"))
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

// The terminal record is the deduplication boundary, including after acknowledgement.
// Never replay a pending request. AE is outside the filesystem transaction.
type record struct {
	ID            string         `json:"requestId"`
	Project       string         `json:"project"`
	Operation     string         `json:"operation"`
	Digest        string         `json:"digest"`
	Status        string         `json:"status"`
	Updated       time.Time      `json:"updatedAt"`
	PendingLayers []int          `json:"pendingLayers,omitempty"`
	Acknowledged  bool           `json:"acknowledged,omitempty"`
	Data          map[string]any `json:"data,omitempty"`
}

func (r *record) pending() bool { return r.Status == "accepted" || r.Status == "running" }

func (r *record) result() bridge.Result {
	// Consumers use available to decide whether the result can be decoded.
	// Failure diagnostics remain queryable independently of this flag.
	available := r.Status == "succeeded" && r.Data != nil && !r.Acknowledged
	if r.Operation == "script_v6" {
		_, hasResult := r.Data["result"].(string)
		available = available && hasResult
	}
	d := map[string]any{"requestId": r.ID, "project": r.Project, "operation": r.Operation, "status": r.Status, "durable": true,
		"available": available, "acknowledged": r.Acknowledged, "updatedAt": r.Updated, "deduplication": "while the record is retained in this directory"}
	for k, v := range r.Data {
		d[k] = v
	}
	if r.Status == "unknown" {
		d["hint"] = "Inspect AE before deciding what to do. Never automatically replay this write."
	}
	if r.pending() {
		d["hint"] = "Query ae_script_receipt for completion. Do not resubmit with a new ID."
	}
	return bridge.Result{Data: d}
}

// A short directory lock serializes file replacement with readers (including
// Windows readers). A separate request lock lives only as long as its owner.
// Neither lock requires deleting stale files after a process crash.
func acquire(path string, wait bool) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		ok, err := tryLock(f)
		if ok {
			return f, nil
		}
		if err != nil || !wait {
			f.Close()
			return nil, err
		}
		if time.Now().After(deadline) {
			f.Close()
			return nil, errors.New("receipt directory is busy. Query the original request ID before trying another write")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (r *record) save(dir string) error {
	index, err := acquire(filepath.Join(dir, ".index.lock"), true)
	if err != nil {
		return err
	}
	defer index.Close()
	r.Updated = time.Now().UTC()
	return publishReceipt(dir, r.ID, r)
}

// Only a caller creating a brand new durable record gets a dispatch lease.
// Queries and duplicate calls can read running status without waiting for AE.
func lookup(dir string, q receiptRequest, create *record) (*record, *os.File, error) {
	if err := validateReceipt(dir, q.RequestID); err != nil {
		return nil, nil, err
	}
	index, err := acquire(filepath.Join(dir, ".index.lock"), true)
	if err != nil {
		return nil, nil, err
	}
	defer index.Close()
	raw, err := os.ReadFile(filepath.Join(dir, q.RequestID+".json"))
	fresh := errors.Is(err, os.ErrNotExist)
	var r record
	if fresh {
		if create == nil {
			return nil, nil, nil
		}
		r = *create
	} else {
		if err != nil {
			return nil, nil, err
		}
		if json.Unmarshal(raw, &r) != nil || r.ID != q.RequestID || r.Digest == "" || r.Status == "" {
			return nil, nil, errors.New("unrecognized receipt. Inspect the project and retain the original record")
		}
		if create != nil && r.Digest != create.Digest {
			return nil, nil, errors.New("requestId conflict: different operation, project or arguments. Nothing was sent")
		}
	}
	if r.pending() {
		owner, err := acquire(filepath.Join(dir, r.ID+".lock"), false)
		if err != nil {
			return nil, nil, err
		}
		if owner == nil {
			if q.Acknowledge || fresh {
				return nil, nil, errors.New("write in progress. Query this requestId later")
			}
			return &r, nil, nil
		}
		if fresh {
			r.Updated = time.Now().UTC()
			if err := publishReceipt(dir, r.ID, &r); err != nil {
				owner.Close()
				return nil, nil, err
			}
			return &r, owner, nil
		}
		// No process owns an unfinished record. The host might still be executing it.
		defer owner.Close()
		r.Status = "unknown"
		if len(r.PendingLayers) > 0 {
			if r.Data == nil {
				r.Data = map[string]any{}
			}
			stage := r.Data["stage"]
			groups := map[string][]int{"applied": {}, "failed": {}, "notExecuted": {}, "unknown": {}}
			if r.Operation == "rehearse_v6" && (inspectionStage(stage) || stage == "copy" || stage == "open") {
				groups["notExecuted"] = r.PendingLayers
				if inspectionStage(stage) {
					r.Status = "failed"
					r.Data["message"] = "Rehearsal interrupted during inspection. No layer edits were dispatched."
				}
			} else {
				groups["unknown"] = r.PendingLayers
			}
			r.Data["targets"] = groups
			r.PendingLayers = nil
		}
		r.Updated = time.Now().UTC()
		if err := publishReceipt(dir, r.ID, &r); err != nil {
			return nil, nil, err
		}
	}
	if q.Acknowledge && !r.Acknowledged {
		r.Acknowledged = true
		r.Data = nil
		r.Updated = time.Now().UTC()
		if err := publishReceipt(dir, r.ID, &r); err != nil {
			return nil, nil, err
		}
	}
	return &r, nil, nil
}

func receipt(dir string, q receiptRequest) (bridge.Result, error) {
	r, _, err := lookup(dir, q, nil)
	if err != nil {
		return bridge.Result{}, err
	}
	if r == nil {
		return bridge.Result{Data: map[string]any{"requestId": q.RequestID, "available": false, "status": "unknown", "hint": "No record here. Check the directory and AE. Do not automatically retry."}}, nil
	}
	return r.result(), nil
}
