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
