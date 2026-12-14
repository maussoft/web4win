package ui

import (
	"math"

	"github.com/maussoft/web4win/internal/engine"
)

// visibleOps returns the drawing operations that can draw in the viewport,
// h high and scrolled by sy: without those above and below it, and without
// the clips and layers that then have nothing in them.
func visibleOps(ops []engine.Op, sy, h float64) []engine.Op {
	out := make([]engine.Op, 0, 512)
	// The open clips and layers, by their place in out. A layer can draw
	// what is in it elsewhere, as a blur or an offset does: in it there is
	// room around the viewport for as far as that goes.
	type group struct {
		at    int
		moves bool
		room  float64 // around the group
	}
	var open []group
	room := 2.0
	for i := range ops {
		op := &ops[i]
		switch op.Kind {
		case engine.OpClip, engine.OpMask, engine.OpLayer:
			g := group{at: len(out), room: room, moves: op.Kind == engine.OpMask || op.Radius > 0 || len(op.Filters) > 0 || len(op.Backdrop) > 0 || op.Mask != nil}
			if g.moves {
				room += 200 + 2*op.Radius + float64(engine.FilterMargin(op.Filters))
			}
			open = append(open, g)
			out = append(out, *op)
			continue
		case engine.OpUnclip, engine.OpLayerEnd:
			if n := len(open); n > 0 {
				g := open[n-1]
				open = open[:n-1]
				room = g.room
				if !g.moves && g.at == len(out)-1 {
					out = out[:g.at] // empty
					continue
				}
			}
			out = append(out, *op)
			continue
		case engine.OpMaskEnd:
			out = append(out, *op)
			continue
		}
		if !op.Fixed {
			y0, y1 := opRows(op)
			if y0 > sy+h+room || y1 < sy-room {
				continue
			}
		}
		out = append(out, *op)
	}
	return out
}

// opRows returns the rows that op draws in, from y0 to y1.
func opRows(op *engine.Op) (y0, y1 float64) {
	switch op.Kind {
	case engine.OpText:
		if op.Font == nil {
			return op.Y, op.Y
		}
		// With room for glyphs that reach out of the line, and for the
		// stroke around them.
		room := 2*(op.Font.Ascent()+op.Font.Descent()) + op.Width
		if op.Rot%4 != 0 {
			// Turned about its origin, any way.
			room += op.Font.Width(op.Text) + math.Abs(op.Spacing)*float64(len(op.Text))
		}
		return op.Y - room, op.Y + room
	case engine.OpPoly:
		y0, y1 = math.Inf(1), math.Inf(-1)
		add := func(ps []engine.Point) {
			for _, p := range ps {
				y0, y1 = min(y0, p.Y), max(y1, p.Y)
			}
		}
		add(op.Pts)
		for _, m := range op.More {
			add(m)
		}
		return y0, y1
	}
	return op.R.Y, op.R.Y + op.R.H
}
