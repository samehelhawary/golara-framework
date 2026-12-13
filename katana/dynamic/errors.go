package dynamic

import (
	"errors"
	"sort"
	"strconv"

	"github.com/samehelhawary/golara-framework/katana/expr"
)

// Errors wrapped by the errors of this package, for errors.Is. Errors of
// expressions also wrap the expr package's errors (expr.ErrUndefined…).
var (
	// ErrSyntax is a template that does not parse.
	ErrSyntax = errors.New("katana/dynamic: syntax error")
	// ErrUnsupported is a directive or construct of compiled Katana that
	// runtime templates do not support (@php, @auth, @csrf…).
	ErrUnsupported = errors.New("katana/dynamic: not supported in runtime templates")
	// ErrNotFound is a template the loader does not have, or a component
	// tag no registered component or template resolves.
	ErrNotFound = errors.New("katana/dynamic: template not found")
	// ErrFragmentNotFound is a fragment that Template.ExecuteFragment
	// asked for and the render did not reach.
	ErrFragmentNotFound = errors.New("katana/dynamic: fragment not found")
	// ErrTooLarge is a template source over the size limit.
	ErrTooLarge = errors.New("katana/dynamic: template too large")
	// ErrOutputLimit is a render whose output exceeds the limit.
	ErrOutputLimit = errors.New("katana/dynamic: output limit exceeded")
	// ErrIterationLimit is a render whose loops exceed the limit.
	ErrIterationLimit = errors.New("katana/dynamic: loop iteration limit exceeded")
	// ErrIncludeDepth is a render whose includes, layouts or components
	// nest too deep.
	ErrIncludeDepth = errors.New("katana/dynamic: include depth limit exceeded")
)

// Error is an error at a position of a template: Template is its name,
// Line and Col (1-based, Col in bytes) locate it.
type Error struct {
	Template  string
	Line, Col int
	Msg       string
	Err       error // what it wraps: one of the Err values, an expression error…
}

// Error formats the error as name:line:col: message.
func (e *Error) Error() string {
	return e.Template + ":" + strconv.Itoa(e.Line) + ":" + strconv.Itoa(e.Col) + ": " + e.Msg
}

// Unwrap returns the wrapped error.
func (e *Error) Unwrap() error { return e.Err }

// lineIndex maps offsets to lines and columns.
type lineIndex struct {
	name   string
	starts []int
}

func newLineIndex(name, src string) *lineIndex {
	li := &lineIndex{name: name, starts: []int{0}}
	for i := 0; i < len(src); i++ {
		if src[i] == '\n' {
			li.starts = append(li.starts, i+1)
		}
	}
	return li
}

func (li *lineIndex) errorAt(off int, msg string, err error) *Error {
	line := sort.Search(len(li.starts), func(i int) bool { return li.starts[i] > off }) - 1
	line = max(line, 0)
	return &Error{Template: li.name, Line: line + 1, Col: off - li.starts[line] + 1, Msg: msg, Err: err}
}

// exprError places an expression error found at base (the offset of the
// expression's source in the template).
func (li *lineIndex) exprError(base int, err error) error {
	var ee *expr.Error
	if errors.As(err, &ee) {
		return li.errorAt(base+ee.Offset, ee.Msg, err)
	}
	var te *Error
	if errors.As(err, &te) {
		return err
	}
	return li.errorAt(base, err.Error(), err)
}
