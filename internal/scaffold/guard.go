package scaffold

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// guardModel returns the user model of a guard: the "model" option of the
// guard's provider in the "auth" configuration, as the source framework's
// make:policy reads it. guard "" is the default guard. The generators do
// not boot the application, so the configuration is read from the source
// of the config directory (see authConfig), over the framework's default
// one: the "web" guard, the "users" provider and the User model.
//
// defined is false when the configuration has no such guard. model is ""
// when the guard's provider has no model (a "database" provider).
func (t Target) guardModel(guard string) (model string, defined bool) {
	cfg := t.authConfig()
	section := func(name string, def map[string]any) map[string]any {
		if m, ok := cfg[name].(map[string]any); ok {
			return m
		}
		return def
	}
	str := func(m map[string]any, keys ...string) string {
		for i, k := range keys {
			if i == len(keys)-1 {
				s, _ := m[k].(string)
				return s
			}
			next, ok := m[k].(map[string]any)
			if !ok {
				return ""
			}
			m = next
		}
		return ""
	}
	// A guards or providers map in the application replaces the default
	// one, as when the configuration is loaded.
	guards := section("guards", map[string]any{"web": map[string]any{"driver": "session", "provider": "users"}})
	providers := section("providers", map[string]any{"users": map[string]any{"driver": "strata", "model": "User"}})
	if guard == "" {
		if guard = str(cfg, "defaults", "guard"); guard == "" {
			guard = "web"
		}
	}
	g, ok := guards[guard].(map[string]any)
	if !ok {
		return "", false
	}
	provider := str(g, "provider")
	if provider == "" {
		if provider = str(cfg, "defaults", "provider"); provider == "" {
			provider = "users"
		}
	}
	return str(providers, provider, "model"), true
}

// authConfig returns what the Go files of the config directory set in the
// "auth" configuration section with string keys and literal values:
//
//	r.Set("auth", map[string]any{"guards": map[string]any{…}})
//	r.Set("auth.guards.admin", map[string]any{"driver": "session", "provider": "admins"})
//
// Values that are computed (a variable, a function call, env) are not
// seen.
func (t Target) authConfig() map[string]any {
	out := map[string]any{}
	dir := t.Path("config")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, e.Name()), nil, parser.SkipObjectResolution)
		if err != nil {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) != 2 {
				return true
			}
			if sel, ok := call.Fun.(*ast.SelectorExpr); !ok || sel.Sel.Name != "Set" {
				return true
			}
			key, ok := stringLit(call.Args[0])
			if !ok || (key != "auth" && !strings.HasPrefix(key, "auth.")) {
				return true
			}
			val, ok := literalValue(call.Args[1])
			if !ok {
				return true
			}
			setPath(out, strings.Split(key, ".")[1:], val)
			return true
		})
	}
	return out
}

// setPath sets val at the dotted path in m; an empty path merges a map
// into m.
func setPath(m map[string]any, keys []string, val any) {
	if len(keys) == 0 {
		if vm, ok := val.(map[string]any); ok {
			for k, v := range vm {
				m[k] = v
			}
		}
		return
	}
	for _, k := range keys[:len(keys)-1] {
		next, ok := m[k].(map[string]any)
		if !ok {
			next = map[string]any{}
			m[k] = next
		}
		m = next
	}
	m[keys[len(keys)-1]] = val
}

// stringLit returns the value of a string literal.
func stringLit(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	return s, err == nil
}

// literalValue returns a string literal, or a map literal with string
// keys as a map of the entries that are themselves literal.
func literalValue(e ast.Expr) (any, bool) {
	if s, ok := stringLit(e); ok {
		return s, true
	}
	lit, ok := e.(*ast.CompositeLit)
	if !ok {
		return nil, false
	}
	m := map[string]any{}
	for _, el := range lit.Elts {
		kv, ok := el.(*ast.KeyValueExpr)
		if !ok {
			return nil, false // not a map
		}
		k, ok := stringLit(kv.Key)
		if !ok {
			continue
		}
		if v, ok := literalValue(kv.Value); ok {
			m[k] = v
		}
	}
	return m, true
}
