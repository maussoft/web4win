//go:build windows

package ui

import (
	"bytes"
	"slices"
	"unsafe"

	"github.com/maussoft/web4win/internal/engine"
)

// scratch has the bitmaps that painting needs for a moment. The painters of
// the layers in a page share one, and it stays with the images from one
// paint to the next, as making a bitmap of some size takes longer than
// drawing in it.
type scratch struct {
	pixel *dib // a 1x1 bitmap for translucent fills
	cov   coverage
	shape *dib   // for antialiased shapes
	spare []*dib // those of layers that are done, the last used at the end
	size  int    // of spare, in bytes
}

const (
	maxSpare     = 16
	maxSpareSize = 48 << 20
)

// take returns a bitmap w pixels wide and at least h high, with the pixels
// of its first h rows, which still have what was drawn there before when
// used is set.
func (s *scratch) take(w, h int) (d *dib, buf []byte, used bool) {
	for i := len(s.spare) - 1; i >= 0; i-- {
		if d := s.spare[i]; d.w == w && d.h >= h && d.h <= 2*h+64 {
			s.spare = slices.Delete(s.spare, i, i+1)
			s.size -= d.size
			procGdiFlush.Call()
			return d, d.buf[:w*h*4], true
		}
	}
	d, buf = newDIB(w, h)
	return d, buf, false
}

// keep keeps a bitmap that take returned for the next time.
func (s *scratch) keep(d *dib) {
	s.spare = append(s.spare, d)
	s.size += d.size
	for len(s.spare) > maxSpare || s.size > maxSpareSize {
		s.size -= s.spare[0].size
		s.spare[0].free()
		s.spare = slices.Delete(s.spare, 0, 1)
	}
}

// free frees the bitmaps.
func (s *scratch) free() {
	for _, d := range append(s.spare, s.pixel, s.shape) {
		if d != nil {
			d.free()
		}
	}
	s.spare, s.size, s.pixel, s.shape = nil, 0, nil, nil
}

// layerCache has the blurred, filtered and masked layers that were drawn
// last: while the page scrolls, most of them are the same again.
type layerCache struct {
	m       map[layerPlace][]*drawnLayer
	n, size int // of the bitmaps, in number and bytes
	uses    int
}

const (
	maxLayers    = 1500 // each takes two of the 10000 GDI handles of a process
	maxLayerSize = 64 << 20
)

// layerPlace is where the bitmap of a layer is on the page, with the
// opacity of the layer.
type layerPlace struct {
	x, y  float64
	w, h  int
	alpha float64
}

// drawnLayer is a layer with how it looks, premultiplied.
type drawnLayer struct {
	*dib
	ops  []engine.Op // the layer and what is in it
	used int
}

// find returns the bitmap of the layer ops at at, or nil.
func (c *layerCache) find(ops []engine.Op, at layerPlace) *dib {
	for _, l := range c.m[at] {
		if sameOps(l.ops, ops) {
			c.uses++
			l.used = c.uses
			return l.dib
		}
	}
	return nil
}

// add adds the bitmap d of the layer ops at at, which the cache frees when
// it has to make room.
func (c *layerCache) add(d *dib, ops []engine.Op, at layerPlace) {
	if c.n >= maxLayers || c.size+d.size > maxLayerSize {
		c.trim()
	}
	if c.m == nil {
		c.m = map[layerPlace][]*drawnLayer{}
	}
	c.uses++
	c.m[at] = append(c.m[at], &drawnLayer{d, slices.Clone(ops), c.uses})
	c.n++
	c.size += d.size
}

// trim frees the bitmaps that were not used for the longest time, up to
// half of the number and of the size that there can be.
func (c *layerCache) trim() {
	var all []*drawnLayer
	for _, ls := range c.m {
		all = append(all, ls...)
	}
	slices.SortFunc(all, func(a, b *drawnLayer) int { return a.used - b.used })
	for _, l := range all {
		if c.n <= maxLayers/2 && c.size <= maxLayerSize/2 {
			break
		}
		l.free()
		c.n--
		c.size -= l.size
		l.dib = nil
	}
	for at, ls := range c.m {
		if ls = slices.DeleteFunc(ls, func(l *drawnLayer) bool { return l.dib == nil }); len(ls) == 0 {
			delete(c.m, at)
		} else {
			c.m[at] = ls
		}
	}
}

// clear frees the bitmaps.
func (c *layerCache) clear() {
	for _, ls := range c.m {
		for _, l := range ls {
			l.free()
		}
	}
	*c = layerCache{}
}

// sameOps tells that a and b are copies of the same operations: they are
// compared as they are in memory, with the pointers in them. What those
// point at does not change once a page is laid out, and stays there as
// long as the cache has it.
func sameOps(a, b []engine.Op) bool {
	if len(a) != len(b) || len(a) == 0 {
		return len(a) == len(b)
	}
	n := len(a) * int(unsafe.Sizeof(a[0]))
	return bytes.Equal(unsafe.Slice((*byte)(unsafe.Pointer(&a[0])), n), unsafe.Slice((*byte)(unsafe.Pointer(&b[0])), n))
}
