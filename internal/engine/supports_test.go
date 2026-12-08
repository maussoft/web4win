package engine

import (
	"testing"

	"github.com/maussoft/web4win/internal/css"
)

func TestSupports(t *testing.T) {
	for cond, want := range map[string]bool{
		// Values that a fresh style has already.
		"(margin: 0)":                      true,
		"(float: none)":                    true,
		"(z-index: auto)":                  true,
		"(font-family: serif)":             true,
		"(counter-increment: none)":        true,
		"(transform: none)":                true,
		"(display: inline)":                true,
		"(display: grid)":                  true,
		"(display: block flow)":            true,
		"(position: sticky)":               true,
		"(color: red)":                     true,
		"(aspect-ratio: 1 / 1)":            true,
		"(width: calc(10px + 1em))":        true,
		"(color: var(--x))":                true,
		"(margin: inherit)":                true,
		"(all: initial)":                   true,
		"(--anything: { x })":              true,
		"(display: foo)":                   false,
		"(display: block foo)":             false,
		"(width: red)":                     false,
		"(color: 10px)":                    false,
		"(z-index: 1.5)":                   false,
		"(foo: bar)":                       false,
		"(foo: var(--x))":                  false,
		"(all: block)":                     false,
		"(text-transform: foo)":            false,
		"(justify-content: foo)":           false,
		"(cursor: foo)":                    false,
		"(transform: foo(1px))":            false,
		"(contain: foo)":                   false,
		"(content: 12px)":                  false,
		"(break-before: foo)":              false,
		"(gap: 1px 2px 3px)":               false,
		"not (display: foo)":               true,
		"(display: grid) and (color: red)": true,
		"(display: foo) or (color: red)":   true,
		"(display: foo) and (color: red)":  false,
		"selector(a > b)":                  true,
		"selector(a >)":                    false,
		"selector(:foo)":                   false,
		"selector(a, b)":                   false,
		"font-format(woff2)":               true,
		"font-format(svg)":                 false,
		"font-tech(variations)":            true,
		"font-tech(color-svg)":             false,
	} {
		if got := css.Supports(cond); got != want {
			t.Errorf("Supports(%q) = %v, want %v", cond, got, want)
		}
	}
}
