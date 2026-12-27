package script

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/evanw/esbuild/pkg/api"
	"github.com/tdewolff/parse/v2"
	"github.com/tdewolff/parse/v2/js"
)

// unsupported is the syntax that goja does not have, which esbuild
// lowers.
var unsupported = map[string]bool{
	"async-generator":      false,
	"decorators":           false,
	"using":                false,
	"regexp-match-indices": false,
	"regexp-set-notation":  false,
}

// modDep is a static import of a module: its URL and the type of its
// import attributes: "" for JavaScript, json, css or text.
type modDep struct {
	url string
	typ string
}

// key is how the page knows the module.
func (d modDep) key() string {
	if d.typ != "" {
		return d.typ + ":" + d.url
	}
	return d.url
}

// moduleTypes are the types of modules that import attributes can ask for.
var moduleTypes = map[string]bool{"json": true, "css": true, "text": true}

// moduleError is why a module cannot be linked: the name of the error
// that is reported, a SyntaxError or a TypeError, and its message.
type moduleError struct {
	name, msg string
}

func (e *moduleError) Error() string { return e.name + ": " + e.msg }

// importAttributes checks the attributes of an import, in the order of
// the errors HTML gives: keys that are not type are a SyntaxError, a
// type that is not known a TypeError.
func importAttributes(with map[string]string) (string, error) {
	keys := make([]string, 0, len(with))
	for k := range with {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if k != "type" {
			return "", &moduleError{"SyntaxError", fmt.Sprintf("the import attribute %q is not supported", k)}
		}
	}
	t, ok := with["type"]
	if !ok {
		return "", nil
	}
	if !moduleTypes[t] {
		return "", &moduleError{"TypeError", fmt.Sprintf("the module type %q is not supported", t)}
	}
	return t, nil
}

// The helpers of esbuild that the page replaces: the one that makes a
// namespace of an import, as the page gives its own namespaces, and the
// one that adds the exports of the module, which then go in its namespace
// at once, for the modules that import it in a cycle.
const (
	toESMHelper  = "var __toESM = "
	exportHelper = "var __export = "
)

// transformModule turns the source of a module into the body of a function
// that goja runs: (__w4w_meta, __w4w_dep, __w4w_toESM, __w4w_done). It
// asks __w4w_dep for the namespaces of the modules it imports, and gives
// its own to __w4w_done at the end. Syntax that goja lacks is lowered.
func transformModule(src, u string, im *importMap) (string, []modDep, map[string]string, error) {
	// Dynamic imports and require calls go first, so that esbuild does not
	// look for what they name in the files of the computer.
	src, err := lower(src, u, true)
	if err != nil {
		return "", nil, nil, err
	}
	var deps []modDep
	specKeys := map[string]string{} // the keys of the modules of specifiers
	seen := map[string]bool{}
	var resolveErr error
	r := api.Build(api.BuildOptions{
		EntryPoints: []string{"entry"},
		Bundle:      true,
		Format:      api.FormatESModule,
		Target:      api.ESNext,
		Platform:    api.PlatformNeutral,
		Supported:   unsupported,
		Define:      map[string]string{"import.meta": "__w4w_meta"},
		LogLevel:    api.LogLevelSilent,
		Charset:     api.CharsetUTF8,
		Plugins: []api.Plugin{{Name: "page", Setup: func(b api.PluginBuild) {
			b.OnResolve(api.OnResolveOptions{Filter: ".*"}, func(a api.OnResolveArgs) (api.OnResolveResult, error) {
				switch {
				case a.Kind == api.ResolveEntryPoint:
					return api.OnResolveResult{Path: "entry", Namespace: "w4w-entry"}, nil
				case a.Namespace == "w4w-entry":
					return api.OnResolveResult{Path: "self.mjs", Namespace: "w4w-self"}, nil
				case a.Kind != api.ResolveJSImportStatement:
					// Dynamic imports and require calls stay as they are.
					return api.OnResolveResult{Path: a.Path, External: true}, nil
				}
				typ, err := importAttributes(a.With)
				var to string
				var me *moduleError
				if err == nil || errors.As(err, &me) && me.name == "TypeError" {
					// The specifier counts before the type.
					var rerr error
					if to, rerr = im.resolve(a.Path, u); rerr != nil {
						err = &moduleError{"TypeError", rerr.Error()}
					}
				}
				if err != nil {
					if resolveErr == nil {
						resolveErr = err
					}
					return api.OnResolveResult{}, err
				}
				d := modDep{url: to, typ: typ}
				specKeys[a.Path] = d.key()
				if !seen[d.key()] {
					seen[d.key()] = true
					deps = append(deps, d)
				}
				return api.OnResolveResult{Path: d.key(), Namespace: "w4w-dep"}, nil
			})
			b.OnLoad(api.OnLoadOptions{Filter: ".*", Namespace: "w4w-entry"}, func(api.OnLoadArgs) (api.OnLoadResult, error) {
				s := "import * as ns from 'self'; __w4w_done(ns);"
				return api.OnLoadResult{Contents: &s, Loader: api.LoaderJS}, nil
			})
			b.OnLoad(api.OnLoadOptions{Filter: ".*", Namespace: "w4w-self"}, func(api.OnLoadArgs) (api.OnLoadResult, error) {
				return api.OnLoadResult{Contents: &src, Loader: api.LoaderJS}, nil
			})
			b.OnLoad(api.OnLoadOptions{Filter: ".*", Namespace: "w4w-dep"}, func(a api.OnLoadArgs) (api.OnLoadResult, error) {
				q, _ := json.Marshal(a.Path)
				s := "module.exports = __w4w_dep(" + string(q) + ");"
				return api.OnLoadResult{Contents: &s, Loader: api.LoaderJS}, nil
			})
		}}},
	})
	if resolveErr != nil {
		return "", nil, nil, resolveErr
	}
	if len(r.Errors) > 0 {
		return "", nil, nil, buildError(r.Errors)
	}
	if len(r.OutputFiles) == 0 {
		return "", nil, nil, errors.New("no output")
	}
	out := string(r.OutputFiles[0].Contents)
	out = strings.Replace(out, toESMHelper, toESMHelper+"__w4w_toESM, __w4w_unused = ", 1)
	out = strings.Replace(out, exportHelper, exportHelper+`(target, all) => {
  for (var name in all) Object.defineProperty(target, name, { get: all[name], enumerable: true });
  __w4w_done(target);
}, __w4w_unused2 = `, 1)
	return out, deps, specKeys, nil
}

// lowerScript lowers the syntax of a classic script that goja lacks, and
// its dynamic imports.
func lowerScript(src, base string) (string, error) {
	return lower(src, base, false)
}

func lower(src, base string, module bool) (string, error) {
	opts := api.TransformOptions{
		Loader:    api.LoaderJS,
		Target:    api.ESNext,
		Supported: unsupported,
		LogLevel:  api.LogLevelSilent,
		Charset:   api.CharsetUTF8,
	}
	if module {
		// A module has no require: it stays undefined.
		opts.Define = map[string]string{"require": "__w4w_require"}
	}
	r := api.Transform(src, opts)
	if len(r.Errors) > 0 {
		return "", buildError(r.Errors)
	}
	return rewriteImports(string(r.Code), base), nil
}

func buildError(msgs []api.Message) error {
	m := msgs[0]
	if m.Location != nil {
		return &moduleError{"SyntaxError", fmt.Sprintf("%s at %d:%d", m.Text, m.Location.Line, m.Location.Column)}
	}
	return &moduleError{"SyntaxError", m.Text}
}

// rewriteImports turns import(x) into __w4w_import(base, x), which goja
// parses.
func rewriteImports(code, base string) string {
	if !strings.Contains(code, "import(") {
		return code
	}
	q, _ := json.Marshal(base)
	type tok struct {
		tt  js.TokenType
		pos int
	}
	l := js.NewLexer(parse.NewInputString(code))
	var toks []tok
	pos := 0
	// A keyword after a dot is a name.
	var prev, before js.TokenType = js.SemicolonToken, js.SemicolonToken
	for {
		tt, data := l.Next()
		if tt == js.ErrorToken {
			if l.Err() != nil && pos < len(code) {
				return code // leave it to the parser to report
			}
			break
		}
		if (tt == js.DivToken || tt == js.DivEqToken) && regexpCan(prev) && before != js.DotToken && before != js.OptChainToken {
			tt, data = l.RegExp()
			if tt == js.ErrorToken {
				return code
			}
		}
		switch tt {
		case js.WhitespaceToken, js.LineTerminatorToken, js.CommentToken, js.CommentLineTerminatorToken:
		default:
			toks = append(toks, tok{tt, pos})
			before, prev = prev, tt
		}
		pos += len(data)
	}
	var b strings.Builder
	last := 0
	for i, t := range toks {
		if t.tt != js.ImportToken || i+1 >= len(toks) || toks[i+1].tt != js.OpenParenToken {
			continue
		}
		if i > 0 && (toks[i-1].tt == js.DotToken || toks[i-1].tt == js.OptChainToken) {
			continue // a method named import
		}
		// A method definition has a body after its parameters.
		depth, j := 0, i+1
		for ; j < len(toks); j++ {
			if toks[j].tt == js.OpenParenToken {
				depth++
			} else if toks[j].tt == js.CloseParenToken {
				depth--
				if depth == 0 {
					break
				}
			}
		}
		if j+1 < len(toks) && toks[j+1].tt == js.OpenBraceToken {
			continue
		}
		b.WriteString(code[last:t.pos])
		b.WriteString("__w4w_import(")
		b.Write(q)
		b.WriteString(", ")
		last = toks[i+1].pos + 1
	}
	if last == 0 {
		return code
	}
	b.WriteString(code[last:])
	return b.String()
}

// regexpCan reports whether a / after a token starts a regular expression.
func regexpCan(prev js.TokenType) bool {
	switch prev {
	case js.IdentifierToken, js.PrivateIdentifierToken, js.StringToken, js.TemplateToken, js.TemplateEndToken,
		js.CloseParenToken, js.CloseBracketToken, js.ThisToken, js.SuperToken, js.NullToken, js.TrueToken, js.FalseToken,
		js.DecimalToken, js.BinaryToken, js.OctalToken, js.HexadecimalToken, js.IntegerToken, js.RegExpToken,
		js.IncrToken, js.DecrToken:
		return false
	}
	return true
}

// importMap maps the specifiers of imports to URLs. It is not changed once
// made; a new one replaces it.
type importMap struct {
	imports map[string]string
	scopes  []mapScope // longest prefix first
}

type mapScope struct {
	prefix  string
	imports map[string]string
}

// merge returns the map with the import map in text added, whose URLs are
// relative to base. What the map has stays.
func (m *importMap) merge(text, base string) (*importMap, error) {
	var raw struct {
		Imports map[string]any            `json:"imports"`
		Scopes  map[string]map[string]any `json:"scopes"`
	}
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return m, err
	}
	out := &importMap{imports: map[string]string{}}
	if m != nil {
		for k, v := range m.imports {
			out.imports[k] = v
		}
		out.scopes = append(out.scopes, m.scopes...)
	}
	normal := func(list map[string]any, into map[string]string) {
		for k, v := range list {
			key := k
			if u := urlLike(k, base); u != "" {
				key = u
			}
			if _, ok := into[key]; ok {
				continue
			}
			s, ok := v.(string)
			if !ok {
				into[key] = "" // blocked
				continue
			}
			u := urlLike(s, base)
			if strings.HasSuffix(key, "/") && !strings.HasSuffix(u, "/") {
				u = ""
			}
			into[key] = u
		}
	}
	normal(raw.Imports, out.imports)
	for p, list := range raw.Scopes {
		prefix := absURL(p, base)
		if prefix == "" {
			continue
		}
		sc := mapScope{prefix: prefix, imports: map[string]string{}}
		for i, have := range out.scopes {
			if have.prefix == prefix {
				for k, v := range have.imports {
					sc.imports[k] = v
				}
				out.scopes = append(out.scopes[:i:i], out.scopes[i+1:]...)
				break
			}
		}
		normal(list, sc.imports)
		out.scopes = append(out.scopes, sc)
	}
	sort.SliceStable(out.scopes, func(i, j int) bool { return len(out.scopes[i].prefix) > len(out.scopes[j].prefix) })
	return out, nil
}

// resolve resolves the specifier of an import in a module at base.
func (m *importMap) resolve(spec, base string) (string, error) {
	asURL := urlLike(spec, base)
	normal := spec
	if asURL != "" {
		normal = asURL
	}
	if m != nil {
		for _, sc := range m.scopes {
			if base == sc.prefix || strings.HasSuffix(sc.prefix, "/") && strings.HasPrefix(base, sc.prefix) {
				if u, ok := match(normal, sc.imports); ok {
					if u == "" {
						return "", fmt.Errorf("the import map blocks %q", spec)
					}
					return u, nil
				}
			}
		}
		if u, ok := match(normal, m.imports); ok {
			if u == "" {
				return "", fmt.Errorf("the import map blocks %q", spec)
			}
			return u, nil
		}
	}
	if asURL != "" {
		return asURL, nil
	}
	return "", fmt.Errorf("the specifier %q is not mapped to a URL", spec)
}

// match finds spec in the imports of a map: the key itself, or the
// longest key that ends in / that it starts with.
func match(spec string, imports map[string]string) (string, bool) {
	if u, ok := imports[spec]; ok {
		return u, true
	}
	best := ""
	for k := range imports {
		if strings.HasSuffix(k, "/") && strings.HasPrefix(spec, k) && len(k) > len(best) {
			best = k
		}
	}
	if best == "" {
		return "", false
	}
	to := imports[best]
	if to == "" {
		return "", true
	}
	u := absURL(spec[len(best):], to)
	if u == "" || !strings.HasPrefix(u, to) {
		return "", true
	}
	return u, true
}

// urlLike resolves a specifier that is a URL or a path; for a bare one
// it is "".
func urlLike(spec, base string) string {
	if strings.HasPrefix(spec, "/") || strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../") {
		return absURL(spec, base)
	}
	if u, err := url.Parse(spec); err == nil && u.Scheme != "" && len(u.Scheme) > 1 {
		return u.String()
	}
	return ""
}

// absURL resolves ref against base; "" when it does not resolve.
func absURL(ref, base string) string {
	b, err := url.Parse(base)
	if err != nil {
		return ""
	}
	u, err := b.Parse(ref)
	if err != nil || u.Scheme == "" {
		return ""
	}
	return u.String()
}
