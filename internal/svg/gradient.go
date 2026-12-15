package svg

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	gradientTagRe  = regexp.MustCompile(`<(?:linear|radial)Gradient\b(?:"[^"]*"|'[^']*'|[^>"'])*>`)
	gradientUserRe = regexp.MustCompile(`\sgradientUnits\s*=\s*["']\s*userSpaceOnUse\s*["']`)
	gradientPctRe  = regexp.MustCompile(`(\s(?:x1|x2|y1|y2|cx|cy|r|fx|fy)\s*=\s*)["']\s*([-+0-9.eE]+)%\s*["']`)
)

// gradientFractions writes the percentages of the gradients in src that
// are measured on the bounding box as fractions of it: those of other
// elements, and of gradients in user space, are of the viewport. What a
// gradient in user space does not say is written out, as oksvg takes it
// for a fraction too.
func gradientFractions(src string) string {
	return gradientTagRe.ReplaceAllStringFunc(src, func(tag string) string {
		if gradientUserRe.MatchString(tag) {
			name := strings.Fields(tag)[0]
			out := name
			for _, d := range [][3]string{{"<linearGradient", "x2", "100%"}, {"<radialGradient", "cx", "50%"}, {"<radialGradient", "cy", "50%"}, {"<radialGradient", "r", "50%"}} {
				if d[0] == name && !regexp.MustCompile(`\s`+d[1]+`\s*=`).MatchString(tag) {
					out += " " + d[1] + `="` + d[2] + `"`
				}
			}
			return out + tag[len(name):]
		}
		return gradientPctRe.ReplaceAllStringFunc(tag, func(m string) string {
			sm := gradientPctRe.FindStringSubmatch(m)
			v, err := strconv.ParseFloat(sm[2], 64)
			if err != nil {
				return m
			}
			return sm[1] + `"` + strconv.FormatFloat(v/100, 'f', -1, 64) + `"`
		})
	})
}
