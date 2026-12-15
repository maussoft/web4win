package webfont

import (
	"bytes"
	"encoding/binary"
	"math"

	tsfont "github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
)

// Axis is the place of a variable font on one of its axes.
type Axis struct {
	Tag   string
	Value float64
}

// AxesOf returns those of axes that the sfnt font data has, none when it is
// not variable.
func AxesOf(data []byte, axes []Axis) []Axis {
	fvar := Table(data, "fvar")
	if len(fvar) < 16 {
		return nil
	}
	be := binary.BigEndian
	off, n, size := int(be.Uint16(fvar[4:])), int(be.Uint16(fvar[8:])), int(be.Uint16(fvar[10:]))
	var out []Axis
	for _, a := range axes {
		for i := range n {
			if at := off + i*size; at+4 <= len(fvar) && string(fvar[at:at+4]) == a.Tag {
				out = append(out, a)
				break
			}
		}
	}
	return out
}

// Instance returns the variable sfnt font data as it is at axes, as a
// TrueType font without variations: GDI only draws a variable font at the
// default place of its axes, which for some is a light weight. Axes that
// the font does not have are left out. The hinting of the glyphs is lost,
// and the positioning of GPOS stays that of the default. It is not ok when
// the font is not variable or cannot be read.
func Instance(data []byte, axes []Axis) ([]byte, bool) {
	if len(Table(data, "fvar")) == 0 {
		return nil, false
	}
	face, err := tsfont.ParseTTF(bytes.NewReader(data))
	if err != nil {
		return nil, false
	}
	be := binary.BigEndian
	head, hhea, maxp := Table(data, "head"), Table(data, "hhea"), Table(data, "maxp")
	if len(head) < 54 || len(hhea) < 36 || len(maxp) < 6 {
		return nil, false
	}
	var vars []tsfont.Variation
	weight := 0
	for _, a := range axes {
		if len(a.Tag) != 4 {
			continue
		}
		vars = append(vars, tsfont.Variation{Tag: ot.MustNewTag(a.Tag), Value: float32(a.Value)})
		if r := ReadInfo(data).WeightRange; a.Tag == "wght" && r != [2]float64{} {
			weight = int(math.Round(max(r[0], min(r[1], a.Value))))
		}
	}
	face.SetVariations(vars)

	n := int(be.Uint16(maxp[4:]))
	var glyf, hmtx []byte
	loca := be.AppendUint32(nil, 0)
	box := [4]int{math.MaxInt16, math.MaxInt16, math.MinInt16, math.MinInt16}
	points, contours, maxAdv := 0, 0, 0
	for i := range n {
		gid := tsfont.GID(i)
		var g glyph
		if out, ok := face.GlyphDataOutline(gid); ok {
			g = outline(out.Segments)
		}
		b := g.bytes()
		glyf = append(glyf, b...)
		loca = be.AppendUint32(loca, uint32(len(glyf)))
		adv := max(0, min(math.MaxUint16, int(math.Round(float64(face.HorizontalAdvance(gid))))))
		hmtx = be.AppendUint16(hmtx, uint16(adv))
		hmtx = be.AppendUint16(hmtx, uint16(int16(g.box[0])))
		maxAdv = max(maxAdv, adv)
		if len(g.ends) > 0 {
			box = [4]int{min(box[0], g.box[0]), min(box[1], g.box[1]), max(box[2], g.box[2]), max(box[3], g.box[3])}
			points, contours = max(points, len(g.pts)), max(contours, len(g.ends))
		}
	}
	if points == 0 {
		return nil, false
	}

	head = bytes.Clone(head)
	be.PutUint32(head[8:], 0)
	for i, v := range box {
		be.PutUint16(head[36+2*i:], uint16(int16(v)))
	}
	be.PutUint16(head[50:], 1) // long offsets in loca
	hhea = bytes.Clone(hhea)
	be.PutUint16(hhea[10:], uint16(maxAdv))
	be.PutUint16(hhea[34:], uint16(n))
	if be.Uint32(maxp) == 0x00010000 && len(maxp) >= 32 {
		maxp = bytes.Clone(maxp)
	} else {
		// That of a font with CFF outlines is shorter.
		maxp = make([]byte, 32)
		be.PutUint32(maxp, 0x00010000)
		be.PutUint16(maxp[4:], uint16(n))
		be.PutUint16(maxp[14:], 1) // no twilight zone
	}
	be.PutUint16(maxp[6:], uint16(points))
	be.PutUint16(maxp[8:], uint16(contours))

	tables := []table{
		{tagOf("glyf"), glyf}, {tagOf("loca"), loca}, {tagOf("hmtx"), hmtx},
		{tagHead, head}, {tagOf("hhea"), hhea}, {tagOf("maxp"), maxp},
	}
	if os2 := bytes.Clone(Table(data, "OS/2")); len(os2) >= 64 {
		if weight > 0 {
			// With the weight and the bold flags of what it is, else GDI
			// makes the glyphs bolder than they are.
			be.PutUint16(os2[4:], uint16(weight))
			sel, mac := be.Uint16(os2[62:])&^(1<<5), be.Uint16(head[44:])&^1
			if weight > 550 {
				sel, mac = sel&^(1<<6)|1<<5, mac|1
			}
			be.PutUint16(os2[62:], sel)
			be.PutUint16(head[44:], mac)
		}
		tables = append(tables, table{tagOf("OS/2"), os2})
	}
	for _, tag := range []string{"cmap", "name", "post", "gasp", "prep", "fpgm", "cvt ", "GDEF", "GPOS", "GSUB", "BASE", "kern", "vhea", "vmtx", "VORG", "COLR", "CPAL"} {
		if t := Table(data, tag); t != nil {
			tables = append(tables, table{tagOf(tag), t})
		}
	}
	out := buildSFNT(0x00010000, tables)
	if h := Table(out, "head"); len(h) >= 12 {
		be.PutUint32(h[8:], 0xb1b0afba-checksum(out))
	}
	return out, true
}

// glyph is the outline of a TrueType glyph.
type glyph struct {
	pts  []point
	ends []int  // the index after the last point of each contour
	box  [4]int // xMin, yMin, xMax, yMax
}

type point struct {
	x, y int
	on   bool
}

// outline makes a glyph of segments, with each cubic curve as four
// quadratic ones.
func outline(segs []ot.Segment) glyph {
	var g glyph
	var at ot.SegmentPoint
	start := 0
	add := func(p ot.SegmentPoint, on bool) {
		r := func(v float32) int {
			return int(math.Round(max(math.MinInt16, min(math.MaxInt16, float64(v)))))
		}
		g.pts = append(g.pts, point{r(p.X), r(p.Y), on})
	}
	end := func() {
		// A contour closes by itself.
		if k := len(g.pts); k > start+1 && g.pts[k-1] == g.pts[start] {
			g.pts = g.pts[:k-1]
		}
		if len(g.pts) > start {
			g.ends = append(g.ends, len(g.pts))
		}
		start = len(g.pts)
	}
	for _, s := range segs {
		switch s.Op {
		case ot.SegmentOpMoveTo:
			end()
			add(s.Args[0], true)
			at = s.Args[0]
		case ot.SegmentOpLineTo:
			add(s.Args[0], true)
			at = s.Args[0]
		case ot.SegmentOpQuadTo:
			add(s.Args[0], false)
			add(s.Args[1], true)
			at = s.Args[1]
		case ot.SegmentOpCubeTo:
			p0, p1, p2, p3 := at, s.Args[0], s.Args[1], s.Args[2]
			pos := func(t float32) ot.SegmentPoint {
				u := 1 - t
				a, b, c, d := u*u*u, 3*u*u*t, 3*u*t*t, t*t*t
				return ot.SegmentPoint{X: a*p0.X + b*p1.X + c*p2.X + d*p3.X, Y: a*p0.Y + b*p1.Y + c*p2.Y + d*p3.Y}
			}
			const parts = 4
			a := p0
			for i := range parts {
				// The control point that puts the middle on the curve.
				b, m := pos(float32(i+1)/parts), pos((float32(i)+0.5)/parts)
				add(ot.SegmentPoint{X: 2*m.X - (a.X+b.X)/2, Y: 2*m.Y - (a.Y+b.Y)/2}, false)
				add(b, true)
				a = b
			}
			at = p3
		}
	}
	end()
	for i, p := range g.pts {
		if i == 0 {
			g.box = [4]int{p.x, p.y, p.x, p.y}
		}
		g.box = [4]int{min(g.box[0], p.x), min(g.box[1], p.y), max(g.box[2], p.x), max(g.box[3], p.y)}
	}
	return g
}

// bytes writes g as an entry of the glyf table, empty without contours.
func (g glyph) bytes() []byte {
	if len(g.ends) == 0 {
		return nil
	}
	be := binary.BigEndian
	b := be.AppendUint16(nil, uint16(len(g.ends)))
	for _, v := range g.box {
		b = be.AppendUint16(b, uint16(int16(v)))
	}
	for _, e := range g.ends {
		b = be.AppendUint16(b, uint16(e-1))
	}
	b = be.AppendUint16(b, 0) // no instructions
	for _, p := range g.pts {
		// Each coordinate in two bytes.
		f := byte(0)
		if p.on {
			f = 1
		}
		b = append(b, f)
	}
	x, y := 0, 0
	for _, p := range g.pts {
		b = be.AppendUint16(b, uint16(int16(p.x-x)))
		x = p.x
	}
	for _, p := range g.pts {
		b = be.AppendUint16(b, uint16(int16(p.y-y)))
		y = p.y
	}
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	return b
}
