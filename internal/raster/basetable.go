package raster

import "encoding/binary"

// baseTable reads the baselines of the horizontal axis of the BASE table
// of the sfnt font data: the coordinate of each baseline tag ("romn",
// "hang", "ideo", "idtp", "math", ...) in em, above the origin of the
// glyphs, by the default baselines of the script "latn", else "DFLT",
// else the first one. It returns nil when the font has none.
func baseTable(data []byte) map[string]float64 {
	u16 := func(off int) (int, bool) {
		if off < 0 || off+2 > len(data) {
			return 0, false
		}
		return int(binary.BigEndian.Uint16(data[off:])), true
	}
	table := func(tag string) (int, bool) {
		n, ok := u16(4)
		if !ok {
			return 0, false
		}
		for i := range n {
			rec := 12 + 16*i
			if rec+16 > len(data) {
				return 0, false
			}
			if string(data[rec:rec+4]) == tag {
				return int(binary.BigEndian.Uint32(data[rec+8:])), true
			}
		}
		return 0, false
	}
	if len(data) < 12 || string(data[:4]) == "ttcf" {
		return nil
	}
	head, ok := table("head")
	if !ok {
		return nil
	}
	upem, ok := u16(head + 18)
	if !ok || upem == 0 {
		return nil
	}
	base, ok := table("BASE")
	if !ok {
		return nil
	}
	axisOff, ok := u16(base + 4) // the horizontal axis
	if !ok || axisOff == 0 {
		return nil
	}
	axis := base + axisOff
	tagListOff, ok1 := u16(axis)
	scriptListOff, ok2 := u16(axis + 2)
	if !ok1 || !ok2 || tagListOff == 0 || scriptListOff == 0 {
		return nil
	}
	tagList := axis + tagListOff
	nTags, ok := u16(tagList)
	if !ok || tagList+2+4*nTags > len(data) {
		return nil
	}
	scriptList := axis + scriptListOff
	nScripts, ok := u16(scriptList)
	if !ok || nScripts == 0 || scriptList+2+6*nScripts > len(data) {
		return nil
	}
	pick := 0
	for _, want := range []string{"DFLT", "latn"} {
		for i := range nScripts {
			if rec := scriptList + 2 + 6*i; string(data[rec:rec+4]) == want {
				pick = i
			}
		}
	}
	scriptOff, _ := u16(scriptList + 2 + 6*pick + 4)
	script := scriptList + scriptOff
	valuesOff, ok := u16(script)
	if !ok || valuesOff == 0 {
		return nil
	}
	values := script + valuesOff
	nCoords, ok := u16(values + 2)
	if !ok || nCoords != nTags {
		return nil
	}
	out := map[string]float64{}
	for i := range nCoords {
		off, ok := u16(values + 4 + 2*i)
		if !ok || off == 0 {
			continue
		}
		coord := values + off
		format, ok1 := u16(coord)
		v, ok2 := u16(coord + 2)
		if !ok1 || !ok2 || format < 1 || format > 3 {
			continue
		}
		tag := string(data[tagList+2+4*i : tagList+6+4*i])
		out[tag] = float64(int16(v)) / float64(upem)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
