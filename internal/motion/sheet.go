package motion

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

var (
	canvas = color.NRGBA{17, 20, 27, 255}
	text   = color.NRGBA{233, 237, 246, 255}
	muted  = color.NRGBA{159, 171, 190, 255}
	teal   = color.NRGBA{85, 218, 196, 255}
	amber  = color.NRGBA{255, 179, 96, 255}
)

func fill(dst draw.Image, r image.Rectangle, c color.NRGBA) {
	draw.Draw(dst, r, image.NewUniform(c), image.Point{}, draw.Src)
}
func label(dst draw.Image, x, y int, c color.NRGBA, s string) {
	d := font.Drawer{Dst: dst, Src: image.NewUniform(c), Face: basicfont.Face7x13, Dot: fixed.P(x, y)}
	d.DrawString(s)
}
func (r Report) tag(f int) string {
	for _, s := range r.Runs {
		if s.First <= f && f <= s.Last {
			if s.First == s.Last {
				return "1F " + strings.ToUpper(s.Kind)
			}
			return strings.ToUpper(s.Kind)
		}
	}
	for _, i := range r.Excursions {
		if i == f {
			return "1F RETURN"
		}
	}
	return ""
}

// Sheet uses a checker only for display. The baseline always retains the
// untouched straight-alpha previews, including the frames omitted here.
func (r Report) Sheet(frames []*image.NRGBA, first int) *image.NRGBA {
	const pad = 12
	width, height := frames[0].Rect.Dx(), frames[0].Rect.Dy()
	count := len(r.Selected)
	cols := min(3, count)
	if count == 4 {
		cols = 2
	}
	rows := (count + cols - 1) / cols
	cell := max(194, width)
	w := cols*(cell+pad) + pad
	h := rows*(height+36) + 90
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	fill(dst, dst.Rect, canvas)
	label(dst, pad, 20, text, "FRAME CHANGE")
	end := first + len(frames) - 1
	span := fmt.Sprintf("F%d - F%d   /   %d FRAMES", first, end, len(frames))
	label(dst, w-pad-7*len(span), 20, muted, span)
	peak := 0.0
	for _, v := range r.Activity {
		peak = max(peak, v)
	}
	for i, v := range r.Activity {
		left := pad + i*(w-2*pad)/len(frames)
		right := pad + (i+1)*(w-2*pad)/len(frames)
		bar := 1
		if v > 0 {
			// A single cut must not flatten the rest of the animation.
			bar += max(1, int(math.Round(30*math.Log1p(v)/math.Log1p(peak))))
		}
		ink := teal
		if r.tag(first+i) != "" {
			ink = amber
		}
		fill(dst, image.Rect(left, 63-bar, max(left+1, right-1), 63), ink)
	}
	for i, f := range r.Selected {
		row := i / cols
		rowN := min(cols, count-row*cols)
		left := (w-rowN*(cell+pad)+pad)/2 + i%cols*(cell+pad)
		x, y := left+(cell-width)/2, 80+row*(height+36)
		area := image.Rect(x, y, x+width, y+height)
		for a := 0; a < width; a += 8 {
			for b := 0; b < height; b += 8 {
				g := uint8(52 + 16*((a/8+b/8)%2))
				fill(dst, image.Rect(x+a, y+b, x+a+8, y+b+8).Intersect(area), color.NRGBA{g, g + 2, g + 6, 255})
			}
		}
		src := frames[f-first]
		draw.Draw(dst, area, src, src.Rect.Min, draw.Over)
		tag, ink := r.tag(f), teal
		if tag != "" {
			ink = amber
		}
		fill(dst, image.Rect(left, y+height+7, left+3, y+height+19), ink)
		label(dst, left+10, y+height+17, text, fmt.Sprintf("F%04d", f))
		label(dst, left+cell-7*len(tag), y+height+17, ink, tag)
	}
	return dst
}
