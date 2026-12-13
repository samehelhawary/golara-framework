package expr

import (
	"errors"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxDepth bounds the nesting of an expression, so a hostile one cannot
// exhaust the stack.
const maxDepth = 200

// Expr is a parsed expression. It is immutable and safe for concurrent
// use by multiple goroutines.
type Expr struct {
	src   string // the source positions refer to (a whole list for ParseList)
	text  string // the expression's own source
	start int    // the offset of text in src
	root  node
	calls []Call
}

// Call is a function call in an expression: the function's name and the
// byte offset of the name in the source.
type Call struct {
	Name   string
	Offset int
}

// String returns the source of the expression.
func (e *Expr) String() string { return e.text }

// Calls returns the calls of named functions in the expression, in
// source order, so a caller can check the names before evaluating it.
// Offsets, like those of errors, count from the start of the source
// given to Parse or ParseList.
func (e *Expr) Calls() []Call { return e.calls }

// Offset returns the byte offset where the expression starts in the
// source given to Parse (0) or ParseList.
func (e *Expr) Offset() int { return e.start }

// Ident returns the variable name when the expression is a single
// variable ($ removed), such as "user" for "$user".
func (e *Expr) Ident() (string, bool) {
	if id, ok := e.root.(*identNode); ok {
		return id.name, true
	}
	return "", false
}

// Parse parses one expression.
func Parse(src string) (*Expr, error) {
	p, err := newParser(src)
	if err != nil {
		return nil, err
	}
	n, err := p.expr()
	if err != nil {
		return nil, err
	}
	if p.tok.kind != tEOF {
		return nil, p.errorf(p.tok.off, "unexpected "+p.tok.describe())
	}
	return &Expr{src: src, text: src, root: n, calls: p.calls}, nil
}

// ParseList parses a comma-separated list of expressions (the arguments
// of a directive). An empty or blank src is an empty list.
func ParseList(src string) ([]*Expr, error) {
	p, err := newParser(src)
	if err != nil {
		return nil, err
	}
	var out []*Expr
	for p.tok.kind != tEOF {
		start := len(p.calls)
		from := p.tok.off
		n, err := p.expr()
		if err != nil {
			return nil, err
		}
		to := p.tok.off
		calls := append([]Call(nil), p.calls[start:]...)
		out = append(out, &Expr{src: src, text: strings.TrimSpace(src[from:to]), start: from, root: n, calls: calls})
		if p.tok.is(",") {
			if err := p.next(); err != nil {
				return nil, err
			}
			continue
		}
		if p.tok.kind != tEOF {
			return nil, p.errorf(p.tok.off, "unexpected "+p.tok.describe()+", expected , or the end")
		}
	}
	return out, nil
}

// Error is an error in an expression: a syntax error from [Parse], or an
// evaluation error from [Expr.Eval]. Offset is the byte offset in the
// source; Line and Col (1-based, in bytes) locate it in multi-line
// sources.
type Error struct {
	Offset    int
	Line, Col int
	Msg       string
	Err       error // the underlying error, if any
}

// Error formats the error as line:col: message.
func (e *Error) Error() string {
	return strconv.Itoa(e.Line) + ":" + strconv.Itoa(e.Col) + ": " + e.Msg
}

// Unwrap returns the underlying error.
func (e *Error) Unwrap() error { return e.Err }

func newError(src string, off int, msg string, err error) *Error {
	off = max(0, min(off, len(src)))
	line := 1 + strings.Count(src[:off], "\n")
	col := off + 1
	if i := strings.LastIndexByte(src[:off], '\n'); i >= 0 {
		col = off - i
	}
	return &Error{Offset: off, Line: line, Col: col, Msg: msg, Err: err}
}

// ErrSyntax is wrapped by the errors of [Parse].
var ErrSyntax = errors.New("expr: syntax error")

type tokKind uint8

const (
	tEOF tokKind = iota
	tIdent
	tInt
	tFloat
	tString
	tOp
)

type token struct {
	kind tokKind
	off  int
	text string // identifier (without $), operator, or literal source
	val  any    // literal value
}

func (t token) is(op string) bool { return t.kind == tOp && t.text == op }

func (t token) describe() string {
	switch t.kind {
	case tEOF:
		return "end of expression"
	case tIdent:
		return "name " + t.text
	case tOp:
		return strconv.Quote(t.text)
	}
	return "literal " + t.text
}

// ops lists the operators, longest first.
var ops = []string{"===", "!==", "==", "!=", "<=", ">=", "&&", "||", "??", "=>", "->",
	"(", ")", "[", "]", "{", "}", ",", ".", ":", "?", "!", "<", ">", "+", "-", "*", "/", "%"}

type parser struct {
	src   string
	i     int
	tok   token
	depth int
	calls []Call
}

func newParser(src string) (*parser, error) {
	p := &parser{src: src}
	if err := p.next(); err != nil {
		return nil, err
	}
	return p, nil
}

func (p *parser) errorf(off int, msg string) error {
	return newError(p.src, off, msg, ErrSyntax)
}

// next reads the next token into p.tok.
func (p *parser) next() error {
	src := p.src
	for p.i < len(src) && (src[p.i] == ' ' || src[p.i] == '\t' || src[p.i] == '\n' || src[p.i] == '\r') {
		p.i++
	}
	start := p.i
	if p.i >= len(src) {
		p.tok = token{kind: tEOF, off: start}
		return nil
	}
	c := src[p.i]
	switch {
	case c == '$' || isIdentStart(src[p.i:]):
		j := p.i
		if c == '$' {
			j++
			if j >= len(src) || !isIdentStart(src[j:]) {
				return p.errorf(start, "$ must be followed by a variable name")
			}
		}
		k := j
		for k < len(src) {
			r, size := utf8.DecodeRuneInString(src[k:])
			if r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
				break
			}
			k += size
		}
		p.tok = token{kind: tIdent, off: start, text: src[j:k]}
		p.i = k
		return nil
	case c >= '0' && c <= '9':
		return p.number()
	case c == '"' || c == '\'' || c == '`':
		return p.str()
	}
	for _, op := range ops {
		if strings.HasPrefix(src[p.i:], op) {
			p.tok = token{kind: tOp, off: start, text: op}
			p.i += len(op)
			return nil
		}
	}
	if c == '=' {
		return p.errorf(start, "assignment is not supported (use == to compare)")
	}
	r, _ := utf8.DecodeRuneInString(src[p.i:])
	return p.errorf(start, "unexpected character "+strconv.QuoteRune(r))
}

func isIdentStart(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return r == '_' || unicode.IsLetter(r)
}

func (p *parser) number() error {
	src, start := p.src, p.i
	j := p.i
	isFloat := false
	if strings.HasPrefix(src[j:], "0x") || strings.HasPrefix(src[j:], "0X") ||
		strings.HasPrefix(src[j:], "0b") || strings.HasPrefix(src[j:], "0B") ||
		strings.HasPrefix(src[j:], "0o") || strings.HasPrefix(src[j:], "0O") {
		j += 2
		for j < len(src) && (isHex(src[j]) || src[j] == '_') {
			j++
		}
	} else {
		for j < len(src) && (src[j] >= '0' && src[j] <= '9' || src[j] == '_') {
			j++
		}
		if j+1 < len(src) && src[j] == '.' && src[j+1] >= '0' && src[j+1] <= '9' {
			isFloat = true
			j++
			for j < len(src) && (src[j] >= '0' && src[j] <= '9' || src[j] == '_') {
				j++
			}
		}
		if j < len(src) && (src[j] == 'e' || src[j] == 'E') {
			k := j + 1
			if k < len(src) && (src[k] == '+' || src[k] == '-') {
				k++
			}
			if k < len(src) && src[k] >= '0' && src[k] <= '9' {
				isFloat = true
				j = k
				for j < len(src) && src[j] >= '0' && src[j] <= '9' {
					j++
				}
			}
		}
	}
	if j < len(src) && isIdentStart(src[j:]) {
		return p.errorf(start, "malformed number "+strconv.Quote(src[start:j+1]))
	}
	text := src[start:j]
	p.i = j
	if isFloat {
		f, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return p.errorf(start, "malformed number "+strconv.Quote(text))
		}
		p.tok = token{kind: tFloat, off: start, text: text, val: f}
		return nil
	}
	n, err := strconv.ParseInt(text, 0, 0)
	if err != nil {
		f, ferr := strconv.ParseFloat(text, 64)
		if ferr != nil || strings.HasPrefix(text, "0") && len(text) > 1 {
			return p.errorf(start, "malformed number "+strconv.Quote(text))
		}
		p.tok = token{kind: tFloat, off: start, text: text, val: f}
		return nil
	}
	p.tok = token{kind: tInt, off: start, text: text, val: int(n)}
	return nil
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// str reads a string literal: "…" with Go escapes, `…` raw, or '…' as in
// the source framework (only \' and \\ are escapes).
func (p *parser) str() error {
	src, start := p.src, p.i
	q := src[start]
	j := start + 1
	for ; j < len(src); j++ {
		c := src[j]
		if c == '\\' && q != '`' {
			j++
			continue
		}
		if c == '\n' && q == '"' {
			break
		}
		if c == q {
			text := src[start : j+1]
			p.i = j + 1
			var v string
			switch q {
			case '"', '`':
				u, err := strconv.Unquote(text)
				if err != nil {
					return p.errorf(start, "malformed string "+text)
				}
				v = u
			default:
				v = unquoteSingle(text[1 : len(text)-1])
			}
			p.tok = token{kind: tString, off: start, text: text, val: v}
			return nil
		}
	}
	return p.errorf(start, "string is not closed")
}

func unquoteSingle(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && (s[i+1] == '\'' || s[i+1] == '\\') {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func (p *parser) expect(op string) error {
	if !p.tok.is(op) {
		return p.errorf(p.tok.off, "expected "+strconv.Quote(op)+", found "+p.tok.describe())
	}
	return p.next()
}

func (p *parser) keyword(word string) bool { return p.tok.kind == tIdent && p.tok.text == word }

func (p *parser) enter() error {
	p.depth++
	if p.depth > maxDepth {
		return p.errorf(p.tok.off, "expression is nested too deeply")
	}
	return nil
}

func (p *parser) expr() (node, error) {
	if err := p.enter(); err != nil {
		return nil, err
	}
	defer func() { p.depth-- }()
	return p.ternary()
}

func (p *parser) ternary() (node, error) {
	c, err := p.coalesce()
	if err != nil {
		return nil, err
	}
	if !p.tok.is("?") {
		return c, nil
	}
	off := p.tok.off
	if err := p.next(); err != nil {
		return nil, err
	}
	if p.tok.is(":") { // a ?: b
		if err := p.next(); err != nil {
			return nil, err
		}
		b, err := p.expr()
		if err != nil {
			return nil, err
		}
		return &condNode{off: off, c: c, b: b}, nil
	}
	a, err := p.expr()
	if err != nil {
		return nil, err
	}
	if err := p.expect(":"); err != nil {
		return nil, err
	}
	b, err := p.expr()
	if err != nil {
		return nil, err
	}
	return &condNode{off: off, c: c, a: a, b: b}, nil
}

func (p *parser) coalesce() (node, error) {
	l, err := p.or()
	if err != nil {
		return nil, err
	}
	if !p.tok.is("??") {
		return l, nil
	}
	off := p.tok.off
	if err := p.next(); err != nil {
		return nil, err
	}
	if err := p.enter(); err != nil {
		return nil, err
	}
	r, err := p.coalesce()
	p.depth--
	if err != nil {
		return nil, err
	}
	return &coalesceNode{off: off, l: l, r: r}, nil
}

func (p *parser) or() (node, error) {
	l, err := p.and()
	if err != nil {
		return nil, err
	}
	for p.tok.is("||") || p.keyword("or") {
		off := p.tok.off
		if err := p.next(); err != nil {
			return nil, err
		}
		r, err := p.and()
		if err != nil {
			return nil, err
		}
		l = &binaryNode{off: off, op: opOr, l: l, r: r}
	}
	return l, nil
}

func (p *parser) and() (node, error) {
	l, err := p.cmp()
	if err != nil {
		return nil, err
	}
	for p.tok.is("&&") || p.keyword("and") {
		off := p.tok.off
		if err := p.next(); err != nil {
			return nil, err
		}
		r, err := p.cmp()
		if err != nil {
			return nil, err
		}
		l = &binaryNode{off: off, op: opAnd, l: l, r: r}
	}
	return l, nil
}

var cmpOps = map[string]binOp{"==": opEq, "!=": opNe, "===": opIdent, "!==": opNotIdent,
	"<": opLt, "<=": opLe, ">": opGt, ">=": opGe}

func (p *parser) cmp() (node, error) {
	l, err := p.add()
	if err != nil {
		return nil, err
	}
	for p.tok.kind == tOp {
		op, ok := cmpOps[p.tok.text]
		if !ok {
			break
		}
		off := p.tok.off
		if err := p.next(); err != nil {
			return nil, err
		}
		r, err := p.add()
		if err != nil {
			return nil, err
		}
		l = &binaryNode{off: off, op: op, l: l, r: r}
	}
	return l, nil
}

func (p *parser) add() (node, error) {
	l, err := p.mul()
	if err != nil {
		return nil, err
	}
	for p.tok.is("+") || p.tok.is("-") {
		op, off := opAdd, p.tok.off
		if p.tok.text == "-" {
			op = opSub
		}
		if err := p.next(); err != nil {
			return nil, err
		}
		r, err := p.mul()
		if err != nil {
			return nil, err
		}
		l = &binaryNode{off: off, op: op, l: l, r: r}
	}
	return l, nil
}

func (p *parser) mul() (node, error) {
	l, err := p.unary()
	if err != nil {
		return nil, err
	}
	for p.tok.is("*") || p.tok.is("/") || p.tok.is("%") {
		op, off := opMul, p.tok.off
		switch p.tok.text {
		case "/":
			op = opDiv
		case "%":
			op = opMod
		}
		if err := p.next(); err != nil {
			return nil, err
		}
		r, err := p.unary()
		if err != nil {
			return nil, err
		}
		l = &binaryNode{off: off, op: op, l: l, r: r}
	}
	return l, nil
}

func (p *parser) unary() (node, error) {
	var op byte
	switch {
	case p.tok.is("!") || p.keyword("not"):
		op = '!'
	case p.tok.is("-"):
		op = '-'
	case p.tok.is("+"):
		op = '+'
	default:
		return p.postfix()
	}
	off := p.tok.off
	if err := p.next(); err != nil {
		return nil, err
	}
	if err := p.enter(); err != nil {
		return nil, err
	}
	x, err := p.unary()
	p.depth--
	if err != nil {
		return nil, err
	}
	if lit, ok := x.(*litNode); ok && op == '-' {
		switch v := lit.v.(type) {
		case int:
			return &litNode{off: off, v: -v}, nil
		case float64:
			return &litNode{off: off, v: -v}, nil
		}
	}
	return &unaryNode{off: off, op: op, x: x}, nil
}

func (p *parser) postfix() (node, error) {
	x, err := p.primary()
	if err != nil {
		return nil, err
	}
	for {
		switch {
		case p.tok.is(".") || p.tok.is("->"):
			if err := p.next(); err != nil {
				return nil, err
			}
			if p.tok.kind != tIdent {
				return nil, p.errorf(p.tok.off, "expected a field name, found "+p.tok.describe())
			}
			x = &fieldNode{off: p.tok.off, x: x, name: p.tok.text}
			if err := p.next(); err != nil {
				return nil, err
			}
		case p.tok.is("["):
			off := p.tok.off
			if err := p.next(); err != nil {
				return nil, err
			}
			i, err := p.expr()
			if err != nil {
				return nil, err
			}
			if err := p.expect("]"); err != nil {
				return nil, err
			}
			x = &indexNode{off: off, x: x, i: i}
		case p.tok.is("("):
			id, ok := x.(*identNode)
			if !ok {
				if f, isField := x.(*fieldNode); isField {
					if !IsMethod(f.name) {
						return nil, p.errorf(f.off, "method calls are not supported: "+f.name+"(…) must be a function the application registers (only the methods of a component's attributes and slots can be called)")
					}
					args, err := p.list(")")
					if err != nil {
						return nil, err
					}
					x = &methodNode{off: f.off, x: f.x, name: f.name, args: args}
					continue
				}
				return nil, p.errorf(p.tok.off, "only named functions can be called")
			}
			args, err := p.list(")")
			if err != nil {
				return nil, err
			}
			p.calls = append(p.calls, Call{Name: id.name, Offset: id.off})
			x = &callNode{off: id.off, name: id.name, args: args}
		default:
			return x, nil
		}
	}
}

// list reads expressions separated by commas up to closing, after the
// opening token (the current one). A trailing comma is allowed.
func (p *parser) list(closing string) ([]node, error) {
	if err := p.next(); err != nil {
		return nil, err
	}
	var out []node
	for !p.tok.is(closing) {
		x, err := p.expr()
		if err != nil {
			return nil, err
		}
		out = append(out, x)
		if p.tok.is(",") {
			if err := p.next(); err != nil {
				return nil, err
			}
			continue
		}
		if !p.tok.is(closing) {
			return nil, p.errorf(p.tok.off, "expected , or "+strconv.Quote(closing)+", found "+p.tok.describe())
		}
	}
	return out, p.next()
}

func (p *parser) primary() (node, error) {
	t := p.tok
	switch t.kind {
	case tInt, tFloat, tString:
		return &litNode{off: t.off, v: t.val}, p.next()
	case tIdent:
		switch t.text {
		case "true":
			return &litNode{off: t.off, v: true}, p.next()
		case "false":
			return &litNode{off: t.off, v: false}, p.next()
		case "nil", "null":
			return &litNode{off: t.off, v: nil}, p.next()
		case "and", "or", "not":
			return nil, p.errorf(t.off, "unexpected "+t.text)
		}
		return &identNode{off: t.off, name: t.text}, p.next()
	case tOp:
		switch t.text {
		case "(":
			if err := p.next(); err != nil {
				return nil, err
			}
			x, err := p.expr()
			if err != nil {
				return nil, err
			}
			return x, p.expect(")")
		case "[":
			return p.bracket()
		case "{":
			return p.brace()
		}
	}
	return nil, p.errorf(t.off, "unexpected "+t.describe())
}

// bracket reads [a, b] (a list) or ['k' => v, …] (a map).
func (p *parser) bracket() (node, error) {
	off := p.tok.off
	if err := p.next(); err != nil {
		return nil, err
	}
	var elems, keys []node
	keyed := -1 // unknown until the first element
	for !p.tok.is("]") {
		elemOff := p.tok.off
		x, err := p.expr()
		if err != nil {
			return nil, err
		}
		isPair := p.tok.is("=>")
		if keyed >= 0 && (keyed == 1) != isPair {
			return nil, p.errorf(elemOff, "a list mixes keyed (k => v) and plain elements")
		}
		if isPair {
			keyed = 1
			if err := p.next(); err != nil {
				return nil, err
			}
			v, err := p.expr()
			if err != nil {
				return nil, err
			}
			keys = append(keys, x)
			elems = append(elems, v)
		} else {
			keyed = 0
			elems = append(elems, x)
		}
		if p.tok.is(",") {
			if err := p.next(); err != nil {
				return nil, err
			}
			continue
		}
		if !p.tok.is("]") {
			return nil, p.errorf(p.tok.off, "expected , or \"]\", found "+p.tok.describe())
		}
	}
	if err := p.next(); err != nil {
		return nil, err
	}
	if keyed == 1 {
		return &mapNode{off: off, keys: keys, vals: elems}, nil
	}
	return &listNode{off: off, elems: elems}, nil
}

// brace reads {name: v, "key": v, …}: a map whose bare names are keys.
func (p *parser) brace() (node, error) {
	off := p.tok.off
	if err := p.next(); err != nil {
		return nil, err
	}
	var keys, vals []node
	for !p.tok.is("}") {
		var k node
		switch p.tok.kind {
		case tIdent:
			k = &litNode{off: p.tok.off, v: p.tok.text}
		case tString, tInt:
			k = &litNode{off: p.tok.off, v: p.tok.val}
		default:
			return nil, p.errorf(p.tok.off, "expected a key, found "+p.tok.describe())
		}
		if err := p.next(); err != nil {
			return nil, err
		}
		if !p.tok.is(":") && !p.tok.is("=>") {
			return nil, p.errorf(p.tok.off, "expected : after the key, found "+p.tok.describe())
		}
		if err := p.next(); err != nil {
			return nil, err
		}
		v, err := p.expr()
		if err != nil {
			return nil, err
		}
		keys = append(keys, k)
		vals = append(vals, v)
		if p.tok.is(",") {
			if err := p.next(); err != nil {
				return nil, err
			}
			continue
		}
		if !p.tok.is("}") {
			return nil, p.errorf(p.tok.off, "expected , or \"}\", found "+p.tok.describe())
		}
	}
	return &mapNode{off: off, keys: keys, vals: vals}, p.next()
}

type binOp uint8

const (
	opOr binOp = iota
	opAnd
	opEq
	opNe
	opIdent
	opNotIdent
	opLt
	opLe
	opGt
	opGe
	opAdd
	opSub
	opMul
	opDiv
	opMod
)

var opNames = [...]string{"||", "&&", "==", "!=", "===", "!==", "<", "<=", ">", ">=", "+", "-", "*", "/", "%"}

type node interface{ offset() int }

type (
	litNode struct {
		off int
		v   any
	}
	identNode struct {
		off  int
		name string
	}
	fieldNode struct {
		off  int // the field name
		x    node
		name string
	}
	indexNode struct {
		off  int
		x, i node
	}
	callNode struct {
		off  int
		name string
		args []node
	}
	methodNode struct {
		off  int // the method name
		x    node
		name string
		args []node
	}
	unaryNode struct {
		off int
		op  byte
		x   node
	}
	binaryNode struct {
		off  int
		op   binOp
		l, r node
	}
	condNode struct {
		off     int
		c, a, b node // a is nil for c ?: b
	}
	coalesceNode struct {
		off  int
		l, r node
	}
	listNode struct {
		off   int
		elems []node
	}
	mapNode struct {
		off        int
		keys, vals []node
	}
)

func (n *litNode) offset() int      { return n.off }
func (n *identNode) offset() int    { return n.off }
func (n *fieldNode) offset() int    { return n.off }
func (n *indexNode) offset() int    { return n.off }
func (n *callNode) offset() int     { return n.off }
func (n *methodNode) offset() int   { return n.off }
func (n *unaryNode) offset() int    { return n.off }
func (n *binaryNode) offset() int   { return n.off }
func (n *condNode) offset() int     { return n.off }
func (n *coalesceNode) offset() int { return n.off }
func (n *listNode) offset() int     { return n.off }
func (n *mapNode) offset() int      { return n.off }
