package compiler

import (
	"fmt"
	"go/ast"
	"go/token"
	"strings"
)

// customDirective is a directive the views package declares in Go (the
// source framework's Blade::directive and Blade::if): a function marked
//
//	//katana:directive money
//	func money(w *katana.Writer, amount int64) { … }   // @money(x)
//
//	//katana:if admin
//	func admin(w *katana.Writer, role string) bool { … } // @admin('x') … @endadmin
//
// A directive function takes the writer first and returns nothing or an
// error; an if function returns bool and may take the writer first. The
// template's arguments are passed as Go expressions ('…' strings
// accepted).
type customDirective struct {
	Name, Func string
	If         bool
	Writer     bool // the first parameter is *katana.Writer
	Err        bool // the function returns an error
}

// goDirectives collects the custom directives of a package's files.
func goDirectives(fset *token.FileSet, files []*ast.File) (map[string]*customDirective, error) {
	out := map[string]*customDirective{}
	for _, f := range files {
		imports := fileImports(f)
		for _, decl := range f.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Doc == nil {
				continue
			}
			for _, c := range fd.Doc.List {
				kind, name, ok := directiveComment(c.Text)
				if !ok {
					continue
				}
				fail := func(msg string) error {
					return fmt.Errorf("%s: //katana:%s %s: %s", fset.Position(c.Pos()), kind, name, msg)
				}
				if directiveName(name, 0) != name {
					return nil, fail("invalid directive name")
				}
				if fd.Recv != nil || fd.Type.TypeParams != nil {
					return nil, fail("must mark a plain function, not a method or generic function")
				}
				d := &customDirective{Name: name, Func: fd.Name.Name, If: kind == "if"}
				if ps := fd.Type.Params.List; len(ps) > 0 && isWriterType(ps[0].Type, imports) {
					d.Writer = true
				}
				var result string
				if r := fd.Type.Results; r != nil && r.NumFields() == 1 {
					result = printNode(r.List[0].Type)
				} else if r != nil && r.NumFields() > 1 {
					result = "several"
				}
				switch {
				case d.If && result != "bool":
					return nil, fail("an if directive must return bool")
				case !d.If && !d.Writer:
					return nil, fail("a directive must take the *katana.Writer first")
				case !d.If && result != "" && result != "error":
					return nil, fail("a directive must return nothing or an error")
				}
				d.Err = result == "error"
				if other, dup := out[strings.ToLower(name)]; dup {
					return nil, fail("also declared by " + other.Func)
				}
				out[strings.ToLower(name)] = d
			}
		}
	}
	return out, nil
}

// directiveComment parses "//katana:directive name" and "//katana:if name".
func directiveComment(text string) (kind, name string, ok bool) {
	rest, ok := strings.CutPrefix(text, "//katana:")
	if !ok {
		return "", "", false
	}
	kind, name, _ = strings.Cut(rest, " ")
	if kind != "directive" && kind != "if" {
		return "", "", false
	}
	return kind, strings.TrimSpace(name), true
}

func isWriterType(x ast.Expr, imports map[string]string) bool {
	star, ok := x.(*ast.StarExpr)
	if !ok {
		return false
	}
	sel, ok := star.X.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Writer" {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && imports[id.Name] == KatanaImport
}

// customSpecs returns the directive specs of a package's custom
// directives. They are looked up before the built-in ones, so a custom
// directive can replace a built-in one, as in the source framework.
func customSpecs(dirs map[string]*customDirective) map[string]*Spec {
	if len(dirs) == 0 {
		return nil
	}
	out := map[string]*Spec{}
	add := func(s *Spec) { out[strings.ToLower(s.Name)] = s }
	for _, d := range dirs {
		if !d.If {
			add(&Spec{Name: d.Name, Kind: Inline, Args: OptionalArgs, Emit: emitCustom(d)})
			continue
		}
		end, elseName := "end"+d.Name, "else"+d.Name
		branches := []string{elseName, "elseif", "else"}
		elseCond := branchCond{name: elseName, cond: func(e *emitter, br *Directive) (string, error) { return e.customCall(d, br) }}
		add(&Spec{Name: d.Name, Kind: Block, Args: OptionalArgs, End: end, Branches: branches,
			Emit: emitConditional(func(e *emitter, x *Directive) (string, error) { return e.customCall(d, x) }, elseCond)})
		add(&Spec{Name: "unless" + d.Name, Kind: Block, Args: OptionalArgs, End: end, Branches: branches,
			Emit: emitConditional(func(e *emitter, x *Directive) (string, error) {
				c, err := e.customCall(d, x)
				return "!" + c, err
			}, elseCond)})
		add(&Spec{Name: elseName, Kind: Branch, Args: OptionalArgs})
		add(&Spec{Name: end, Kind: End})
	}
	return out
}

// customCall returns the call of d's function with x's arguments.
func (e *emitter) customCall(d *customDirective, x *Directive) (string, error) {
	var args []string
	if d.Writer {
		args = append(args, "w")
	}
	if strings.TrimSpace(x.Args) != "" {
		for _, a := range e.args(x) {
			v, err := e.valueArg(a, "@"+x.Name+" argument")
			if err != nil {
				return "", err
			}
			args = append(args, v)
		}
	}
	return d.Func + "(" + strings.Join(args, ", ") + ")", nil
}

func emitCustom(d *customDirective) func(e *emitter, x *Directive) error {
	return func(e *emitter, x *Directive) error {
		call, err := e.customCall(d, x)
		if err != nil {
			return err
		}
		e.at(x.Pos)
		if d.Err {
			e.printf("if err := %s; err != nil {\nreturn err\n}\n", call)
		} else {
			e.printf("%s\n", call)
		}
		return nil
	}
}
