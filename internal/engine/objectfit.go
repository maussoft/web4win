package engine

import (
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

// ObjectViewBox is a value of object-view-box other than none: one of
// the rectangles of CSS Shapes, inset(), rect() or xywh(), as four
// lengths in the order the function takes them. The percentages are of
// the natural size of the image.
type ObjectViewBox struct {
	Kind string // "inset", "rect" or "xywh"
	V    [4]css.Length
}

// parseObjectViewBox parses object-view-box; nil is none.
func (s *Style) parseObjectViewBox(v string) (*ObjectViewBox, bool) {
	if strings.EqualFold(v, "none") {
		return nil, true
	}
	name, args, ok := css.Func(v)
	if !ok {
		return nil, false
	}
	f := css.Fields(args)
	// The corners are rounded with round, which an image does not use.
	for i, w := range f {
		if strings.EqualFold(w, "round") {
			if i+1 == len(f) {
				return nil, false
			}
			f = f[:i]
			break
		}
	}
	vb := &ObjectViewBox{Kind: name}
	switch name {
	case "inset":
		if len(f) < 1 || len(f) > 4 {
			return nil, false
		}
		var l [4]css.Length
		for i, w := range f {
			if l[i], ok = s.lengthPct(w); !ok {
				return nil, false
			}
		}
		// Missing sides repeat the others, as in margin.
		switch len(f) {
		case 1:
			l[1], l[2], l[3] = l[0], l[0], l[0]
		case 2:
			l[2], l[3] = l[0], l[1]
		case 3:
			l[3] = l[1]
		}
		vb.V = l
	case "rect", "xywh":
		if len(f) != 4 {
			return nil, false
		}
		for i, w := range f {
			if name == "rect" && strings.EqualFold(w, "auto") {
				vb.V[i] = css.Auto
				continue
			}
			if vb.V[i], ok = s.lengthPct(w); !ok {
				return nil, false
			}
			if name == "xywh" && i >= 2 && vb.V[i].Resolve(1) < 0 && !vb.V[i].IsPct() {
				return nil, false
			}
		}
	default:
		return nil, false
	}
	return vb, true
}

// rect returns the view box in an image of natural size w by h, with its
// top left corner relative to that of the image. ok is false when it is
// empty or of a negative size, which leaves the image as it is.
func (vb *ObjectViewBox) rect(w, h float64) (r Rect, ok bool) {
	v := vb.V
	var x0, y0, x1, y1 float64
	switch vb.Kind {
	case "inset":
		x0, y0 = v[3].Resolve(w), v[0].Resolve(h)
		x1, y1 = w-v[1].Resolve(w), h-v[2].Resolve(h)
	case "rect":
		// auto is the edge of the image on that side.
		x0, y0, x1, y1 = 0, 0, w, h
		if !v[0].Auto {
			y0 = v[0].Resolve(h)
		}
		if !v[1].Auto {
			x1 = v[1].Resolve(w)
		}
		if !v[2].Auto {
			y1 = v[2].Resolve(h)
		}
		if !v[3].Auto {
			x0 = v[3].Resolve(w)
		}
	default:
		x0, y0 = v[0].Resolve(w), v[1].Resolve(h)
		x1, y1 = x0+v[2].Resolve(w), y0+v[3].Resolve(h)
	}
	return Rect{x0, y0, x1 - x0, y1 - y0}, x1 > x0 && y1 > y0
}

// objectRect returns where object-fit and object-position place an image
// of natural size nw by nh and ratio (0 where it has none) in the content
// box cr: the concrete object size is found as the default sizing
// algorithm of CSS Images 3 has it, with cr as the default object size.
func objectRect(st *Style, cr Rect, nw, nh, ratio float64) Rect {
	// contain is the largest size of the ratio inside cr, or cover the
	// smallest that covers it; without a ratio it is cr.
	fit := func(cover bool) (float64, float64) {
		if ratio <= 0 || cr.W <= 0 || cr.H <= 0 {
			return cr.W, cr.H
		}
		w, h := cr.W, cr.W/ratio
		if (h > cr.H) != cover {
			w, h = cr.H*ratio, cr.H
		}
		return w, h
	}
	// natural is the size as object-fit: none has it.
	natural := func() (float64, float64) {
		switch {
		case nw > 0 && nh > 0:
			return nw, nh
		case nw > 0 && ratio > 0:
			return nw, nw / ratio
		case nh > 0 && ratio > 0:
			return nh * ratio, nh
		case nw > 0:
			return nw, cr.H
		case nh > 0:
			return cr.W, nh
		}
		return fit(false)
	}
	w, h := cr.W, cr.H
	switch st.ObjectFit {
	case "contain":
		w, h = fit(false)
	case "cover":
		w, h = fit(true)
	case "none":
		w, h = natural()
	case "scale-down":
		w, h = natural()
		if cw, ch := fit(false); cw*ch < w*h {
			w, h = cw, ch
		}
	}
	// object-position places it as a background position would.
	return Rect{cr.X + st.ObjectPosX.Resolve(cr.W-w), cr.Y + st.ObjectPosY.Resolve(cr.H-h), w, h}
}
