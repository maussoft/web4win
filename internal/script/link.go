package script

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/tdewolff/parse/v2"
	"github.com/tdewolff/parse/v2/js"
)

// Linking checks what modules import against what the modules they import
// export, as the module records of ECMAScript do when they are linked:
// esbuild, which makes the code that runs, would let a missing export be
// undefined.

// modImport is a binding that a module imports, or exports from another:
// the specifier of the module and the name it exports, "*" for its
// namespace.
type modImport struct {
	spec, name string
}

// modExports is what a module imports and exports, by its source.
type modExports struct {
	local    map[string]bool      // the names it exports of its own
	indirect map[string]modImport // the names it exports of others
	star     []string             // the specifiers of export * from
	imports  []modImport          // the bindings it imports
}

// parseExports reads the imports and exports of the source of a module;
// nil when it does not parse here, and then it is not checked. An import
// attribute other than type is a SyntaxError of the module, which comes
// before the errors of its specifiers.
func parseExports(src string) (*modExports, error) {
	ast, err := js.Parse(parse.NewInputString(src), js.Options{})
	if err != nil {
		return nil, nil
	}
	for _, s := range ast.BlockStmt.List {
		var attrs []js.ImportAttribute
		switch x := s.(type) {
		case *js.ImportStmt:
			attrs = x.Attributes
		case *js.ExportStmt:
			attrs = x.Attributes
		}
		for _, a := range attrs {
			if k := exportName(a.Key); k != "type" {
				return nil, &moduleError{"SyntaxError", fmt.Sprintf("the import attribute %q is not supported", k)}
			}
		}
	}
	e := &modExports{local: map[string]bool{}, indirect: map[string]modImport{}}
	imported := map[string]modImport{} // the local names of imports
	for _, s := range ast.BlockStmt.List {
		x, ok := s.(*js.ImportStmt)
		if !ok {
			continue
		}
		spec, ok := jsString(x.Module)
		if !ok {
			return nil, nil
		}
		if x.Default != nil {
			imp := modImport{spec, "default"}
			e.imports = append(e.imports, imp)
			imported[string(x.Default)] = imp
		}
		for _, a := range x.List {
			name := string(a.Binding)
			if a.Name != nil {
				name = string(a.Name)
			}
			if name == "*" {
				imported[string(a.Binding)] = modImport{spec, "*"}
				continue
			}
			if n, ok := jsString(a.Name); ok && len(a.Name) > 0 && (a.Name[0] == '"' || a.Name[0] == '\'') {
				name = n
			}
			imp := modImport{spec, name}
			e.imports = append(e.imports, imp)
			imported[string(a.Binding)] = imp
		}
	}
	for _, s := range ast.BlockStmt.List {
		x, ok := s.(*js.ExportStmt)
		if !ok {
			continue
		}
		switch {
		case x.Default:
			e.local["default"] = true
		case x.Decl != nil:
			for _, n := range declNames(x.Decl) {
				e.local[n] = true
			}
		case x.Module != nil:
			spec, ok := jsString(x.Module)
			if !ok {
				return nil, nil
			}
			for _, a := range x.List {
				exported := exportName(a.Binding)
				switch {
				case exported == "*" && a.Name == nil:
					e.star = append(e.star, spec)
				case a.Name == nil:
					e.indirect[exported] = modImport{spec, exported}
				default:
					e.indirect[exported] = modImport{spec, exportName(a.Name)}
				}
			}
		default:
			for _, a := range x.List {
				local := string(a.Binding)
				if a.Name != nil {
					local = string(a.Name)
				}
				exported := exportName(a.Binding)
				if imp, ok := imported[local]; ok && imp.name != "*" {
					e.indirect[exported] = imp
				} else {
					e.local[exported] = true
				}
			}
		}
	}
	return e, nil
}

// exportName is the name of an export, which may be a string literal.
func exportName(b []byte) string {
	if s, ok := jsString(b); ok && len(b) > 0 && (b[0] == '"' || b[0] == '\'') {
		return s
	}
	return string(b)
}

// jsString is the value of a string literal of JavaScript.
func jsString(b []byte) (string, bool) {
	if len(b) < 2 || (b[0] != '"' && b[0] != '\'') || b[len(b)-1] != b[0] {
		return string(b), false
	}
	body := string(b[1 : len(b)-1])
	if !strings.Contains(body, "\\") {
		return body, true
	}
	if b[0] == '\'' {
		body = strings.ReplaceAll(strings.ReplaceAll(body, "\\'", "'"), "\"", "\\\"")
	}
	var s string
	if err := json.Unmarshal([]byte("\""+body+"\""), &s); err != nil {
		return "", false
	}
	return s, true
}

// declNames are the names that a declaration binds.
func declNames(d js.IExpr) []string {
	var names []string
	var bind func(b js.IBinding)
	bind = func(b js.IBinding) {
		switch x := b.(type) {
		case *js.Var:
			names = append(names, string(x.Data))
		case *js.BindingArray:
			for _, el := range x.List {
				if el.Binding != nil {
					bind(el.Binding)
				}
			}
			if x.Rest != nil {
				bind(x.Rest)
			}
		case *js.BindingObject:
			for _, it := range x.List {
				if it.Value.Binding != nil {
					bind(it.Value.Binding)
				}
			}
			if x.Rest != nil {
				bind(x.Rest)
			}
		}
	}
	switch x := d.(type) {
	case *js.VarDecl:
		for _, el := range x.List {
			if el.Binding != nil {
				bind(el.Binding)
			}
		}
	case *js.FuncDecl:
		if x.Name != nil {
			names = append(names, string(x.Name.Data))
		}
	case *js.ClassDecl:
		if x.Name != nil {
			names = append(names, string(x.Name.Data))
		}
	}
	return names
}

// depOf is the module that m imports by a specifier.
func (m *module) depOf(spec string) *module {
	key, ok := m.specKeys[spec]
	if !ok {
		return nil
	}
	for i, d := range m.deps {
		if d.key() == key && i < len(m.depMods) {
			return m.depMods[i]
		}
	}
	return nil
}

// The results of resolving an export: a binding of a module, none, or
// more than one through export * from.
type resolved struct {
	m         *module
	name      string
	ambiguous bool
}

// resolveExport finds the binding that a module exports as name, as
// ResolveExport of ECMAScript does; nil when there is none.
func resolveExport(m *module, name string, seen map[modImportKey]bool) *resolved {
	if m == nil {
		return nil
	}
	k := modImportKey{m, name}
	if seen[k] {
		return nil // a cycle
	}
	seen[k] = true
	e := m.exports
	if m.typ != "" {
		if name == "default" {
			return &resolved{m: m, name: name}
		}
		return nil
	}
	if e == nil {
		return &resolved{m: m, name: name} // not known, taken as there
	}
	if e.local[name] {
		return &resolved{m: m, name: name}
	}
	if imp, ok := e.indirect[name]; ok {
		if imp.name == "*" {
			return &resolved{m: m.depOf(imp.spec), name: "*namespace*"}
		}
		return resolveExport(m.depOf(imp.spec), imp.name, seen)
	}
	if name == "default" {
		return nil
	}
	var found *resolved
	for _, spec := range e.star {
		r := resolveExport(m.depOf(spec), name, seen)
		if r == nil {
			continue
		}
		if r.ambiguous {
			return r
		}
		if found == nil {
			found = r
		} else if found.m != r.m || found.name != r.name {
			return &resolved{ambiguous: true}
		}
	}
	return found
}

type modImportKey struct {
	m    *module
	name string
}

// linkErr checks the imports and indirect exports of the modules of a
// graph, in the order they are linked; it returns the message of the
// SyntaxError of the first that does not resolve, or "".
func (p *Page) linkErr(root *module) string {
	seen := map[*module]bool{}
	var walk func(m *module) string
	walk = func(m *module) string {
		if seen[m] {
			return ""
		}
		seen[m] = true
		for _, d := range m.depMods {
			if msg := walk(d); msg != "" {
				return msg
			}
		}
		e := m.exports
		if e == nil || m.typ != "" {
			return ""
		}
		check := func(imp modImport) string {
			if imp.name == "*" {
				return ""
			}
			dep := m.depOf(imp.spec)
			if dep == nil {
				return ""
			}
			r := resolveExport(dep, imp.name, map[modImportKey]bool{})
			if r == nil {
				return fmt.Sprintf("The requested module '%s' does not provide an export named '%s'", imp.spec, imp.name)
			}
			if r.ambiguous {
				return fmt.Sprintf("The requested module '%s' contains conflicting star exports for name '%s'", imp.spec, imp.name)
			}
			return ""
		}
		for _, imp := range e.imports {
			if msg := check(imp); msg != "" {
				return msg
			}
		}
		for _, imp := range e.indirect {
			if msg := check(imp); msg != "" {
				return msg
			}
		}
		return ""
	}
	return walk(root)
}
