package engine

// The preferred aspect ratio of boxes that are not replaced, from CSS Box
// Sizing 4.

// blockRatio returns the aspect ratio (width / height) that aspect-ratio
// gives a box that is not replaced, or 0.
func (b *Box) blockRatio() float64 {
	if b.kind == kReplaced || b.kind == kInline || b.kind == kTable {
		return 0
	}
	return b.st.AspectRatio
}

// ratioOnContent tells that the ratio is of the content box, else it is
// of the border box: aspect-ratio with auto, or box-sizing: content-box.
func (b *Box) ratioOnContent() bool {
	return b.st.AspectAuto || b.st.BoxSizing != "border-box"
}

// ratioW returns the content width that goes with content height h.
func (b *Box) ratioW(h float64) float64 {
	r := b.blockRatio()
	if b.ratioOnContent() {
		return h * r
	}
	return max(0, (h+b.bpV())*r-b.bpH())
}

// ratioH returns the content height that goes with content width w.
func (b *Box) ratioH(w float64) float64 {
	r := b.blockRatio()
	if b.ratioOnContent() {
		return w / r
	}
	return max(0, (w+b.bpH())/r-b.bpV())
}

// transferW limits an automatic content width by min-height and
// max-height, carried over through the ratio. The own min-width and
// max-width apply after it and win.
func (b *Box) transferW(w, cbH float64) float64 {
	st := b.st
	if !st.MaxHeight.Auto && (!st.MaxHeight.IsPct() || cbH >= 0) {
		w = min(w, b.ratioW(b.contentHeight(st.MaxHeight, cbH)))
	}
	if !st.MinHeight.Auto && (!st.MinHeight.IsPct() || cbH >= 0) {
		w = max(w, b.ratioW(b.contentHeight(st.MinHeight, cbH)))
	}
	return w
}

// ratioWidth returns the content width of a box of automatic width with an
// aspect ratio, from w, the width it would have without it, and minC,
// the min-content width of its content box. With a definite height the
// width follows from it, but not below the content when it does not clip;
// else min-height and max-height limit it.
func (b *Box) ratioWidth(w, minC, cbH float64) float64 {
	if h := b.definiteHeight(cbH); h >= 0 {
		w = b.ratioW(h)
		if b.st.MinWidth.Auto && b.st.Overflow == "visible" {
			w = max(w, minC)
		}
		return w
	}
	return b.transferW(w, cbH)
}

// ratioHeight returns the content height of a block container of auto
// height with an aspect ratio, or -1; the content may still make it
// taller, see ratioGrows.
func (b *Box) ratioHeight(cbH float64) float64 {
	if b.blockRatio() <= 0 || b.definiteHeight(cbH) >= 0 {
		return -1
	}
	return b.clampH(b.ratioH(b.w), cbH)
}

// ratioGrows tells that the content may make a box taller than its ratio:
// its automatic minimum height is that of its content.
func (b *Box) ratioGrows() bool {
	return b.st.MinHeight.Auto && b.st.Overflow == "visible"
}

// ratioIntrinsic returns the min-content and max-content widths of the
// content box of a box with an aspect ratio, from those of its content.
func (b *Box) ratioIntrinsic(mn, mx float64) (float64, float64) {
	if h := b.definiteHeight(-1); h >= 0 {
		w := b.ratioW(h)
		if b.st.MinWidth.Auto && b.st.Overflow == "visible" {
			w = max(w, mn)
		}
		return w, w
	}
	return b.transferW(mn, -1), b.transferW(mx, -1)
}

// layoutGridRatio lays out a grid container whose height may come from
// its aspect ratio: when its content may make it taller, it is laid out
// with an auto height first, and with that of the ratio when that is
// more.
func (l *layouter) layoutGridRatio(b *Box, cssH float64) {
	if !b.ratioGrow {
		l.layoutGrid(b, cssH)
		return
	}
	l.layoutGrid(b, -1)
	if b.h < cssH {
		l.layoutGrid(b, cssH)
	}
}

// absRatioHeight returns the content height that an absolutely positioned
// box of auto width with an aspect ratio takes its width from, or -1: a
// definite height, or one that its top and bottom stretch it to when its
// width does not stretch between left and right.
func (l *layouter) absRatioHeight(b *Box, cb Rect) float64 {
	st := b.st
	if h := b.definiteHeight(cb.H); h >= 0 {
		return h
	}
	if !st.Height.Auto && !st.Height.IsPct() || st.Top.Auto || st.Bottom.Auto || !st.Left.Auto && !st.Right.Auto && st.Width.Px != -1 {
		return -1
	}
	h := cb.H - st.Top.Resolve(cb.H) - st.Bottom.Resolve(cb.H) - b.bpV()
	if !st.Margin[0].Auto {
		h -= b.m[0]
	}
	if !st.Margin[2].Auto {
		h -= b.m[2]
	}
	return b.clampH(max(0, h), cb.H)
}
