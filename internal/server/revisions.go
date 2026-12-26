package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"sync"
	"time"

	"github.com/yueli-fx/ae-mcp/internal/bridge"
)

const maxProjectRevisions = 16
const revisionTTL = 15 * time.Minute

// Only explicit tracking requests retain state. Keep each baseline immutable
// so that several clients can compare against the same earlier inspection.
type projectRevision struct {
	id, session, project, stamp string
	expires                     time.Time
	watch                       int
	items, layers               objectIndex
}

type objectIndex map[int]map[string]any
type projectHistory struct {
	mu      sync.Mutex
	entries []*projectRevision
}

func (h *projectHistory) find(id, session string) (*projectRevision, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, r := range h.entries {
		if r.id == id && r.session == session && time.Now().Before(r.expires) {
			return r, nil
		}
	}
	return nil, errors.New("revision expired, evicted or from another session. Read ae_project with trackChanges or watchCompId again")
}

func (h *projectHistory) remember(r *projectRevision) {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now()
	r.expires = now.Add(revisionTTL)
	for len(h.entries) > 0 && (len(h.entries) >= maxProjectRevisions || !h.entries[0].expires.After(now)) {
		h.entries[0] = nil
		h.entries = h.entries[1:]
	}
	h.entries = append(h.entries, r)
}

func indexObjects(rows []any) (objectIndex, error) {
	index := make(objectIndex, len(rows))
	for _, v := range rows {
		row, _ := v.(map[string]any)
		id, _ := row["id"].(float64)
		if id < 1 || id != float64(int(id)) || index[int(id)] != nil {
			return nil, errors.New("invalid or duplicate AE object ID. Refresh ae_project")
		}
		index[int(id)] = row
	}
	return index, nil
}

type changedObject struct {
	ID     int      `json:"id"`
	Fields []string `json:"fields"`
}
type objectDelta struct {
	Added   []int           `json:"added"`
	Removed []int           `json:"removed"`
	Changed []changedObject `json:"changed"`
}

func diffObjects(a, b objectIndex) objectDelta {
	delta := objectDelta{[]int{}, []int{}, []changedObject{}}
	for id, before := range a {
		after, ok := b[id]
		if !ok {
			delta.Removed = append(delta.Removed, id)
			continue
		}
		var fields []string
		for k, v := range before {
			// Ignore composition playhead movement.
			if k == "time" {
				continue
			}
			if value, ok := after[k]; !ok || !reflect.DeepEqual(v, value) {
				fields = append(fields, k)
			}
		}
		for k := range after {
			if _, ok := before[k]; !ok && k != "time" {
				fields = append(fields, k)
			}
		}
		if len(fields) > 0 {
			sort.Strings(fields)
			delta.Changed = append(delta.Changed, changedObject{id, fields})
		}
	}
	for id := range b {
		if a[id] == nil {
			delta.Added = append(delta.Added, id)
		}
	}
	sort.Ints(delta.Added)
	sort.Ints(delta.Removed)
	sort.Slice(delta.Changed, func(i, j int) bool { return delta.Changed[i].ID < delta.Changed[j].ID })
	return delta
}

func (h *projectHistory) query(ctx context.Context, host Backend, q projectRequest) (bridge.Result, error) {
	var previous *projectRevision
	var err error
	watch := 0
	if q.WatchCompID != nil {
		watch = *q.WatchCompID
		if watch < 1 {
			return bridge.Result{}, errors.New("choose a positive watchCompId from ae_project")
		}
	}
	if q.SinceRevision != "" {
		if q.Offset != nil || q.Limit != 0 {
			return bridge.Result{}, errors.New("sinceRevision returns a delta, omit offset and limit")
		}
		previous, err = h.find(q.SinceRevision, q.Session)
		if err != nil {
			return bridge.Result{}, err
		}
		if watch != 0 && watch != previous.watch {
			return bridge.Result{}, errors.New("start a new revision to change watchCompId")
		}
		watch = previous.watch
		if watch != 0 {
			q.WatchCompID = &watch
		}
	}
	offset := 0
	if q.Offset != nil {
		offset = *q.Offset
	}
	if q.Limit == 0 {
		q.Limit = 50
	}
	if offset < 0 || q.Limit < 1 || q.Limit > 200 {
		return bridge.Result{}, errors.New("use nonnegative offset and limit 1–200")
	}
	out, err := host.Call(ctx, q.Session, "project_changes_v6", q)
	if err != nil {
		return bridge.Result{}, err
	}
	d := out.Data
	project, _ := d["project"].(string)
	stamp, _ := d["renderStamp"].(string)
	rows, ok := d["items"].([]any)
	if project == "" || stamp == "" || !ok || d["itemCount"] != float64(len(rows)) || len(rows) > 2000 {
		return bridge.Result{}, errors.New("incomplete project inspection. Read ae_project again without tracking")
	}
	if previous != nil && previous.project != project {
		return bridge.Result{}, errors.New("AE project changed. Start a new revision with ae_project")
	}
	items, err := indexObjects(rows)
	if err != nil {
		return bridge.Result{}, err
	}
	r := &projectRevision{project: project, stamp: stamp, session: q.Session, watch: watch, items: items}
	scope := map[string]any{"items": "all item summaries except playhead time", "outsideScope": "unknown"}
	if r.watch > 0 {
		comp, exists := items[r.watch]
		if (!exists && previous == nil) || (exists && comp["type"] != "comp") {
			return bridge.Result{}, fmt.Errorf("watchCompId %d is not a composition in this project", r.watch)
		}
		layers, ok := d["watchedLayers"].([]any)
		if (!exists && len(layers) != 0) || (exists && (!ok || comp["layerCount"] != float64(len(layers)) || len(layers) > 200)) {
			return bridge.Result{}, errors.New("incomplete watched layer list. Start a new inspection")
		}
		r.layers, err = indexObjects(layers)
		if err != nil {
			return bridge.Result{}, err
		}
		scope["compId"], scope["compPresent"], scope["sampleTime"] = r.watch, exists, 0
		scope["layers"] = "Layer summaries at 0s. Use ae_context.observe for exact keys, expressions and effects."
	}
	delete(d, "watchedLayers")
	if previous == nil {
		offset = min(offset, len(rows))
		d["items"] = rows[offset:min(len(rows), offset+q.Limit)]
	} else {
		delete(d, "items")
		changes := map[string]any{"items": diffObjects(previous.items, r.items), "renderStampChanged": previous.stamp != stamp}
		if r.watch > 0 {
			changes["layers"] = diffObjects(previous.layers, r.layers)
		}
		d["changes"], d["sinceRevision"] = changes, previous.id
	}
	var token [16]byte
	rand.Read(token[:])
	r.id = hex.EncodeToString(token[:])
	h.remember(r)
	d["revision"], d["revisionExpiresAt"], d["coverage"] = r.id, r.expires.UTC(), scope
	return out, nil
}
