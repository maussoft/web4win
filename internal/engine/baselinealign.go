package engine

import "github.com/maussoft/web4win/internal/css"

// setBaselineAlign sets alignment-baseline or baseline-shift, the
// longhands of vertical-align (CSS Inline Layout 3, 4.2 and 4.3), and the
// vertical-align that they make: the shift, else the baseline.
func (s *Style) setBaselineAlign(prop, v string) {
	if prop == "alignment-baseline" {
		switch v {
		case "baseline", "alphabetic":
			s.alignBase = ""
		case "text-top", "text-bottom", "middle":
			s.alignBase = v
		case "central", "ideographic", "mathematical":
			// Not drawn differently from the baseline yet.
			s.alignBase = ""
		default:
			return
		}
	} else {
		switch v {
		case "sub", "super", "top", "center", "bottom":
			s.baseShift = v
		default:
			l, ok := css.ParseLength(v, s.units())
			if !ok || l.Auto {
				return
			}
			if l.IsPct() {
				l = css.Px(l.Resolve(s.lineHeightPx(s.FontSize * 1.2)))
			}
			s.baseShift, s.shiftLen = "length", l
			if l.Px == 0 {
				s.baseShift = ""
			}
		}
	}
	switch {
	case s.baseShift != "":
		s.VAlign, s.VAlignLen = s.baseShift, s.shiftLen
	case s.alignBase != "":
		s.VAlign = s.alignBase
	default:
		s.VAlign = "baseline"
	}
}
