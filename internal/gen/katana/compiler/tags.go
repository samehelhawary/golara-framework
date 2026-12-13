package compiler

import (
	"strconv"
	"strings"
)

// Component tags (<x-alert type="error">…</x-alert>, <x-slot:title>):
// the source framework's ComponentTagCompiler. The parser turns each tag
// into a Directive whose spec is componentSpec or slotSpec, holding a
// *tag; paired tags hold their content in Body like a block directive.

// attrKind says how a component tag attribute gives its value.
type attrKind uint8

const (
	// attrStatic: name="text with {{ echoes }}"; the value is template
	// text.
	attrStatic attrKind = iota
	// attrBound: :name="go expression" (and the short :$name).
	attrBound
	// attrFlag: a name without a value, which passes true.
	attrFlag
	// attrBag: {{ attributes… }}, a bag forwarded to the component.
	attrBag
	// attrClass and attrStyle: @class(…) and @style(…), bound class and
	// style lists.
	attrClass
	attrStyle
)

// tagAttr is one attribute of a component or slot tag.
type tagAttr struct {
	kind   attrKind
	name   string // as written, without the binding colon
	value  string // the text of a static value, or the Go source
	pos    Pos    // the attribute's first byte
	valPos Pos    // the value's first byte
}

// tag is a parsed component or slot tag.
type tag struct {
	name        string // alert, forms.input, dynamic-component; the slot's name for slots
	attrs       []tagAttr
	selfClosing bool
	// For slots: the name is bound (<x-slot :name="expr">) when
	// nameExpr is set.
	nameExpr    string
	nameExprPos Pos
}

// componentSpec and slotSpec describe the directives tags parse into;
// they are not in the directive table, so @… never names them.
var (
	componentSpec = &Spec{Name: "<x->", Kind: Block}
	slotSpec      = &Spec{Name: "<x-slot>", Kind: Block}
)

func init() {
	componentSpec.Emit = emitComponentTag
	slotSpec.Emit = emitSlotTag
}

// isTag reports whether d is a component or slot tag.
func isTag(d *Directive) bool { return d.spec == componentSpec || d.spec == slotSpec }

// tagLabel names a tag in messages: <x-alert>, <x-slot:title>.
func tagLabel(d *Directive) string {
	t, _ := d.data.(*tag)
	if d.spec == slotSpec {
		if t != nil && t.nameExpr == "" && t.name != "slot" {
			return "<x-slot:" + t.name + ">"
		}
		return "<x-slot>"
	}
	return "<" + d.Name + ">"
}

// tagStart reports whether src[i:] starts a component tag (<x-name,
// <x:name, with optional space after <) or a closing one; it returns
// where the name starts and whether the tag closes.
func tagStart(src string, i int) (nameAt int, closing, ok bool) {
	j := i + 1
	if j < len(src) && src[j] == '/' {
		closing = true
		j++
	}
	for j < len(src) && isSpace(src[j]) {
		j++
	}
	if j+2 < len(src) && src[j] == 'x' && (src[j+1] == '-' || src[j+1] == ':') && isTagNameByte(src[j+2]) {
		return j + 2, closing, true
	}
	return 0, false, false
}

func isTagNameByte(c byte) bool { return isWord(c) || c == '-' || c == ':' || c == '.' }

func isAttrNameByte(c byte) bool {
	return isWord(c) || c == '-' || c == ':' || c == '.' || c == '@' || c == '%'
}

// tagDirective handles a component tag at p.i.
func (p *tplParser) tagDirective(nameAt int, closing bool) error {
	src, i := p.src, p.i
	j := nameAt
	for j < len(src) && isTagNameByte(src[j]) {
		j++
	}
	name := src[nameAt:j]
	isSlot := name == "slot" || strings.HasPrefix(name, "slot:")
	if closing {
		for j < len(src) && src[j] != '>' {
			if !isSpace(src[j]) && !isSlot {
				return p.errorf(j, "unexpected text in the closing tag </x-"+name+">")
			}
			j++
		}
		if j >= len(src) {
			return p.errorf(i, "the closing tag </x-"+name+"> is not closed (missing >)")
		}
		p.i = p.skipNewline(j + 1)
		p.flush()
		return p.closeTag(i, name, isSlot)
	}
	t := &tag{name: name}
	d := &Directive{Pos: p.li.pos(i), Name: "x-" + name, spec: componentSpec, data: t}
	if isSlot {
		d.spec = slotSpec
		t.name = "slot"
		if inline := strings.TrimPrefix(name, "slot:"); inline != name {
			if inline == "" || !validSlotName(inline) {
				return p.errorf(nameAt, "invalid slot name "+strconv.Quote(inline))
			}
			t.name = camel(inline)
		}
	}
	attrsAt := j
	end, err := p.tagAttrs(t, j)
	if err != nil {
		return err
	}
	d.Args, d.HasArgs, d.ArgsPos = src[attrsAt:end], true, p.li.pos(attrsAt)
	if isSlot {
		if err := slotName(t, name != "slot" && strings.HasPrefix(name, "slot:")); err != nil {
			return &Error{Pos: d.Pos, Msg: err.Error()}
		}
	} else if err := checkComponentTag(d, t); err != nil {
		return err
	}
	if t.selfClosing {
		end += 2
	} else {
		end++
	}
	p.i = p.skipNewline(end)
	p.flush()
	b := p.body()
	*b = append(*b, d)
	if !t.selfClosing {
		p.stack = append(p.stack, frame{d: d, body: &d.Body})
	}
	return nil
}

// skipNewline returns j past one newline at j: tags swallow the newline
// after them, as the source framework's compiled tags did.
func (p *tplParser) skipNewline(j int) int {
	if strings.HasPrefix(p.src[j:], "\n") {
		return j + 1
	}
	if strings.HasPrefix(p.src[j:], "\r\n") {
		return j + 2
	}
	return j
}

func (p *tplParser) closeTag(at int, name string, isSlot bool) error {
	n := len(p.stack)
	if n > 0 {
		top := p.stack[n-1].d
		if (isSlot && top.spec == slotSpec) || (!isSlot && top.spec == componentSpec && top.Name == "x-"+name) {
			top.EndPos = p.li.pos(at)
			top.EndName = "/x-" + name
			p.stack = p.stack[:n-1]
			return nil
		}
		if isTag(top) {
			return p.errorf(at, "unexpected </x-"+name+"> ("+tagLabel(top)+" is closed by "+tagCloser(top)+")")
		}
		return p.errorf(at, "unexpected </x-"+name+"> (@"+top.Name+" is closed by @"+top.spec.End+")")
	}
	return p.errorf(at, "unexpected </x-"+name+">")
}

// tagCloser returns the closing tag of an open tag.
func tagCloser(d *Directive) string {
	if d.spec == slotSpec {
		return "</x-slot>"
	}
	return "</" + d.Name + ">"
}

func validSlotName(s string) bool {
	for i := 0; i < len(s); i++ {
		if !isWord(s[i]) && s[i] != '-' {
			return false
		}
	}
	return !strings.HasPrefix(s, "-") && !strings.HasSuffix(s, "-")
}

// slotName takes the slot's name from its name or :name attribute,
// unless the tag gave it inline (<x-slot:title name="…"> keeps name as
// an attribute, as in the source framework).
func slotName(t *tag, inline bool) error {
	if inline {
		return nil
	}
	for k, a := range t.attrs {
		if a.name != "name" {
			continue
		}
		switch a.kind {
		case attrStatic:
			if a.value == "" || strings.Contains(a.value, "{{") || strings.Contains(a.value, "{!!") {
				return errorString("a slot's name attribute must be a name; bind an expression with :name=\"…\"")
			}
			t.name = a.value
		case attrBound:
			t.nameExpr, t.nameExprPos = a.value, a.valPos
		default:
			continue
		}
		t.attrs = append(t.attrs[:k:k], t.attrs[k+1:]...)
		return nil
	}
	return nil
}

type errorString string

func (e errorString) Error() string { return string(e) }

// tagAttrs parses the attributes from j up to the closing > or />; it
// returns the offset of > or of the / of />.
func (p *tplParser) tagAttrs(t *tag, j int) (int, error) {
	src := p.src
	for {
		k := j
		for k < len(src) && isSpace(src[k]) {
			k++
		}
		if k >= len(src) {
			return 0, p.errorf(p.i, "the tag <x-"+t.name+" is not closed (missing >)")
		}
		switch {
		case strings.HasPrefix(src[k:], "/>"):
			t.selfClosing = true
			return k, nil
		case src[k] == '>':
			return k, nil
		}
		if k == j {
			return 0, p.errorf(k, "expected a space before the attribute")
		}
		next, err := p.tagAttr(t, k)
		if err != nil {
			return 0, err
		}
		j = next
	}
}

// tagAttr parses one attribute at k and returns the offset after it.
func (p *tplParser) tagAttr(t *tag, k int) (int, error) {
	src := p.src
	pos := p.li.pos(k)
	for _, dir := range []struct {
		prefix string
		kind   attrKind
	}{{"@class", attrClass}, {"@style", attrStyle}} {
		if strings.HasPrefix(src[k:], dir.prefix) {
			open := k + len(dir.prefix)
			if open < len(src) && src[open] == '(' {
				end := matchParen(src, open)
				if end < 0 {
					return 0, p.errorf(open, "the arguments of "+dir.prefix+" are not closed (missing ))")
				}
				t.attrs = append(t.attrs, tagAttr{kind: dir.kind, name: dir.prefix[1:], value: src[open+1 : end], pos: pos, valPos: p.li.pos(open + 1)})
				return end + 1, nil
			}
		}
	}
	if strings.HasPrefix(src[k:], "{{") && !strings.HasPrefix(src[k:], "{{--") {
		end := findClose(src, k+2, "}}")
		if end < 0 {
			return 0, p.errorf(k, "echo is not closed (missing }})")
		}
		expr := src[k+2 : end]
		trimmed := strings.TrimSpace(expr)
		if trimmed != "attributes" && !strings.HasPrefix(trimmed, "attributes.") {
			return 0, p.errorf(k, "a component tag can only echo its attributes: {{ attributes }} or {{ attributes.Except(…) }}")
		}
		lead := len(expr) - len(strings.TrimLeft(expr, " \t\r\n"))
		t.attrs = append(t.attrs, tagAttr{kind: attrBag, name: "attributes", value: trimmed, pos: pos, valPos: p.li.pos(k + 2 + lead)})
		return end + 2, nil
	}
	if strings.HasPrefix(src[k:], ":$") {
		name := wordAt(src, k+2)
		if name == "" {
			return 0, p.errorf(k, "expected a variable name after :$")
		}
		t.attrs = append(t.attrs, tagAttr{kind: attrBound, name: name, value: name, pos: pos, valPos: p.li.pos(k + 2)})
		return k + 2 + len(name), nil
	}
	e := k
	for e < len(src) && isAttrNameByte(src[e]) && !strings.HasPrefix(src[e:], "/>") {
		e++
	}
	if e == k {
		return 0, p.errorf(k, "unexpected "+strconv.Quote(string(src[k]))+" in the tag <x-"+t.name+">")
	}
	name := src[k:e]
	if e >= len(src) || src[e] != '=' {
		t.attrs = append(t.attrs, tagAttr{kind: attrFlag, name: name, pos: pos, valPos: pos})
		return e, nil
	}
	v := e + 1
	if v >= len(src) {
		return 0, p.errorf(e, "expected a value after =")
	}
	var value string
	var valAt, next int
	switch q := src[v]; q {
	case '"', '\'':
		end := closingQuote(src, v+1, q)
		if end < 0 {
			return 0, p.errorf(v, "the value of "+name+" is not closed (missing "+string(q)+")")
		}
		value, valAt, next = src[v+1:end], v+1, end+1
	default:
		end := v
		for end < len(src) && !isSpace(src[end]) && src[end] != '>' && !strings.HasPrefix(src[end:], "/>") &&
			src[end] != '"' && src[end] != '\'' && src[end] != '=' && src[end] != '<' {
			end++
		}
		if end == v {
			return 0, p.errorf(v, "expected a value after "+name+"=")
		}
		value, valAt, next = src[v:end], v, end
	}
	a := tagAttr{kind: attrStatic, name: name, value: value, pos: pos, valPos: p.li.pos(valAt)}
	switch {
	case strings.HasPrefix(name, "::"):
		a.name = name[1:] // ::name is the attribute :name, for Alpine
	case strings.HasPrefix(name, ":"):
		a.kind, a.name = attrBound, name[1:]
		if strings.TrimSpace(value) == "" {
			return 0, p.errorf(valAt, "the bound attribute "+name+" needs a Go expression")
		}
	}
	if a.name == "" {
		return 0, p.errorf(k, "an attribute needs a name")
	}
	t.attrs = append(t.attrs, a)
	return next, nil
}

// closingQuote returns the offset of the quote q closing a value that
// starts at from; echoes in the value ({{ … }}, {!! … !!}) may hold the
// quote in Go literals.
func closingQuote(src string, from int, q byte) int {
	for j := from; j < len(src); {
		if open, closing, _ := echoDelims(src[j:]); open != "" {
			if end := findClose(src, j+len(open), closing); end >= 0 {
				j = end + len(closing)
				continue
			}
		}
		if src[j] == q {
			return j
		}
		j++
	}
	return -1
}

// checkComponentTag validates a component tag's attributes.
func checkComponentTag(d *Directive, t *tag) error {
	if i := strings.Index(t.name, "::"); i == 0 || (i > 0 && i == len(t.name)-2) || strings.Count(t.name, "::") > 1 {
		return &Error{Pos: d.Pos, Msg: "invalid component name <x-" + t.name + ">: want <x-namespace::name>"}
	}
	bags := 0
	for _, a := range t.attrs {
		if a.kind == attrBag {
			bags++
		}
	}
	if bags > 1 {
		return &Error{Pos: d.Pos, Msg: "a component tag forwards one attribute bag"}
	}
	return nil
}

// camel turns kebab-case and snake_case into camelCase: user-id → userId.
func camel(s string) string {
	if !strings.ContainsAny(s, "-_") {
		return s
	}
	var b strings.Builder
	up := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '-' || c == '_' {
			up = b.Len() > 0
			continue
		}
		if up && c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		up = false
		b.WriteByte(c)
	}
	return b.String()
}

// kebab turns camelCase into kebab-case: userId → user-id, userID →
// user-id, HTMLBody → html-body.
func kebab(s string) string {
	var b strings.Builder
	upper := func(c byte) bool { return c >= 'A' && c <= 'Z' }
	for i := 0; i < len(s); i++ {
		c := s[i]
		if upper(c) {
			if i > 0 && s[i-1] != '-' && s[i-1] != '_' &&
				(!upper(s[i-1]) || (i+1 < len(s) && s[i+1] >= 'a' && s[i+1] <= 'z')) {
				b.WriteByte('-')
			}
			c += 'a' - 'A'
		}
		b.WriteByte(c)
	}
	return b.String()
}
