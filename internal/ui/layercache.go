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
	m    []*drawnLayer // the last used at the end
	size int
}

// maxLayers is how many bytes of bitmaps a layerCache has.
const maxLayers = 64 << 20

// drawnLayer is a layer with how it looks, premultiplied.
type drawnLayer struct {
	*dib
	ops   []engine.Op // the layer and what is in it
	x, y  float64     // where the bitmap is on the page
	alpha float64
}

// find returns the bitmap of the layer ops, w by h pixels at (x, y) on the
// page and with opacity alpha, or nil.
func (c *layerCache) find(ops []engine.Op, x, y float64, w, h int, alpha float64) *dib {
	for i, l := range c.m {
		if l.w == w && l.h == h && l.x == x && l.y == y && l.alpha == alpha && sameOps(l.ops, ops) {
			c.m = append(slices.Delete(c.m, i, i+1), l)
			return l.dib
		}
	}
	return nil
}

// add adds the bitmap d, which it frees later.
func (c *layerCache) add(d *dib, ops []engine.Op, x, y, alpha float64) {
	c.m = append(c.m, &drawnLayer{d, slices.Clone(ops), x, y, alpha})
	c.size += d.size
	for c.size > maxLayers && len(c.m) > 1 || len(c.m) > 512 {
		c.size -= c.m[0].size
		c.m[0].free()
		c.m = slices.Delete(c.m, 0, 1)
	}
}

// clear frees the bitmaps.
func (c *layerCache) clear() {
	for _, l := range c.m {
		l.free()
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
