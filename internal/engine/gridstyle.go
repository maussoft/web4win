package engine

import (
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

// gridStyle holds the grid properties as they are written, as far as they
// are valid. The empty string stands for the initial value.
type gridStyle struct {
	Cols, Rows         string // grid-template-columns and grid-template-rows
	Areas              string // grid-template-areas
	AutoCols, AutoRows string // grid-auto-columns and grid-auto-rows
	AutoFlow           string // grid-auto-flow, in lower case
	ColStart, ColEnd   string // grid-column-start and grid-column-end
	RowStart, RowEnd   string // grid-row-start and grid-row-end
	JustifyItems       string
	JustifySelf        string
}

// gridProps are the properties that setGrid handles.
var gridProps = map[string]bool{
	"grid-template-columns": true, "grid-template-rows": true, "grid-template-areas": true,
	"grid-template": true, "grid": true, "grid-auto-columns": true, "grid-auto-rows": true,
	"grid-auto-flow": true, "grid-column-start": true, "grid-column-end": true,
	"grid-row-start": true, "grid-row-end": true, "grid-column": true, "grid-row": true,
	"grid-area": true, "justify-items": true, "justify-self": true, "place-items": true,
	"place-self": true,
}

// setGrid sets a grid property, and ignores a value that is not valid.
func (s *Style) setGrid(prop, v string) {
	g := &s.Grid
	lv := strings.ToLower(v)
	u := s.units()
	switch prop {
	case "grid-template-columns", "grid-template-rows":
		if _, ok := parseTrackList(v, u); !ok {
			return
		}
		if prop == "grid-template-columns" {
			g.Cols = v
		} else {
			g.Rows = v
		}
	case "grid-template-areas":
		if _, ok := parseAreas(v); !ok {
			return
		}
		g.Areas = v
	case "grid-template":
		rows, cols, areas, ok := parseGridTemplate(v, u)
		if ok {
			g.Rows, g.Cols, g.Areas = rows, cols, areas
		}
	case "grid":
		if rows, cols, areas, ok := parseGridTemplate(v, u); ok {
			*g = gridStyle{Rows: rows, Cols: cols, Areas: areas, ColStart: g.ColStart, ColEnd: g.ColEnd,
				RowStart: g.RowStart, RowEnd: g.RowEnd, JustifyItems: g.JustifyItems, JustifySelf: g.JustifySelf}
			return
		}
		parts := splitSlash(v)
		if len(parts) != 2 {
			return
		}
		flow := func(p string) (dense bool, rest string, ok bool) {
			f := gridTokens(p)
			has := false
			var keep []string
			for _, t := range f {
				switch strings.ToLower(t) {
				case "auto-flow":
					if has {
						return false, "", false
					}
					has = true
				case "dense":
					if dense {
						return false, "", false
					}
					dense = true
				default:
					keep = append(keep, t)
				}
			}
			return dense, strings.Join(keep, " "), has
		}
		ng := gridStyle{ColStart: g.ColStart, ColEnd: g.ColEnd, RowStart: g.RowStart, RowEnd: g.RowEnd,
			JustifyItems: g.JustifyItems, JustifySelf: g.JustifySelf}
		if dense, rest, ok := flow(parts[0]); ok {
			// auto-flow [dense] <auto-rows> / <columns>
			if rest != "" && !validTrackSizes(rest, u) {
				return
			}
			if _, ok := parseTrackList(parts[1], u); !ok {
				return
			}
			ng.AutoRows, ng.Cols, ng.AutoFlow = rest, strings.TrimSpace(parts[1]), "row"
			if dense {
				ng.AutoFlow = "row dense"
			}
		} else if dense, rest, ok := flow(parts[1]); ok {
			// <rows> / auto-flow [dense] <auto-columns>
			if rest != "" && !validTrackSizes(rest, u) {
				return
			}
			if _, ok := parseTrackList(parts[0], u); !ok {
				return
			}
			ng.AutoCols, ng.Rows, ng.AutoFlow = rest, strings.TrimSpace(parts[0]), "column"
			if dense {
				ng.AutoFlow = "column dense"
			}
		} else {
			return
		}
		*g = ng
	case "grid-auto-columns", "grid-auto-rows":
		if !validTrackSizes(v, u) {
			return
		}
		if prop == "grid-auto-columns" {
			g.AutoCols = v
		} else {
			g.AutoRows = v
		}
	case "grid-auto-flow":
		f := strings.Fields(lv)
		dir, dense := "", false
		for _, x := range f {
			switch {
			case (x == "row" || x == "column") && dir == "":
				dir = x
			case x == "dense" && !dense:
				dense = true
			default:
				return
			}
		}
		if len(f) == 0 {
			return
		}
		if dir == "" {
			dir = "row"
		}
		if dense {
			dir += " dense"
		}
		g.AutoFlow = dir
	case "grid-column-start", "grid-column-end", "grid-row-start", "grid-row-end":
		if _, ok := parseGridPos(v); !ok {
			return
		}
		switch prop {
		case "grid-column-start":
			g.ColStart = v
		case "grid-column-end":
			g.ColEnd = v
		case "grid-row-start":
			g.RowStart = v
		default:
			g.RowEnd = v
		}
	case "grid-column", "grid-row":
		parts := splitSlash(v)
		if len(parts) > 2 {
			return
		}
		start := parts[0]
		end := "auto"
		if len(parts) == 2 {
			end = parts[1]
		} else if isGridIdent(start) {
			end = start
		}
		if _, ok := parseGridPos(start); !ok {
			return
		}
		if _, ok := parseGridPos(end); !ok {
			return
		}
		if prop == "grid-column" {
			g.ColStart, g.ColEnd = start, end
		} else {
			g.RowStart, g.RowEnd = start, end
		}
	case "grid-area":
		parts := splitSlash(v)
		if len(parts) > 4 {
			return
		}
		for _, p := range parts {
			if _, ok := parseGridPos(p); !ok {
				return
			}
		}
		get := func(i int, from int) string {
			if i < len(parts) {
				return parts[i]
			}
			if isGridIdent(parts[from]) {
				return parts[from]
			}
			return "auto"
		}
		rs := parts[0]
		cs := get(1, 0)
		re := get(2, 0)
		var ce string
		if len(parts) > 3 {
			ce = parts[3]
		} else if isGridIdent(cs) {
			ce = cs
		} else {
			ce = "auto"
		}
		g.RowStart, g.ColStart, g.RowEnd, g.ColEnd = rs, cs, re, ce
	case "justify-items":
		if a, ok := parseSelfAlign(lv, true); ok {
			g.JustifyItems = a
		}
	case "justify-self":
		if a, ok := parseSelfAlign(lv, false); ok {
			g.JustifySelf = a
		}
	case "place-items", "place-self":
		f := strings.Fields(lv)
		var a, j string
		switch {
		case len(f) == 0:
			return
		case len(f) >= 2 && (f[0] == "first" || f[0] == "last" || f[0] == "safe" || f[0] == "unsafe"):
			a = f[0] + " " + f[1]
			f = f[2:]
		default:
			a = f[0]
			f = f[1:]
		}
		j = strings.Join(f, " ")
		if j == "" {
			j = a
		}
		self := prop == "place-self"
		if _, ok := parseSelfAlign(a, !self); !ok || a == "legacy" || strings.HasPrefix(a, "legacy") {
			return
		}
		jv, ok := parseSelfAlign(j, !self)
		if !ok {
			return
		}
		if self {
			s.AlignSelf, g.JustifySelf = a, jv
		} else {
			s.AlignItems, g.JustifyItems = a, jv
		}
	}
}

// copyGrid copies a grid property, or the longhands of a shorthand.
func (s *Style) copyGrid(prop string, p *Style) {
	g, pg := &s.Grid, &p.Grid
	switch prop {
	case "grid-template-columns":
		g.Cols = pg.Cols
	case "grid-template-rows":
		g.Rows = pg.Rows
	case "grid-template-areas":
		g.Areas = pg.Areas
	case "grid-template":
		g.Cols, g.Rows, g.Areas = pg.Cols, pg.Rows, pg.Areas
	case "grid":
		g.Cols, g.Rows, g.Areas = pg.Cols, pg.Rows, pg.Areas
		g.AutoCols, g.AutoRows, g.AutoFlow = pg.AutoCols, pg.AutoRows, pg.AutoFlow
	case "grid-auto-columns":
		g.AutoCols = pg.AutoCols
	case "grid-auto-rows":
		g.AutoRows = pg.AutoRows
	case "grid-auto-flow":
		g.AutoFlow = pg.AutoFlow
	case "grid-column-start":
		g.ColStart = pg.ColStart
	case "grid-column-end":
		g.ColEnd = pg.ColEnd
	case "grid-row-start":
		g.RowStart = pg.RowStart
	case "grid-row-end":
		g.RowEnd = pg.RowEnd
	case "grid-column":
		g.ColStart, g.ColEnd = pg.ColStart, pg.ColEnd
	case "grid-row":
		g.RowStart, g.RowEnd = pg.RowStart, pg.RowEnd
	case "grid-area":
		g.ColStart, g.ColEnd, g.RowStart, g.RowEnd = pg.ColStart, pg.ColEnd, pg.RowStart, pg.RowEnd
	case "justify-items":
		g.JustifyItems = pg.JustifyItems
	case "justify-self":
		g.JustifySelf = pg.JustifySelf
	case "place-items":
		g.JustifyItems, s.AlignItems = pg.JustifyItems, p.AlignItems
	case "place-self":
		g.JustifySelf, s.AlignSelf = pg.JustifySelf, p.AlignSelf
	}
}

// parseSelfAlign checks a value of justify-self or justify-items (items)
// and returns it normalized.
func parseSelfAlign(lv string, items bool) (string, bool) {
	f := strings.Fields(lv)
	if len(f) == 0 || len(f) > 2 {
		return "", false
	}
	pos := map[string]bool{"center": true, "start": true, "end": true, "self-start": true,
		"self-end": true, "flex-start": true, "flex-end": true, "left": true, "right": true,
		"anchor-center": true}
	if len(f) == 2 {
		switch {
		case f[0] == "first" && f[1] == "baseline":
			return "baseline", true
		case f[0] == "last" && f[1] == "baseline":
			return "last baseline", true
		case (f[0] == "safe" || f[0] == "unsafe") && pos[f[1]] && f[1] != "anchor-center":
			return lv, true
		case items && (f[0] == "legacy" && (f[1] == "left" || f[1] == "right" || f[1] == "center") ||
			f[1] == "legacy" && (f[0] == "left" || f[0] == "right" || f[0] == "center")):
			return "legacy", true
		}
		return "", false
	}
	switch v := f[0]; {
	case v == "auto" && !items, v == "normal", v == "stretch", v == "baseline", pos[v]:
		return v, true
	case v == "legacy" && items:
		return v, true
	}
	return "", false
}

// splitSlash splits a value at its slashes, outside functions.
func splitSlash(v string) []string {
	parts := css.SplitTop(v, '/')
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

// gridTokens splits a grid value into tokens: brackets, slashes, strings,
// functions with their arguments, and words.
func gridTokens(s string) []string {
	var out []string
	i := 0
	for i < len(s) {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f':
			i++
		case c == '[' || c == ']' || c == '/':
			out = append(out, string(c))
			i++
		case c == '"' || c == '\'':
			j := i + 1
			for j < len(s) && s[j] != c {
				if s[j] == '\\' {
					j++
				}
				j++
			}
			j = min(j+1, len(s))
			out = append(out, s[i:j])
			i = j
		default:
			j := i
			depth := 0
			for j < len(s) {
				d := s[j]
				if d == '(' {
					depth++
				} else if d == ')' {
					depth--
					if depth == 0 {
						j++
						break
					}
				} else if depth == 0 && (d == ' ' || d == '\t' || d == '\n' || d == '\r' || d == '\f' || d == '[' || d == ']' || d == '/' || d == '"' || d == '\'') {
					break
				}
				j++
			}
			out = append(out, s[i:j])
			i = j
		}
	}
	return out
}

// isGridIdent tells that a value is a custom identifier that can name a
// grid line.
func isGridIdent(v string) bool {
	v = strings.TrimSpace(v)
	if v == "" || strings.ContainsAny(v, " \t\n()[]/\"',") {
		return false
	}
	switch strings.ToLower(v) {
	case "span", "auto", "inherit", "initial", "unset", "default", "revert", "revert-layer":
		return false
	}
	c := v[0]
	if c >= '0' && c <= '9' || c == '+' || c == '.' {
		return false
	}
	if c == '-' && len(v) > 1 && (v[1] >= '0' && v[1] <= '9' || v[1] == '.') {
		return false
	}
	return isIdent(v)
}

// ---- track lists ----

// Kinds of track sizing functions.
const (
	tLen  = iota // a length or a percentage
	tAuto        // auto
	tMinC        // min-content
	tMaxC        // max-content
	tFr          // a flexible length, as a maximum only
	tFit         // fit-content(), as a maximum only
)

// trackFn is a min or max track sizing function.
type trackFn struct {
	kind int
	len  css.Length // tLen and tFit
	fr   float64    // tFr
}

// gridTrack is the sizing function of a track.
type gridTrack struct{ min, max trackFn }

// trackEntry is a part of a track list: line names, a track or an
// automatic repetition.
type trackEntry struct {
	names []string
	track *gridTrack
	auto  *autoRepeat
}

// autoRepeat is repeat(auto-fill) or repeat(auto-fit).
type autoRepeat struct {
	fit     bool
	entries []trackEntry // names and tracks
}

// trackList is a parsed grid-template-columns or -rows.
type trackList struct {
	entries []trackEntry
	subgrid bool
	// The line names of a subgrid: subNames, with the names of
	// repeat(auto-fill) inserted at fillAt (-1 for none) as often as
	// its span leaves room for.
	subNames  [][]string
	fillNames [][]string
	fillAt    int
}

// lineNames returns the names of the lines of a subgrid that spans
// span tracks, or for span -1 the names as they are specified, with
// repeat(auto-fill) repeated no times.
func (tl trackList) lineNames(span int) [][]string {
	if tl.fillAt < 0 || span < 0 {
		return tl.subNames
	}
	reps := 0
	if len(tl.fillNames) > 0 {
		reps = max(0, (span+1-len(tl.subNames))/len(tl.fillNames))
	}
	out := append([][]string(nil), tl.subNames[:tl.fillAt]...)
	for range reps {
		out = append(out, tl.fillNames...)
	}
	return append(out, tl.subNames[tl.fillAt:]...)
}

// parseBreadth parses a track breadth: a non-negative length or
// percentage, fr when flex, or a keyword.
func parseBreadth(v string, u css.Units, flex bool) (trackFn, bool) {
	lv := strings.ToLower(v)
	switch lv {
	case "auto":
		return trackFn{kind: tAuto}, true
	case "min-content":
		return trackFn{kind: tMinC}, true
	case "max-content":
		return trackFn{kind: tMaxC}, true
	}
	if strings.HasSuffix(lv, "fr") && !strings.Contains(lv, "(") {
		n, ok := css.Number(strings.TrimSuffix(lv, "fr"))
		if !ok || n < 0 || !flex {
			return trackFn{}, false
		}
		return trackFn{kind: tFr, fr: n}, true
	}
	l, ok := css.ParseLength(v, u)
	if !ok || l.Auto || !l.IsPct() && l.Px < 0 || l.Pct < 0 && l.Px == 0 {
		return trackFn{}, false
	}
	return trackFn{kind: tLen, len: l}, true
}

// parseTrackSize parses a track size: a breadth, minmax() or
// fit-content().
func parseTrackSize(v string, u css.Units) (gridTrack, bool) {
	if name, args, ok := css.Func(v); ok && !css.IsMathFunc(name) {
		switch name {
		case "minmax":
			p := css.SplitTop(args, ',')
			if len(p) != 2 {
				return gridTrack{}, false
			}
			lo, ok1 := parseBreadth(strings.TrimSpace(p[0]), u, false)
			hi, ok2 := parseBreadth(strings.TrimSpace(p[1]), u, true)
			if !ok1 || !ok2 {
				return gridTrack{}, false
			}
			return gridTrack{lo, hi}, true
		case "fit-content":
			l, ok := css.ParseLength(strings.TrimSpace(args), u)
			if !ok || l.Auto || !l.IsPct() && l.Px < 0 {
				return gridTrack{}, false
			}
			return gridTrack{trackFn{kind: tAuto}, trackFn{kind: tFit, len: l}}, true
		}
		return gridTrack{}, false
	}
	b, ok := parseBreadth(v, u, true)
	if !ok {
		return gridTrack{}, false
	}
	if b.kind == tFr {
		return gridTrack{trackFn{kind: tAuto}, b}, true
	}
	return gridTrack{b, b}, true
}

// fixed tells that a track has a fixed size: a length as its minimum or
// as its maximum (with a minimum that is not flexible).
func (t gridTrack) fixed() bool {
	return t.min.kind == tLen || t.max.kind == tLen
}

// parseNames parses the line names between brackets from toks[i], which
// is "[". It returns the names and the index after "]".
func parseNames(toks []string, i int) ([]string, int, bool) {
	var names []string
	for i++; i < len(toks); i++ {
		if toks[i] == "]" {
			return names, i + 1, true
		}
		if !isGridIdent(toks[i]) {
			return nil, 0, false
		}
		names = append(names, toks[i])
	}
	return nil, 0, false
}

// parseTrackEntries parses a list of line names and track sizes, with
// repeat() when rep is set.
func parseTrackEntries(toks []string, u css.Units, rep bool) ([]trackEntry, bool) {
	var out []trackEntry
	lastNames := false
	for i := 0; i < len(toks); {
		t := toks[i]
		if t == "[" {
			names, j, ok := parseNames(toks, i)
			if !ok || lastNames {
				return nil, false
			}
			out = append(out, trackEntry{names: names})
			lastNames = true
			i = j
			continue
		}
		lastNames = false
		if name, args, ok := css.Func(t); ok && name == "repeat" && rep {
			p := css.SplitTop(args, ',')
			if len(p) != 2 {
				return nil, false
			}
			cnt := strings.ToLower(strings.TrimSpace(p[0]))
			inner, ok := parseTrackEntries(gridTokens(p[1]), u, false)
			if !ok {
				return nil, false
			}
			tracks := 0
			for _, e := range inner {
				if e.track != nil {
					tracks++
				}
			}
			if tracks == 0 {
				return nil, false
			}
			if cnt == "auto-fill" || cnt == "auto-fit" {
				for _, e := range inner {
					if e.track != nil && !e.track.fixed() || e.track != nil && e.track.min.kind == tFr {
						return nil, false
					}
				}
				out = append(out, trackEntry{auto: &autoRepeat{fit: cnt == "auto-fit", entries: inner}})
			} else {
				n, ok := css.Integer(cnt)
				if !ok || n < 1 {
					return nil, false
				}
				n = min(n, 10000)
				for range n {
					out = append(out, inner...)
				}
			}
			i++
			continue
		}
		ts, ok := parseTrackSize(t, u)
		if !ok {
			return nil, false
		}
		out = append(out, trackEntry{track: &ts})
		i++
	}
	// Names next to each other in repeat() join the names around it.
	merged := out[:0:0]
	for _, e := range out {
		if e.names != nil && len(merged) > 0 && merged[len(merged)-1].names != nil {
			last := &merged[len(merged)-1]
			last.names = append(append([]string(nil), last.names...), e.names...)
			continue
		}
		merged = append(merged, e)
	}
	return merged, true
}

// parseTrackList parses grid-template-columns or grid-template-rows.
func parseTrackList(v string, u css.Units) (trackList, bool) {
	v = strings.TrimSpace(v)
	lv := strings.ToLower(v)
	if lv == "none" || v == "" {
		return trackList{}, v != ""
	}
	toks := gridTokens(v)
	if strings.ToLower(toks[0]) == "subgrid" {
		// subgrid with line names: the tracks are those of the parent.
		tl := trackList{subgrid: true, fillAt: -1}
		for i := 1; i < len(toks); {
			if toks[i] == "[" {
				names, j, ok := parseNames(toks, i)
				if !ok {
					return trackList{}, false
				}
				tl.subNames = append(tl.subNames, names)
				i = j
				continue
			}
			if name, args, ok := css.Func(toks[i]); ok && name == "repeat" {
				p := css.SplitTop(args, ',')
				if len(p) != 2 {
					return trackList{}, false
				}
				var lists [][]string
				in := gridTokens(p[1])
				for k := 0; k < len(in); {
					names, j, ok := parseNames(in, k)
					if !ok || in[k] != "[" {
						return trackList{}, false
					}
					lists = append(lists, names)
					k = j
				}
				if len(lists) == 0 {
					return trackList{}, false
				}
				cnt := strings.ToLower(strings.TrimSpace(p[0]))
				if cnt == "auto-fill" {
					if tl.fillAt >= 0 {
						return trackList{}, false
					}
					tl.fillAt, tl.fillNames = len(tl.subNames), lists
				} else {
					n, ok := css.Integer(cnt)
					if !ok || n < 1 {
						return trackList{}, false
					}
					for range min(n, 10000) {
						tl.subNames = append(tl.subNames, lists...)
					}
				}
				i++
				continue
			}
			return trackList{}, false
		}
		return tl, true
	}
	if lv == "masonry" {
		return trackList{}, false
	}
	entries, ok := parseTrackEntries(toks, u, true)
	if !ok {
		return trackList{}, false
	}
	autos, tracks := 0, 0
	for _, e := range entries {
		if e.auto != nil {
			autos++
		}
		if e.track != nil || e.auto != nil {
			tracks++
		}
	}
	if tracks == 0 || autos > 1 {
		return trackList{}, false
	}
	if autos == 1 {
		// With an automatic repetition, the other tracks have fixed sizes.
		for _, e := range entries {
			if e.track != nil && (!e.track.fixed() || e.track.min.kind == tFr) {
				return trackList{}, false
			}
		}
	}
	return trackList{entries: entries}, true
}

// validTrackSizes checks grid-auto-columns or grid-auto-rows: track sizes.
func validTrackSizes(v string, u css.Units) bool {
	_, ok := parseTrackSizes(v, u)
	return ok
}

func parseTrackSizes(v string, u css.Units) ([]gridTrack, bool) {
	toks := gridTokens(v)
	if len(toks) == 0 {
		return nil, false
	}
	var out []gridTrack
	for _, t := range toks {
		ts, ok := parseTrackSize(t, u)
		if !ok {
			return nil, false
		}
		out = append(out, ts)
	}
	return out, true
}

// ---- areas ----

// gridAreas is a parsed grid-template-areas.
type gridAreas struct {
	rows, cols int
	areas      map[string][4]int // row start, column start, row end, column end
}

// parseAreas parses grid-template-areas.
func parseAreas(v string) (gridAreas, bool) {
	ga := gridAreas{areas: map[string][4]int{}}
	if strings.EqualFold(strings.TrimSpace(v), "none") {
		return ga, true
	}
	toks := gridTokens(v)
	if len(toks) == 0 {
		return ga, false
	}
	var grid [][]string
	for _, t := range toks {
		if len(t) < 2 || t[0] != '"' && t[0] != '\'' || t[len(t)-1] != t[0] {
			return ga, false
		}
		cells, ok := areaCells(t[1 : len(t)-1])
		if !ok || len(cells) == 0 || len(grid) > 0 && len(cells) != len(grid[0]) {
			return ga, false
		}
		grid = append(grid, cells)
	}
	ga.rows, ga.cols = len(grid), len(grid[0])
	for r, row := range grid {
		for c, name := range row {
			if name == "." {
				continue
			}
			a, seen := ga.areas[name]
			if !seen {
				ga.areas[name] = [4]int{r, c, r + 1, c + 1}
				continue
			}
			a[0], a[1] = min(a[0], r), min(a[1], c)
			a[2], a[3] = max(a[2], r+1), max(a[3], c+1)
			ga.areas[name] = a
		}
	}
	// The cells of each name must make a rectangle.
	for name, a := range ga.areas {
		for r := a[0]; r < a[2]; r++ {
			for c := a[1]; c < a[3]; c++ {
				if grid[r][c] != name {
					return ga, false
				}
			}
		}
	}
	return ga, true
}

// areaCells splits a string of grid-template-areas into its cells: names
// and "." for the null cells.
func areaCells(s string) ([]string, bool) {
	var out []string
	isName := func(c rune) bool {
		return c == '-' || c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
	}
	rs := []rune(s)
	for i := 0; i < len(rs); {
		c := rs[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f':
			i++
		case c == '.':
			for i < len(rs) && rs[i] == '.' {
				i++
			}
			out = append(out, ".")
		case isName(c):
			j := i
			for j < len(rs) && isName(rs[j]) {
				j++
			}
			out = append(out, string(rs[i:j]))
			i = j
		default:
			return nil, false
		}
	}
	return out, true
}

// parseGridTemplate parses the grid-template shorthand into the values of
// grid-template-rows, -columns and -areas.
func parseGridTemplate(v string, u css.Units) (rows, cols, areas string, ok bool) {
	if strings.EqualFold(strings.TrimSpace(v), "none") {
		return "", "", "", true
	}
	parts := splitSlash(v)
	if len(parts) > 2 {
		return "", "", "", false
	}
	toks := gridTokens(parts[0])
	hasString := false
	for _, t := range toks {
		if t[0] == '"' || t[0] == '\'' {
			hasString = true
		}
	}
	if !hasString {
		if len(parts) != 2 {
			return "", "", "", false
		}
		if _, ok := parseTrackList(parts[0], u); !ok {
			return "", "", "", false
		}
		if _, ok := parseTrackList(parts[1], u); !ok {
			return "", "", "", false
		}
		return parts[0], parts[1], "", true
	}
	// [ <line-names>? <string> <track-size>? <line-names>? ]+
	var rowToks, strs []string
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		switch {
		case t[0] == '"' || t[0] == '\'':
			strs = append(strs, t)
			if i+1 < len(toks) && toks[i+1] != "[" && toks[i+1][0] != '"' && toks[i+1][0] != '\'' {
				if name, _, ok := css.Func(toks[i+1]); ok && name == "repeat" {
					return "", "", "", false
				}
				rowToks = append(rowToks, toks[i+1])
				i++
			} else {
				rowToks = append(rowToks, "auto")
			}
		case t == "[":
			j := i
			for j < len(toks) && toks[j] != "]" {
				j++
			}
			if j == len(toks) {
				return "", "", "", false
			}
			// Names must be next to a string.
			if i > 0 && toks[i-1] == "]" {
				// two sets of names after each other: after one row and
				// before the next.
				if len(rowToks) == 0 {
					return "", "", "", false
				}
			}
			rowToks = append(rowToks, toks[i:j+1]...)
			i = j
		default:
			return "", "", "", false
		}
	}
	rows = strings.Join(rowToks, " ")
	areas = strings.Join(strs, " ")
	if _, ok := parseAreas(areas); !ok {
		return "", "", "", false
	}
	if _, ok := parseTrackList(rows, u); !ok {
		// names after each other merge.
		if _, ok := parseTrackEntriesLoose(rows, u); !ok {
			return "", "", "", false
		}
	}
	if len(parts) == 2 {
		tl, ok := parseTrackList(parts[1], u)
		if !ok {
			return "", "", "", false
		}
		for _, e := range tl.entries {
			if e.auto != nil {
				return "", "", "", false
			}
		}
		if tl.subgrid {
			return "", "", "", false
		}
		cols = parts[1]
	}
	return rows, cols, areas, true
}

// parseTrackEntriesLoose parses track sizes and names where names may
// follow each other, as the rows of grid-template do.
func parseTrackEntriesLoose(v string, u css.Units) ([]trackEntry, bool) {
	toks := gridTokens(v)
	var out []trackEntry
	for i := 0; i < len(toks); {
		if toks[i] == "[" {
			names, j, ok := parseNames(toks, i)
			if !ok {
				return nil, false
			}
			if len(out) > 0 && out[len(out)-1].names != nil {
				out[len(out)-1].names = append(out[len(out)-1].names, names...)
			} else {
				out = append(out, trackEntry{names: names})
			}
			i = j
			continue
		}
		ts, ok := parseTrackSize(toks[i], u)
		if !ok {
			return nil, false
		}
		out = append(out, trackEntry{track: &ts})
		i++
	}
	return out, true
}

// ---- placement ----

// gridPos is a value of grid-row-start and the like.
type gridPos struct {
	auto bool
	span bool
	n    int // the integer, 0 when there is none
	name string
}

// parseGridPos parses a grid line: auto, an integer and a name, or span
// with them.
func parseGridPos(v string) (gridPos, bool) {
	f := strings.Fields(strings.TrimSpace(v))
	if len(f) == 1 && strings.EqualFold(f[0], "auto") {
		return gridPos{auto: true}, true
	}
	if len(f) == 0 || len(f) > 3 {
		return gridPos{}, false
	}
	var p gridPos
	hasN := false
	for i, x := range f {
		switch {
		case strings.EqualFold(x, "span"):
			if p.span || i == 1 && len(f) == 3 {
				return gridPos{}, false
			}
			p.span = true
		case isGridIdent(x):
			if p.name != "" {
				return gridPos{}, false
			}
			p.name = x
		default:
			n, ok := css.Integer(x)
			if !ok || hasN || n == 0 {
				return gridPos{}, false
			}
			p.n, hasN = n, true
		}
	}
	if p.span && p.n < 0 || !hasN && p.name == "" {
		return gridPos{}, false
	}
	return p, true
}
