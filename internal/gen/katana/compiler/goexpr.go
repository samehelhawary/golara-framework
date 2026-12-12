package compiler

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/scanner"
	"go/token"
	"strings"
)

// goError converts a go/parser error into a template error at base,
// where the parsed text started prefix bytes into what go/parser saw.
func (e *emitter) goError(err error, base Pos, prefix, size int, what string) error {
	var list scanner.ErrorList
	off, msg := 0, err.Error()
	if errors.As(err, &list) && len(list) > 0 {
		off, msg = min(max(list[0].Pos.Offset-prefix, 0), size), list[0].Msg
	}
	return &Error{Pos: e.t.posAt(base, off), Msg: "invalid Go " + what + ": " + msg}
}

func printNode(n any) string {
	var buf bytes.Buffer
	_ = printer.Fprint(&buf, token.NewFileSet(), n)
	return buf.String()
}

// expr checks a Go expression and returns it printed (comments dropped,
// so nothing it contains can escape the generated call).
func (e *emitter) expr(src string, pos Pos, what string) (string, error) {
	x, err := parser.ParseExpr(src)
	if err != nil {
		return "", e.goError(err, pos, 0, len(src), what)
	}
	off := int(x.Pos()) - 1
	e.rewriteHelpers(x)
	return e.mark(pos, off) + printNode(x), nil
}

// mark returns a /*line*/ directive for the template position off bytes
// after pos, so go build reports errors in an expression at its column
// in the template; "" without line directives.
func (e *emitter) mark(pos Pos, off int) string {
	if !e.opts.LineDirectives || pos.Line == 0 {
		return ""
	}
	p := e.t.posAt(pos, off)
	return fmt.Sprintf("/*line %s:%d:%d*/", p.File, p.Line, p.Col)
}

// exprList checks a comma-separated list of Go expressions.
func (e *emitter) exprList(src string, pos Pos, what string) ([]string, error) {
	const pre = "_f("
	x, err := parser.ParseExpr(pre + src + ")")
	if err != nil {
		return nil, e.goError(err, pos, len(pre), len(src), what)
	}
	call, ok := x.(*ast.CallExpr)
	if !ok || call.Ellipsis.IsValid() || len(call.Args) == 0 {
		return nil, &Error{Pos: pos, Msg: "invalid Go " + what + ": expected a list of expressions"}
	}
	out := make([]string, len(call.Args))
	for i, a := range call.Args {
		off := int(a.Pos()) - 1 - len(pre)
		e.rewriteHelpers(a)
		out[i] = e.mark(pos, off) + printNode(a)
	}
	return out, nil
}

// typeExpr checks a Go type and returns it printed.
func typeExpr(src string) (string, error) {
	const pre = "package p\nvar _ "
	f, err := parser.ParseFile(token.NewFileSet(), "", pre+src+"\n", 0)
	if err != nil {
		return "", err
	}
	if len(f.Decls) != 1 {
		return "", errors.New("expected a type")
	}
	g, ok := f.Decls[0].(*ast.GenDecl)
	if !ok || len(g.Specs) != 1 {
		return "", errors.New("expected a type")
	}
	vs, ok := g.Specs[0].(*ast.ValueSpec)
	if !ok || vs.Type == nil || len(vs.Values) != 0 || len(vs.Names) != 1 {
		return "", errors.New("expected a type")
	}
	return printNode(vs.Type), nil
}

// stmts checks Go statements and returns them unchanged: they are
// parsed inside a function, and the function must end at the brace the
// check added, so the code cannot close the generated function.
func (e *emitter) stmts(src string, pos Pos, what string) (string, error) {
	const pre = "package p\nfunc _() {\n"
	file := pre + src + "\n}\n"
	f, err := parser.ParseFile(token.NewFileSet(), "", file, parser.ParseComments)
	if err != nil {
		return "", e.goError(err, pos, len(pre), len(src), what)
	}
	if len(f.Decls) != 1 {
		return "", &Error{Pos: pos, Msg: "invalid Go " + what + ": unbalanced braces"}
	}
	fn, ok := f.Decls[0].(*ast.FuncDecl)
	if !ok || fn.Body == nil || int(fn.Body.Rbrace)-1 != len(file)-2 {
		return "", &Error{Pos: pos, Msg: "invalid Go " + what + ": unbalanced braces"}
	}
	return src, nil
}

// forClause checks the clause of a for statement (init; cond; post,
// a condition or a range clause) and returns it unchanged.
func (e *emitter) forClause(src string, pos Pos) (string, error) {
	const pre = "package p\nfunc _() {\nfor "
	file := pre + src + " {\n}\n}\n"
	f, err := parser.ParseFile(token.NewFileSet(), "", file, 0)
	if err != nil {
		return "", e.goError(err, pos, len(pre), len(src), "@for clause")
	}
	lbrace := len(pre) + len(src) + 1 // 1-based offset of our {
	if len(f.Decls) == 1 {
		if fn, ok := f.Decls[0].(*ast.FuncDecl); ok && fn.Body != nil && len(fn.Body.List) == 1 {
			var body *ast.BlockStmt
			switch s := fn.Body.List[0].(type) {
			case *ast.ForStmt:
				body = s.Body
			case *ast.RangeStmt:
				body = s.Body
			}
			if body != nil && int(body.Lbrace) == lbrace+1 && len(body.List) == 0 {
				return strings.TrimSpace(src), nil
			}
		}
	}
	return "", &Error{Pos: pos, Msg: "invalid Go @for clause: expected init; condition; post, a condition or a range clause"}
}

// mentions reports whether Go source mentions the identifier name.
func mentions(src, name string) bool {
	if !strings.Contains(src, name) {
		return false
	}
	var s scanner.Scanner
	fset := token.NewFileSet()
	s.Init(fset.AddFile("", -1, len(src)), []byte(src), nil, 0)
	for {
		_, tok, lit := s.Scan()
		if tok == token.EOF {
			return false
		}
		if tok == token.IDENT && lit == name {
			return true
		}
	}
}

// splitTop splits s at top-level commas (outside brackets and literals).
func splitTop(s string) []string {
	var parts []string
	depth, start := 0, 0
	for j := 0; j < len(s); {
		switch c := s[j]; c {
		case '"', '\'', '`':
			if end := skipLiteral(s, j); end > 0 {
				j = end
				continue
			}
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, s[start:j])
				start = j + 1
			}
		}
		j++
	}
	return append(parts, s[start:])
}

// lastTopAs finds the last top-level " as " (any case, surrounded by
// whitespace) in s; it returns the offsets of the separator.
func lastTopAs(s string) (int, int) {
	from, to := -1, -1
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
		}
		if depth == 0 && isSpace(c) && j+3 < len(s) && strings.EqualFold(s[j+1:j+3], "as") && isSpace(s[j+3]) {
			start, end := j, j+3
			for start > 0 && isSpace(s[start-1]) {
				start--
			}
			for end < len(s) && isSpace(s[end]) {
				end++
			}
			from, to = start, end
		}
		j++
	}
	return from, to
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

func isIdent(s string) bool { return token.IsIdentifier(s) }

// header returns x ready for an if, for or switch header. Go reads a
// brace after a composite literal there as the start of the block, so
// such expressions get parentheses; an expression that still does not
// fit (a type, say) is an error at pos.
func header(x string, pos Pos, what string) (string, error) {
	for _, h := range []string{x, "(" + x + ")"} {
		src := "package p\nfunc _() {\nswitch " + h + " {\n}\n}\n"
		if f, err := parser.ParseFile(token.NewFileSet(), "", src, 0); err == nil {
			if fn, ok := f.Decls[0].(*ast.FuncDecl); ok && len(fn.Body.List) == 1 {
				if sw, ok := fn.Body.List[0].(*ast.SwitchStmt); ok && sw.Init == nil && len(sw.Body.List) == 0 {
					return h, nil
				}
			}
		}
	}
	return "", &Error{Pos: pos, Msg: "invalid Go " + what + ": " + x + " cannot be used as a value here"}
}
