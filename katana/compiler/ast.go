package compiler

import (
	"fmt"
	"sort"
)

// Pos is a position in a template: the file, the 0-based byte offset and
// the 1-based line and column (in bytes).
type Pos struct {
	File   string
	Offset int
	Line   int
	Col    int
}

// String formats p as file:line:col.
func (p Pos) String() string { return fmt.Sprintf("%s:%d:%d", p.File, p.Line, p.Col) }

// Error is a template error at a position.
type Error struct {
	Pos Pos
	Msg string
}

func (e *Error) Error() string { return e.Pos.String() + ": " + e.Msg }

// Node is a node of a template's AST: *Text, *Echo or *Directive.
type Node interface {
	Position() Pos
}

// Text is static template text, written as it is.
type Text struct {
	Pos   Pos
	Value string
}

// Position returns where the text starts.
func (t *Text) Position() Pos { return t.Pos }

// Echo is {{ expr }} (escaped) or {!! expr !!} (Raw).
type Echo struct {
	Pos     Pos // the opening braces
	Expr    string
	ExprPos Pos
	Raw     bool
}

// Position returns where the echo starts.
func (e *Echo) Position() Pos { return e.Pos }

// Directive is an @name directive. Block directives hold their Body up
// to the first branch (@elseif, @else, @empty, @case…) and each branch
// holds its own; raw-body directives (@verbatim, @go … @endgo) keep
// their content in Raw.
type Directive struct {
	Pos      Pos // the @
	Name     string
	Args     string // inside the parentheses, without them
	HasArgs  bool
	ArgsPos  Pos // the first byte of Args
	Body     []Node
	Branches []*Directive
	Raw      string
	RawPos   Pos
	EndPos   Pos    // the closing directive, for blocks
	EndName  string // the closing directive's name (one of Spec.End, Spec.Ends)

	spec *Spec
	data any // the spec's parsed arguments

	// Set by the analysis before emission.
	label    string // loop label when a @break/@continue level targets it
	pushLoop bool   // the loop exposes the loop variable
	id       int    // unique number for temporaries
	target   *Directive
	pops     int // loops a @break/@continue level leaves
}

// Position returns where the directive starts.
func (d *Directive) Position() Pos { return d.Pos }

// Spec returns the directive's table entry.
func (d *Directive) Spec() *Spec { return d.spec }

// Template is a parsed template.
type Template struct {
	File  string
	Nodes []Node

	li *lineIndex
}

// posAt returns the position offset bytes after base, which lies in t.
func (t *Template) posAt(base Pos, offset int) Pos {
	if t.li == nil {
		return base
	}
	return t.li.pos(base.Offset + offset)
}

// lineIndex maps offsets to lines and columns.
type lineIndex struct {
	file   string
	starts []int
}

func newLineIndex(file string, src string) *lineIndex {
	li := &lineIndex{file: file, starts: []int{0}}
	for i := 0; i < len(src); i++ {
		if src[i] == '\n' {
			li.starts = append(li.starts, i+1)
		}
	}
	return li
}

func (li *lineIndex) pos(off int) Pos {
	line := sort.Search(len(li.starts), func(i int) bool { return li.starts[i] > off }) - 1
	return Pos{File: li.file, Offset: off, Line: line + 1, Col: off - li.starts[line] + 1}
}
