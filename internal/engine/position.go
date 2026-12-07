package engine

// relTableParts moves the relatively positioned row groups, rows and
// cells of the table t, with what is in them.
func relTableParts(t, b *Box) {
	for _, k := range b.kids {
		switch {
		case k.kind == kRowGroup || k.kind == kRow:
			relTableParts(t, k)
		case k.st.Display != "table-cell":
			continue
		}
		// Percentages of the height are of a table with a height set.
		cbH := -1.0
		if !t.st.Height.Auto && !t.st.Height.IsPct() {
			cbH = t.h
		}
		if dx, dy := relativeOffset(k.st, t.w, cbH, t.st.Direction == "rtl"); dx != 0 || dy != 0 {
			shift(k, dx, dy)
		}
	}
}

// stickyOffsets moves the boxes with position: sticky in b to where the
// page shows them before it scrolls: in their scrollport, inset by their
// top, right, bottom and left, as far as their containing block allows.
func (l *layouter) stickyOffsets(b *Box) {
	for _, k := range b.kids {
		if k.st.Sticky && k.kind != kInline && k.kind != kText {
			l.stick(k)
		}
		l.stickyOffsets(k)
	}
}

func (l *layouter) stick(b *Box) {
	port := Rect{0, 0, l.vw, l.vh}
	for a := b.parent; a != nil; a = a.parent {
		if scrolls(a) {
			port = a.paddingBox()
			break
		}
	}
	cbBox := b.parent
	for cbBox != nil && cbBox.kind == kInline {
		cbBox = cbBox.parent
	}
	if cbBox == nil {
		return
	}
	cb := Rect{cbBox.x, cbBox.y, cbBox.w, cbBox.h}
	st := b.st
	bb := b.borderBox()
	var dx, dy float64
	if !st.Top.Auto {
		if lim := port.Y + st.Top.Resolve(port.H); bb.Y < lim {
			dy = max(0, min(lim-bb.Y, cb.Bottom()-bb.Bottom()-b.m[2]))
		}
	}
	if !st.Bottom.Auto && dy == 0 {
		if lim := port.Bottom() - st.Bottom.Resolve(port.H); bb.Bottom() > lim {
			dy = min(0, max(lim-bb.Bottom(), cb.Y-bb.Y+b.m[0]))
		}
	}
	if !st.Left.Auto {
		if lim := port.X + st.Left.Resolve(port.W); bb.X < lim {
			dx = max(0, min(lim-bb.X, cb.Right()-bb.Right()-b.m[1]))
		}
	}
	if !st.Right.Auto && dx == 0 {
		if lim := port.Right() - st.Right.Resolve(port.W); bb.Right() > lim {
			dx = min(0, max(lim-bb.Right(), cb.X-bb.X+b.m[3]))
		}
	}
	if dx != 0 || dy != 0 {
		shift(b, dx, dy)
	}
}

// scrolls tells that a box is a scroll container: it clips its overflow
// and may scroll it. That of the root and the body is the viewport's.
func scrolls(b *Box) bool {
	switch b.st.Overflow {
	case "hidden", "auto", "scroll", "overlay":
	default:
		return false
	}
	return clips(b)
}
