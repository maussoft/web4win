package engine

import (
	"strings"

	"github.com/maussoft/web4win/internal/css"
)

// MaskLayers holds the mask layer properties as lists, as Backgrounds
// does for backgrounds: layer i takes the i-th value of each list, and a
// shorter list repeats. Origin and Clip hold the geometry boxes, Clip
// also no-clip.
type MaskLayers struct {
	Backgrounds
	Mode      []string // alpha, luminance or match-source
	Composite []string // add, subtract, intersect or exclude
}

// maskLayer is one layer of a mask.
type maskLayer struct {
	bgLayer
	mode, composite string
}

// layers returns the layers, the top one first.
func (m *MaskLayers) layers() []maskLayer {
	n := len(m.Images)
	out := make([]maskLayer, n)
	for i := range out {
		out[i] = maskLayer{
			bgLayer: bgLayer{
				img:    m.Images[i],
				repeat: nth(m.Repeat, i, [2]string{"repeat", "repeat"}),
				pos:    [2]css.Length{nth(m.PosX, i, css.Pct(0)), nth(m.PosY, i, css.Pct(0))},
				size:   nth(m.Size, i, BgSize{W: css.Auto, H: css.Auto}),
				attach: "scroll",
				origin: nth(m.Origin, i, "border-box"),
				clip:   nth(m.Clip, i, "border-box"),
				blend:  "normal",
			},
			mode:      nth(m.Mode, i, "match-source"),
			composite: nth(m.Composite, i, "add"),
		}
	}
	return out
}

func maskModeKW(w string) bool { return w == "alpha" || w == "luminance" || w == "match-source" }

func compositeKW(w string) bool {
	return w == "add" || w == "subtract" || w == "intersect" || w == "exclude"
}

// webkitComposite maps the values of -webkit-mask-composite to those of
// mask-composite.
var webkitComposite = map[string]string{
	"source-over": "add", "source-in": "intersect", "source-out": "subtract", "xor": "exclude",
	"add": "add", "subtract": "subtract", "intersect": "intersect", "exclude": "exclude",
}

// setMaskList sets one of the mask layer longhands, its name without a
// -webkit- prefix.
func (s *Style) setMaskList(prop, v, baseURL string, webkit bool) {
	groups := css.Groups(css.Fields(v))
	var m MaskLayers
	for _, g := range groups {
		if len(g) == 0 {
			return
		}
		one := strings.ToLower(g[0])
		switch prop {
		case "mask-image":
			if len(g) != 1 {
				return
			}
			im, ok := s.parseBgImage(g[0], baseURL)
			if !ok {
				return
			}
			m.Images = append(m.Images, im)
		case "mask-repeat":
			r, ok := parseRepeat(g)
			if !ok {
				return
			}
			m.Repeat = append(m.Repeat, r)
		case "mask-position":
			x, y, ok := s.parseBgPos(g)
			if !ok {
				return
			}
			m.PosX, m.PosY = append(m.PosX, x), append(m.PosY, y)
		case "mask-position-x", "mask-position-y":
			l, ok := s.parseBgPosAxis(g, prop == "mask-position-x")
			if !ok {
				return
			}
			m.PosX = append(m.PosX, l)
		case "mask-size":
			sz, ok := s.parseBgSize(g)
			if !ok {
				return
			}
			m.Size = append(m.Size, sz)
		case "mask-origin", "mask-clip":
			if webkit && (one == "border" || one == "padding" || one == "content") {
				one += "-box"
			}
			if len(g) != 1 || !(clipBoxKW(one) && one != "half-border-box" || prop == "mask-clip" && one == "no-clip") {
				return
			}
			if prop == "mask-origin" {
				m.Origin = append(m.Origin, one)
			} else {
				m.Clip = append(m.Clip, one)
			}
		case "mask-mode":
			if len(g) != 1 || !maskModeKW(one) {
				return
			}
			m.Mode = append(m.Mode, one)
		case "mask-composite":
			c := one
			if webkit {
				c = webkitComposite[one]
			}
			if len(g) != 1 || !compositeKW(c) {
				return
			}
			m.Composite = append(m.Composite, c)
		default:
			return
		}
	}
	switch prop {
	case "mask-image":
		s.Masks.Images = m.Images
	case "mask-repeat":
		s.Masks.Repeat = m.Repeat
	case "mask-position":
		s.Masks.PosX, s.Masks.PosY = m.PosX, m.PosY
	case "mask-position-x":
		s.Masks.PosX = m.PosX
	case "mask-position-y":
		s.Masks.PosY = m.PosX
	case "mask-size":
		s.Masks.Size = m.Size
	case "mask-origin":
		s.Masks.Origin = m.Origin
	case "mask-clip":
		s.Masks.Clip = m.Clip
	case "mask-mode":
		s.Masks.Mode = m.Mode
	case "mask-composite":
		s.Masks.Composite = m.Composite
	}
	s.Mask = s.Masks.hasImage()
}

// setMask sets the mask shorthand. A declaration that is not valid is
// ignored.
func (s *Style) setMask(v, baseURL string) {
	if !validMask(strings.ToLower(v), false) {
		return
	}
	var m MaskLayers
	for _, g := range css.Groups(css.Fields(v)) {
		if len(g) == 0 {
			return
		}
		l := maskLayer{bgLayer: bgLayer{repeat: [2]string{"repeat", "repeat"}, pos: [2]css.Length{css.Pct(0), css.Pct(0)},
			size: BgSize{W: css.Auto, H: css.Auto}}, mode: "match-source", composite: "add"}
		var haveImg, haveRep, havePos, haveMode, haveComp bool
		var boxes []string
		for i := 0; i < len(g); {
			w := g[i]
			lw := strings.ToLower(w)
			switch {
			case !haveImg && (lw == "none" || strings.Contains(lw, "(") && !strings.HasPrefix(lw, "calc(")):
				im, ok := s.parseBgImage(w, baseURL)
				if !ok {
					return
				}
				l.img, haveImg = im, true
			case lw == "repeat-x" || lw == "repeat-y" || isRepeatKW(lw):
				if haveRep {
					return
				}
				n := 1
				if isRepeatKW(lw) && i+1 < len(g) && isRepeatKW(strings.ToLower(g[i+1])) {
					n = 2
				}
				r, ok := parseRepeat(g[i : i+n])
				if !ok {
					return
				}
				l.repeat, haveRep = r, true
				i += n
				continue
			case clipBoxKW(lw) && lw != "half-border-box" || lw == "no-clip":
				if len(boxes) == 2 {
					return
				}
				boxes = append(boxes, lw)
			case maskModeKW(lw):
				if haveMode {
					return
				}
				l.mode, haveMode = lw, true
			case compositeKW(lw):
				if haveComp {
					return
				}
				l.composite, haveComp = lw, true
			case posKeyword(lw) != "" || s.isLengthPct(lw):
				if havePos {
					return
				}
				j := i
				for j < len(g) && (posKeyword(g[j]) != "" || s.isLengthPct(g[j])) {
					j++
				}
				x, y, ok := s.parseBgPos(g[i:j])
				if !ok {
					return
				}
				l.pos, havePos = [2]css.Length{x, y}, true
				i = j
				if i < len(g) && g[i] == "/" {
					k := i + 1
					for k < len(g) && k < i+3 && (s.isLengthPct(g[k]) || strings.EqualFold(g[k], "auto") || k == i+1 && (strings.EqualFold(g[k], "cover") || strings.EqualFold(g[k], "contain"))) {
						k++
						if strings.EqualFold(g[k-1], "cover") || strings.EqualFold(g[k-1], "contain") {
							break
						}
					}
					sz, ok := s.parseBgSize(g[i+1 : k])
					if !ok {
						return
					}
					l.size = sz
					i = k
				}
				continue
			default:
				return
			}
			i++
		}
		// One box is the origin and the clip; no-clip only the clip.
		l.origin, l.clip = "border-box", "border-box"
		switch len(boxes) {
		case 1:
			if boxes[0] == "no-clip" {
				l.clip = "no-clip"
			} else {
				l.origin, l.clip = boxes[0], boxes[0]
			}
		case 2:
			if boxes[0] == "no-clip" {
				return
			}
			l.origin, l.clip = boxes[0], boxes[1]
		}
		m.Images = append(m.Images, l.img)
		m.Repeat = append(m.Repeat, l.repeat)
		m.PosX, m.PosY = append(m.PosX, l.pos[0]), append(m.PosY, l.pos[1])
		m.Size = append(m.Size, l.size)
		m.Origin = append(m.Origin, l.origin)
		m.Clip = append(m.Clip, l.clip)
		m.Mode = append(m.Mode, l.mode)
		m.Composite = append(m.Composite, l.composite)
	}
	s.Masks = m
	s.Mask = m.hasImage()
}
