package engine

import "testing"

// TestShadowPseudos checks ::slotted(), ::part() with exportparts and
// :has-slotted by the width they give the element with id t.
func TestShadowPseudos(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		w         float64
	}{
		{"slotted", `<div id=h><template shadowrootmode=open><style>::slotted(p){width:50px}</style><slot></slot></template><p id=t></p></div>`, 50},
		{"slotted no match", `<div id=h><template shadowrootmode=open><style>::slotted(span){width:50px}</style><slot></slot></template><p id=t></p></div>`, 400},
		{"slotted named slot", `<div id=h><template shadowrootmode=open><style>slot[name=a]::slotted(*){width:50px}</style><slot></slot><slot name=a></slot></template><p id=t slot=a></p></div>`, 50},
		{"slotted not descendant", `<div id=h><template shadowrootmode=open><style>::slotted(p){width:50px}</style><slot></slot></template><div><p id=t></p></div></div>`, 400},
		{"slotted loses to outer", `<style>#t{width:70px}</style><div id=h><template shadowrootmode=open><style>::slotted(#t){width:50px}</style><slot></slot></template><p id=t></p></div>`, 70},
		{"slotted important wins", `<style>#t{width:70px!important}</style><div id=h><template shadowrootmode=open><style>::slotted(p){width:50px!important}</style><slot></slot></template><p id=t></p></div>`, 50},
		{"slotted through slots", `<div id=h><template shadowrootmode=open><div id=i><template shadowrootmode=open><style>::slotted(p){width:50px}</style><slot></slot></template><slot></slot></div></template><p id=t></p></div>`, 50},
		{"host slotted", `<div id=h class=x><template shadowrootmode=open><style>:host(.x) ::slotted(p){width:50px}</style><slot></slot></template><p id=t></p></div>`, 50},
		{"part", `<style>#h::part(a){width:50px}</style><div id=h><template shadowrootmode=open><p id=t part="b a"></p></template></div>`, 50},
		{"part all names", `<style>#h::part(a c){width:50px}</style><div id=h><template shadowrootmode=open><p id=t part="b a"></p></template></div>`, 400},
		{"part wins over inner", `<style>::part(a){width:50px}</style><div id=h><template shadowrootmode=open><style>#t{width:70px}</style><p id=t part=a></p></template></div>`, 50},
		{"part not exported", `<style>::part(a){width:50px}</style><div id=h><template shadowrootmode=open><x-c><template shadowrootmode=open><p id=t part=a></p></template></x-c></template></div>`, 400},
		{"part exported", `<style>::part(b){width:50px}</style><div id=h><template shadowrootmode=open><x-c exportparts="a : b"><template shadowrootmode=open><p id=t part=a></p></template></x-c></template></div>`, 50},
		{"host part", `<div id=h><template shadowrootmode=open><style>:host::part(a){width:50px}</style><p id=t part=a></p></template></div>`, 50},
		{"part state", `<style>::part(a):disabled{width:50px}</style><div id=h><template shadowrootmode=open><input id=t part=a disabled style="display:block;box-sizing:border-box"></template></div>`, 50},
		{"has-slotted", `<div id=h><template shadowrootmode=open><style>slot{display:block}:has-slotted{width:50px}</style><slot id=t></slot></template><p></p></div>`, 50},
		{"has-slotted empty", `<div id=h><template shadowrootmode=open><style>slot{display:block}:has-slotted{width:50px}</style><slot id=t></slot></template></div>`, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := render(t, reset+tc.src)
			if r := border(t, p, "t"); !near(r.W, tc.w) {
				t.Errorf("width %v, want %v", r.W, tc.w)
			}
		})
	}
}

// TestShadowPseudoParse checks which selectors with ::slotted() and
// ::part() are valid.
func TestShadowPseudoParse(t *testing.T) {
	for sel, want := range map[string]bool{
		"::slotted(bar)":                  true,
		"::slotted(:not(foo))":            true,
		"::slotted(*)::before":            true,
		"::slotted()":                     false,
		"::slotted(foo):hover":            false,
		"::slotted(foo bar)":              false,
		"::slotted(foo) + ::slotted(bar)": false,
		":slotted(foo)":                   false,
		"::part(foo bar)":                 true,
		"::part(--foo)":                   true,
		"::part(foo):hover":               true,
		"::part(foo)::before":             true,
		":lang(en)::part(foo)":            true,
		"::part(foo):is(:focus)":          true,
		"::part()":                        false,
		"::part(0)":                       false,
		"::part('foo')":                   false,
		"::part(foo):has(li)":             false,
		"::part(foo) .x":                  false,
		":has-slotted":                    true,
		":has-slotted(div + div)":         true,
	} {
		if got := validSelector(sel); got != want {
			t.Errorf("%s valid: %v, want %v", sel, got, want)
		}
	}
}
