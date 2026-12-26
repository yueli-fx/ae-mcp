// Package motion ranks visual evidence from contiguous AE preview frames.
// It does not decide whether an animation or an edit is artistically correct.
package motion

import (
	"context"
	"errors"
	"image"
	"math"
	"sort"
)

// Ranges include both endpoints. All frame numbers are composition-relative.
type Span struct {
	First int `json:"firstFrame"`
	Last  int `json:"lastFrame"`
}
type Run struct {
	Span
	Kind string `json:"kind"`
}
type Transition struct {
	From  int     `json:"from"`
	To    int     `json:"to"`
	Delta float64 `json:"meanDelta"`
}
type Seam struct {
	Transition
	InteriorP90      float64 `json:"interiorP90"`
	LargeJump        bool    `json:"largeJump"`
	RepeatedEndpoint bool    `json:"repeatedEndpoint"`
}
type Report struct {
	Runs       []Run        `json:"runs"`
	Excursions []int        `json:"singleFrameReturns"`
	Largest    []Transition `json:"largestTransitions"`
	Loop       *Seam        `json:"loop,omitempty"`
	Selected   []int        `json:"frameIndices"`
	Activity   []float64    `json:"-"`
}

func (r Report) Review() bool {
	return len(r.Runs) > 0 || len(r.Excursions) > 0 || r.Loop != nil && (r.Loop.LargeJump || r.Loop.RepeatedEndpoint)
}

// Measure mean per-pixel L-infinity distance in associated color and alpha,
// in 8-bit units. Ignore hidden color without losing pure alpha transitions.
func distance(a, b *image.NRGBA) float64 {
	var sum int64
	for y := 0; y < a.Rect.Dy(); y++ {
		x, z := a.Pix[y*a.Stride:], b.Pix[y*b.Stride:]
		for i := 0; i < a.Rect.Dx()*4; i += 4 {
			aa, ba := int(x[i+3]), int(z[i+3])
			if aa == 0 && ba == 0 {
				continue
			}
			d := abs(aa-ba) * 255
			for j := i; j < i+3; j++ {
				d = max(d, abs(aa*int(x[j])-ba*int(z[j])))
			}
			sum += int64(d)
		}
	}
	return float64(sum) / (255 * float64(a.Rect.Dx()*a.Rect.Dy()))
}
func abs(a int) int {
	if a < 0 {
		return -a
	}
	return a
}

// Exact classifications avoid calling dark imagery or a sparse title blank.
func flat(im *image.NRGBA) string {
	empty, black, white := true, true, true
	for y := 0; y < im.Rect.Dy(); y++ {
		p := im.Pix[y*im.Stride:]
		for i := 0; i < im.Rect.Dx()*4; i += 4 {
			empty = empty && p[i+3] == 0
			black = black && p[i+3] == 255 && p[i] == 0 && p[i+1] == 0 && p[i+2] == 0
			white = white && p[i+3] == 255 && p[i] == 255 && p[i+1] == 255 && p[i+2] == 255
			if !empty && !black && !white {
				return ""
			}
		}
	}
	if empty {
		return "transparent"
	}
	if black {
		return "black"
	}
	return "white"
}

// Analyze never treats two non-consecutive sample points as adjacent frames.
func Analyze(ctx context.Context, frames []*image.NRGBA, first, hold int, loop bool) (Report, error) {
	var r Report
	n := len(frames)
	if n < 3 || n > 96 || first < 0 || first > math.MaxInt32-n+1 || hold < 2 || hold > 96 {
		return r, errors.New("invalid motion review range or hold length")
	}
	r = Report{Activity: make([]float64, n), Runs: []Run{}, Excursions: []int{}, Largest: []Transition{}}
	start := 0
	kind := ""
	for i, im := range frames {
		if err := ctx.Err(); err != nil {
			return Report{}, err
		}
		if im == nil || im.Rect.Empty() || im.Rect != frames[0].Rect {
			return Report{}, errors.New("inconsistent motion preview dimensions")
		}
		if i > 0 {
			r.Activity[i] = distance(frames[i-1], im)
			if r.Activity[i] > 0 {
				r.Largest = append(r.Largest, Transition{first + i - 1, first + i, r.Activity[i]})
			}
		}
		if i == 0 || r.Activity[i] != 0 {
			if i > 0 {
				r.addRun(first+start, first+i-1, hold, kind)
			}
			start, kind = i, flat(im)
		}
		// A large excursion followed by a near return to the previous picture.
		// Require both steps and compare the outer frames to reject hard cuts.
		if i >= 2 {
			smaller := min(r.Activity[i-1], r.Activity[i])
			if smaller >= 0.25 && distance(frames[i-2], im) <= smaller*0.15 {
				r.Excursions = append(r.Excursions, first+i-1)
			}
		}
	}
	r.addRun(first+start, first+n-1, hold, kind)
	sort.SliceStable(r.Largest, func(i, j int) bool { return r.Largest[i].Delta > r.Largest[j].Delta })
	r.Largest = r.Largest[:min(3, len(r.Largest))]
	if loop {
		interior := append([]float64(nil), r.Activity[1:]...)
		sort.Float64s(interior)
		p90 := interior[(9*len(interior)-1)/10]
		edge := distance(frames[n-1], frames[0])
		r.Loop = &Seam{Transition: Transition{first + n - 1, first, edge}, InteriorP90: p90,
			LargeJump:        edge >= 0.25 && edge > 2.5*p90,
			RepeatedEndpoint: edge == 0 && r.Activity[1] > 0 && r.Activity[n-1] > 0}
	}
	r.Selected = r.selectFrames(first)
	return r, nil
}
func (r *Report) addRun(start, end, hold int, kind string) {
	if kind == "" && end-start+1 >= hold {
		kind = "hold"
	}
	if kind != "" {
		r.Runs = append(r.Runs, Run{Span{start, end}, kind})
	}
}

// Preserve boundaries and context around returns before filling remaining
// slots by distance along the motion curve. A long still gets few slots.
func (r Report) selectFrames(first int) []int {
	n := len(r.Activity)
	last := first + n - 1
	selected := make([]int, 0, 9)
	taken := make([]bool, n)
	add := func(f int) {
		if len(selected) < 9 && f >= first && f <= last && !taken[f-first] {
			selected = append(selected, f)
			taken[f-first] = true
		}
	}
	add(first)
	add(last)
	for _, f := range r.Excursions {
		add(f)
		add(f - 1)
		add(f + 1)
	}
	for _, run := range r.Runs {
		if run.Kind != "hold" {
			add(run.First)
		}
	}
	if len(r.Largest) > 0 {
		add(r.Largest[0].To)
		add(r.Largest[0].From)
	}
	for _, run := range r.Runs {
		covered := false
		for _, f := range selected {
			if f >= run.First && f <= run.Last {
				covered = true
				break
			}
		}
		if !covered {
			add(run.First)
		}
	}
	dist := make([]float64, n)
	for i := 1; i < n; i++ {
		dist[i] = dist[i-1] + math.Sqrt(r.Activity[i])
	}
	for len(selected) < min(9, n) {
		best, score := -1, 0.0
		for i, x := range dist {
			if taken[i] {
				continue
			}
			gap := math.Inf(1)
			for _, s := range selected {
				gap = min(gap, math.Abs(x-dist[s-first]))
			}
			if gap > score {
				best, score = i, gap
			}
		}
		if best < 0 {
			break
		}
		add(first + best)
	}
	sort.Ints(selected)
	return selected
}
