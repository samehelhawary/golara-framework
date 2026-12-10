package compiler

import (
	"go/parser"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

func init() {
	register(
		&Spec{Name: "verbatim", Kind: Block, End: "endverbatim", RawBody: true, KeepNewline: true,
			Emit: func(e *emitter, d *Directive) error {
				e.raw(d.RawPos, d.Raw)
				return nil
			}},
		&Spec{Name: "go", Kind: Block, Args: OptionalArgs, End: "endgo", RawBody: true, BlockWithoutArgs: true, Emit: emitGo},
		&Spec{Name: "php", Kind: Inline, Args: OptionalArgs, Check: func(d *Directive) error {
			return &Error{Pos: d.Pos, Msg: "@php is not supported: write Go statements in @go(…) or @go … @endgo"}
		}},
		&Spec{Name: "unset", Kind: Inline, Args: OptionalArgs, Check: func(d *Directive) error {
			return &Error{Pos: d.Pos, Msg: "@unset is not supported: Go variables cannot be unset"}
		}},
		&Spec{Name: "use", Kind: Inline, Args: RequiredArgs, Check: checkUse},
		&Spec{Name: "props", Kind: Inline, Args: RequiredArgs, TopLevel: true, Check: checkProps},
		&Spec{Name: "bool", Kind: Inline, Args: RequiredArgs, Emit: func(e *emitter, d *Directive) error {
			x, err := e.expr(d.Args, d.ArgsPos, "@bool value")
			if err != nil {
				return err
			}
			e.at(d.Pos)
			e.printf("katana.Bool(w, %s)\n", x)
			return nil
		}},
	)
	ends("endverbatim", "endgo")
}

func emitGo(e *emitter, d *Directive) error {
	src, pos := d.Raw, d.RawPos
	if d.HasArgs {
		src, pos = d.Args, d.ArgsPos
	}
	code, err := e.stmts(src, pos, "statements in @go")
	if err != nil {
		return err
	}
	e.at(pos)
	e.printf("%s\n", code)
	return nil
}

type useArgs struct{ path, alias string }

// unquote strips matching "…", '…' or `…` quotes.
func unquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'' || s[0] == '`') && s[len(s)-1] == s[0] {
		if u, err := strconv.Unquote(s); err == nil {
			return u
		}
		return s[1 : len(s)-1]
	}
	return s
}

// checkUse parses @use("import/path") and @use("import/path", alias).
func checkUse(d *Directive) error {
	parts := splitTop(d.Args)
	if len(parts) > 2 {
		return &Error{Pos: d.Pos, Msg: `@use takes an import path and an optional name: @use("path", name)`}
	}
	u := &useArgs{path: unquote(parts[0])}
	if len(parts) == 2 {
		u.alias = unquote(parts[1])
		if u.alias != "." && !isIdent(u.alias) {
			return &Error{Pos: d.Pos, Msg: "@use: " + strconv.Quote(u.alias) + " is not a Go package name"}
		}
	}
	if u.path == "" || strings.ContainsAny(u.path, " \t\n\\{}") {
		return &Error{Pos: d.Pos, Msg: "@use: " + strconv.Quote(u.path) + " is not a Go import path"}
	}
	d.data = u
	return nil
}

func (e *emitter) addUse(d *Directive) error {
	u := d.data.(*useArgs)
	if have, ok := e.imports[u.path]; ok && have != u.alias {
		return &Error{Pos: d.Pos, Msg: "@use: " + strconv.Quote(u.path) + " is already imported as " + strconv.Quote(have)}
	}
	if u.alias != "" && u.alias != "." {
		if e.aliases == nil {
			e.aliases = map[string]string{}
		}
		if p, ok := e.aliases[u.alias]; ok && p != u.path {
			return &Error{Pos: d.Pos, Msg: "@use: the name " + u.alias + " already stands for " + strconv.Quote(p)}
		}
		e.aliases[u.alias] = u.path
	}
	e.imports[u.path] = u.alias
	return nil
}

var reservedNames = map[string]bool{"w": true, "d": true, "loop": true, "katana": true, "view": true}

// checkProps parses @props(name Type, other Type = default, a, b Type).
func checkProps(d *Directive) error {
	props, err := parseParams(d)
	if err != nil {
		return err
	}
	d.data = props
	return nil
}

// parseParams parses the parameters of @props and @aware: name Type,
// other Type = default, a, b Type.
func parseParams(d *Directive) ([]prop, error) {
	bad := func(msg string) error { return &Error{Pos: d.Pos, Msg: "@" + d.Name + ": " + msg} }
	var props []prop
	var pending []string
	seen := map[string]bool{}
	for _, part := range splitTop(d.Args) {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, bad("empty parameter")
		}
		decl, def := part, ""
		if i := topAssign(part); i >= 0 {
			decl, def = strings.TrimSpace(part[:i]), strings.TrimSpace(part[i+1:])
			if def == "" {
				return nil, bad("empty default in " + strconv.Quote(part))
			}
		}
		name := decl
		typ := ""
		if i := strings.IndexFunc(decl, unicode.IsSpace); i >= 0 {
			name, typ = decl[:i], strings.TrimSpace(decl[i:])
		}
		if !isIdent(name) || name == "_" {
			return nil, bad(strconv.Quote(name) + " is not a Go identifier")
		}
		if reservedNames[name] || strings.HasPrefix(name, "__") {
			return nil, bad(strconv.Quote(name) + " is reserved in templates")
		}
		field := exported(name)
		if r, _ := utf8.DecodeRuneInString(field); !unicode.IsUpper(r) {
			return nil, bad(strconv.Quote(name) + " must start with a letter")
		}
		if seen[field] {
			return nil, bad("two parameters named " + field)
		}
		seen[field] = true
		if typ == "" {
			if def != "" {
				return nil, bad(strconv.Quote(name) + " has a default but no type")
			}
			pending = append(pending, name)
			continue
		}
		t, err := typeExpr(typ)
		if err != nil {
			return nil, bad("invalid type " + strconv.Quote(typ) + " for " + name)
		}
		if def != "" {
			x, err := parser.ParseExpr(def)
			if err != nil {
				return nil, bad("invalid default " + strconv.Quote(def) + " for " + name)
			}
			def = printNode(x)
		}
		for _, p := range pending {
			props = append(props, prop{Name: p, Field: exported(p), Type: t})
		}
		pending = nil
		props = append(props, prop{Name: name, Field: field, Type: t, Default: def})
	}
	if len(pending) > 0 {
		return nil, bad(strconv.Quote(pending[len(pending)-1]) + " has no type")
	}
	return props, nil
}

// topAssign returns the offset of the first top-level "=" that is not
// part of ==, !=, <=, >= or :=, or -1.
func topAssign(s string) int {
	depth := 0
	for j := 0; j < len(s); {
		c := s[j]
		switch c {
		case '"', '\'', '`':
			if end := skipLiteral(s, j); end > 0 {
				j = end
				continue
			}
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case '=':
			prev := byte(0)
			if j > 0 {
				prev = s[j-1]
			}
			next := byte(0)
			if j+1 < len(s) {
				next = s[j+1]
			}
			if depth == 0 && next != '=' && !strings.ContainsRune("=!<>:", rune(prev)) {
				return j
			}
		}
		j++
	}
	return -1
}

func (e *emitter) addProps(d *Directive) error {
	if e.self.dataType != "" {
		return &Error{Pos: d.Pos, Msg: "@props: the template's data is " + e.self.dataType + " (@data); declare its props as fields"}
	}
	if e.props != nil {
		return &Error{Pos: d.Pos, Msg: "@props declared twice"}
	}
	props := d.data.([]prop)
	if e.self.component {
		for _, p := range props {
			if componentNames[p.Name] {
				return &Error{Pos: d.Pos, Msg: "@props: " + strconv.Quote(p.Name) + " is reserved in components"}
			}
		}
	}
	e.props = props
	return nil
}
