package server

import (
	"context"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/yueli-fx/ae-mcp/internal/bridge"
)

func TestRevisionTracksWholeProjectAcrossPages(t *testing.T) {
	type row = map[string]any
	var history projectHistory
	comp := 9
	items := []any{row{"id": 1.0, "type": "folder"}, row{"id": 9.0, "type": "comp", "time": 1.0, "layerCount": 2.0}}
	layers := []any{row{"id": 42.0, "text": "晚风", "locked": true}, row{"id": 3.0}}
	stamp := "one"
	host := testBackend(func(_ context.Context, session, op string, v any) (bridge.Result, error) {
		q := v.(projectRequest)
		if session != "ae" || op != "project_changes_v6" || q.WatchCompID == nil || *q.WatchCompID != comp {
			t.Fatalf("lost tracking scope: %v", v)
		}
		return bridge.Result{Data: row{"project": "ae/1", "renderStamp": stamp, "itemCount": float64(len(items)), "items": items, "watchedLayers": layers}}, nil
	})
	query := func(q projectRequest) row {
		t.Helper()
		q.Session = "ae"
		r, err := history.query(t.Context(), host, q)
		if err != nil {
			t.Fatal(err)
		}
		return r.Data
	}

	base := query(projectRequest{WatchCompID: &comp, Limit: 1})
	if len(base["items"].([]any)) != 1 || base["watchedLayers"] != nil {
		t.Fatal(base)
	}
	stamp = "two"
	items = []any{row{"id": 9.0, "type": "comp", "time": 2.0, "layerCount": 2.0}, row{"id": 10.0, "type": "footage"}}
	layers = []any{row{"id": 42.0, "text": "月灵", "visible": true}, row{"id": 6.0}}
	d := query(projectRequest{SinceRevision: base["revision"].(string)})
	want := row{
		"items":              objectDelta{[]int{10}, []int{1}, []changedObject{}},
		"layers":             objectDelta{[]int{6}, []int{3}, []changedObject{{42, []string{"locked", "text", "visible"}}}},
		"renderStampChanged": true,
	}
	if d["items"] != nil || !reflect.DeepEqual(d["changes"], want) || d["revision"] == base["revision"] {
		t.Fatal(d)
	}
	// Renaming and scrubbing have different semantics. Track the former only.
	items = []any{row{"id": 9.0, "type": "comp", "time": 3.0, "layerCount": 2.0, "name": "renamed"}, items[1]}
	rename := query(projectRequest{SinceRevision: d["revision"].(string)})
	if !reflect.DeepEqual(rename["changes"].(row)["items"].(objectDelta).Changed, []changedObject{{9, []string{"name"}}}) {
		t.Fatal(rename)
	}
	items, layers = []any{}, nil
	deleted := query(projectRequest{SinceRevision: d["revision"].(string)})
	if deleted["coverage"].(row)["compPresent"] != false ||
		!reflect.DeepEqual(deleted["changes"].(row)["layers"].(objectDelta).Removed, []int{6, 42}) {
		t.Fatal(deleted)
	}
}

func TestRevisionRequiresSameScopeAndCompleteInspection(t *testing.T) {
	type row = map[string]any
	var h projectHistory
	h.remember(&projectRevision{id: "original", project: "ae/1", session: "ae", watch: 9})
	h.remember(&projectRevision{id: "other-project", project: "ae/2", session: "ae"})
	other := 10
	for _, q := range []projectRequest{
		{Session: "elsewhere", SinceRevision: "original"},
		{Session: "ae", SinceRevision: "original", WatchCompID: &other},
		{Session: "ae", SinceRevision: "original", Offset: new(int)},
		{Session: "ae", SinceRevision: "original", Limit: 1},
		{Session: "ae", WatchCompID: new(int)},
	} {
		if _, err := h.query(t.Context(), nil, q); err == nil {
			t.Fatal(q)
		}
	}
	for _, tc := range []struct {
		since string
		count float64
		items []any
	}{
		{"other-project", 0, []any{}},
		{"original", 1, []any{}},
		{"original", 2, []any{row{"id": 9.0}, row{"id": 9.0}}},
		{"original", 1, []any{row{"id": 9.0, "type": "comp", "layerCount": 2.0}}},
	} {
		host := testBackend(func(context.Context, string, string, any) (bridge.Result, error) {
			return bridge.Result{Data: row{"project": "ae/1", "renderStamp": "two", "itemCount": tc.count, "items": tc.items}}, nil
		})
		if _, err := h.query(t.Context(), host, projectRequest{Session: "ae", SinceRevision: tc.since}); err == nil {
			t.Fatal(tc)
		}
	}
	if len(h.entries) != 2 {
		t.Fatal("failed inspections consumed history")
	}
	h.entries[0].expires = time.Now().Add(-time.Second)
	if _, err := h.find("original", "ae"); err == nil {
		t.Fatal("accepted expired revision")
	}
	for i := range maxProjectRevisions {
		h.remember(&projectRevision{id: strconv.Itoa(i), session: "ae"})
	}
	if _, err := h.find("other-project", "ae"); err == nil || len(h.entries) != maxProjectRevisions {
		t.Fatal("history exceeded capacity")
	}
}
