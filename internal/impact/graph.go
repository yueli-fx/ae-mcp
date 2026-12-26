// Package impact traces potential render consumers of one AE layer or comp.
// All graph keys are native IDs. Expression names are resolved only within a
// single snapshot, never used to address an edit.
package impact

import (
	"context"
	"errors"
	"fmt"
)

type Snapshot struct {
	Project, RenderStamp string
	Comps                []Composition
	Skipped              int
	Truncated            bool
}
type Composition struct {
	ID     int
	Name   string
	Layers []Layer
}
type Layer struct {
	ID, Parent, Source int
	Name               string
	Matte              bool
	Expressions        []Expression
}
type Expression struct {
	Path, Text string
	Enabled    bool
}

type Node struct {
	Comp  int `json:"compId"`
	Layer int `json:"layerId,omitempty"`
}
type Link struct {
	From      Node   `json:"from"`
	To        Node   `json:"to"`
	Kind      string `json:"kind"`
	Property  string `json:"property,omitempty"`
	Selector  string `json:"selector,omitempty"`
	Effect    any    `json:"effect,omitempty"` // effect and parameter selectors are literal names or one-based indices
	Parameter any    `json:"parameter,omitempty"`
}
type Finding struct {
	Node
	Property string `json:"property,omitempty"`
	Reason   string `json:"reason"`
}
type Consumer struct {
	ID   int    `json:"compId"`
	Name string `json:"name"`
	Via  []Link `json:"via,omitempty"` // one example route
}
type Report struct {
	Consumers   []Consumer `json:"compositions"`
	Links       []Link     `json:"links"`
	Inputs      []Link     `json:"inputs"`
	Issues      []Finding  `json:"issues"`
	IssueCount  int        `json:"issueCount"`
	Expressions int        `json:"enabledExpressions"`
	Disabled    int        `json:"disabledExpressions"`
	Limited     bool       `json:"limited"`
}
type graph struct {
	comps  map[int]Composition
	names  map[string][]int
	layers map[Node]Layer
	labels map[int]map[string][]int
	edges  map[Node][]Link
	seen   map[Link]bool
	report Report
}

func (g *graph) issue(at Node, path, reason string) {
	g.report.IssueCount++
	if len(g.report.Issues) < 64 {
		g.report.Issues = append(g.report.Issues, Finding{at, path, reason})
	} else {
		g.report.Limited = true
	}
}
func (g *graph) add(e Link) {
	if !g.seen[e] {
		g.seen[e] = true
		g.edges[e.From] = append(g.edges[e.From], e)
	}
}

// Analyze follows individual uses in source-to-consumer order. A layer can
// affect its own composition, but changing a comp does not change its sources.
func Analyze(ctx context.Context, s Snapshot, root Node) (Report, error) {
	g := graph{comps: map[int]Composition{}, names: map[string][]int{}, layers: map[Node]Layer{}, labels: map[int]map[string][]int{}, edges: map[Node][]Link{}, seen: map[Link]bool{}}
	g.report = Report{Links: []Link{}, Inputs: []Link{}, Issues: []Finding{}}
	var empty Report
	for _, c := range s.Comps {
		if c.ID <= 0 || g.comps[c.ID].ID != 0 || c.Layers == nil {
			return empty, errors.New("invalid composition in impact snapshot")
		}
		g.comps[c.ID] = c
		g.names[c.Name] = append(g.names[c.Name], c.ID)
		g.labels[c.ID] = map[string][]int{}
		for _, l := range c.Layers {
			n := Node{c.ID, l.ID}
			if l.ID <= 0 || g.layers[n].ID != 0 {
				return empty, errors.New("invalid layer in impact snapshot")
			}
			g.layers[n] = l
			g.labels[c.ID][l.Name] = append(g.labels[c.ID][l.Name], l.ID)
		}
	}
	if g.comps[root.Comp].ID == 0 || root.Layer != 0 && g.layers[root].ID == 0 {
		return empty, errors.New("impact target missing. Refresh AE composition and layer IDs")
	}
	for _, c := range s.Comps {
		for _, l := range c.Layers {
			n := Node{c.ID, l.ID}
			if l.Source != 0 {
				if g.comps[l.Source].ID == 0 {
					return empty, errors.New("source missing from impact snapshot")
				}
				g.add(Link{From: Node{Comp: l.Source}, To: n, Kind: "precomp"})
			}
			if l.Parent != 0 {
				p := Node{c.ID, l.Parent}
				if g.layers[p].ID == 0 {
					return empty, errors.New("parent missing from impact snapshot")
				}
				g.add(Link{From: p, To: n, Kind: "parent"})
			}
			if l.Matte {
				g.issue(n, "", "track matte source not identified")
			}
			for _, e := range l.Expressions {
				if err := ctx.Err(); err != nil {
					return empty, err
				}
				if !e.Enabled {
					g.report.Disabled++
					continue
				}
				g.report.Expressions++
				g.expression(n, e)
			}
		}
	}
	if s.Skipped > 0 {
		g.issue(root, "", fmt.Sprintf("%d unreadable property branches", s.Skipped))
	}
	if s.Truncated {
		g.issue(root, "", "expression scan reached its budget")
		g.report.Limited = true
	}
	g.trace(root, s.Comps)
	return g.report, nil
}
func (g *graph) trace(root Node, comps []Composition) {
	// A whole-comp query also starts at every layer in that comp. For a
	// layer query never fan out to unrelated siblings or shared-source users.
	queue := []Node{root}
	seen := map[Node]bool{root: true}
	paths := map[Node][]Link{}
	if root.Layer == 0 {
		for _, l := range g.comps[root.Comp].Layers {
			n := Node{root.Comp, l.ID}
			seen[n] = true
			queue = append(queue, n)
		}
	}
	appendLink := func(dst *[]Link, e Link) {
		if len(*dst) < 256 {
			*dst = append(*dst, e)
		} else {
			g.report.Limited = true
		}
	}
	for _, c := range comps {
		visit := func(n Node) {
			for _, e := range g.edges[n] {
				if e.To.Comp == root.Comp && (root.Layer == 0 || e.To == root) {
					appendLink(&g.report.Inputs, e)
				}
			}
		}
		visit(Node{Comp: c.ID})
		for _, l := range c.Layers {
			visit(Node{c.ID, l.ID})
		}
	}
	for i := 0; i < len(queue); i++ {
		n := queue[i]
		if n.Layer == 0 {
			via := paths[n]
			if len(via) > 16 {
				via = nil
				g.report.Limited = true
			}
			g.report.Consumers = append(g.report.Consumers, Consumer{n.Comp, g.comps[n.Comp].Name, via})
		}
		// Output of a reached layer can flow to all users of its containing comp.
		if whole := (Node{Comp: n.Comp}); n.Layer != 0 && !seen[whole] {
			seen[whole] = true
			queue = append(queue, whole)
			paths[whole] = paths[n]
		}
		for _, e := range g.edges[n] {
			appendLink(&g.report.Links, e)
			if seen[e.To] {
				continue
			}
			seen[e.To] = true
			queue = append(queue, e.To)
			if len(paths[n]) <= 16 {
				paths[e.To] = append(append([]Link(nil), paths[n]...), e)
			} else {
				paths[e.To] = paths[n]
			}
		}
	}
}
