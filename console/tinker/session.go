package tinker

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/internal/term"
	"github.com/samehelhawary/golara-framework/katana/expr"
)

// session is one run of the console: its variables, the last result and
// the functions expressions can call. It is the expr.Env of every line.
type session struct {
	app         App
	out, errOut *console.Output
	conn        string // the database connection; "" is the default one

	vars    map[string]any
	last    any
	hasLast bool

	funcs map[string]expr.Func
	docs  []funcDoc // console functions, then the application's
}

func newSession(app App, out, errOut *console.Output, extra []funcDoc) *session {
	s := &session{app: app, out: out, errOut: errOut, vars: map[string]any{}}
	s.docs = append(s.builtinFuncs(), s.modelFuncs()...)
	s.funcs = make(map[string]expr.Func, len(s.docs)+len(extra))
	for _, f := range s.docs {
		s.funcs[f.name] = f.fn
	}
	for _, f := range extra {
		if _, ok := s.funcs[f.name]; ok {
			s.docs = slices.DeleteFunc(s.docs, func(d funcDoc) bool { return d.name == f.name })
		}
		s.funcs[f.name] = f.fn
		s.docs = append(s.docs, f)
	}
	return s
}

// Var implements expr.Env: session variables and _, the last result.
func (s *session) Var(name string) (any, bool) {
	if name == "_" {
		return s.last, s.hasLast
	}
	v, ok := s.vars[name]
	return v, ok
}

// Func implements expr.Env.
func (s *session) Func(name string) (expr.Func, bool) {
	f, ok := s.funcs[name]
	return f, ok
}

type loopConfig struct {
	interactive bool          // show prompts and print a new line at the end
	history     *term.History // receives every line entered, or nil
	// readLine, when set, reads the lines instead of the input reader: the
	// line editor. It returns io.EOF at the end of the input and
	// term.ErrInterrupted when the line was dropped.
	readLine func(prompt string) (string, error)
}

// lines returns the function that reads the next line, without its line
// ending; eof reports the end of the input, after the last line.
func (s *session) lines(r io.Reader, cfg loopConfig) func(prompt string) (line string, eof bool, err error) {
	if cfg.readLine != nil {
		return func(prompt string) (string, bool, error) {
			line, err := cfg.readLine(prompt)
			if errors.Is(err, io.EOF) {
				return "", true, nil
			}
			return line, false, err
		}
	}
	in := bufio.NewReader(r)
	return func(prompt string) (string, bool, error) {
		if cfg.interactive {
			s.out.Write(prompt)
		}
		line, err := in.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", false, err
		}
		eof := err != nil
		if eof && line == "" && cfg.interactive {
			s.out.Writeln("")
		}
		line = strings.TrimRight(line, "\r\n")
		if cfg.history != nil {
			_ = cfg.history.Add(line) // the history file is best effort
		}
		return line, eof, nil
	}
}

// run reads and evaluates inputs from r until the end of the input or an
// exit command. It returns the number of inputs that failed.
func (s *session) run(ctx context.Context, r io.Reader, cfg loopConfig) int {
	next := s.lines(r, cfg)
	failed := 0
	var buf strings.Builder
	for {
		prompt := "> "
		if buf.Len() > 0 {
			prompt = "… "
		}
		line, eof, err := next(prompt)
		if errors.Is(err, term.ErrInterrupted) {
			buf.Reset()
			continue
		}
		if err != nil {
			s.printError(err)
			return failed + 1
		}
		if eof && line == "" && buf.Len() == 0 {
			return failed
		}
		if cont, ok := strings.CutSuffix(line, `\`); ok && !eof {
			buf.WriteString(cont)
			buf.WriteByte('\n')
			continue
		}
		buf.WriteString(line)
		input := buf.String()
		if incomplete(input) && !eof {
			buf.WriteByte('\n')
			continue
		}
		buf.Reset()
		input = strings.TrimSpace(input)
		if input == "" || strings.HasPrefix(input, "#") || strings.HasPrefix(input, "//") {
			if eof {
				return failed
			}
			continue
		}
		switch input {
		case "exit", "quit", ":q", ":quit", ":exit":
			return failed
		}
		if !s.eval(ctx, input) {
			failed++
		}
		if eof {
			return failed
		}
	}
}

// completions returns the names Tab completes: the session variables,
// the console and template functions and the console commands.
func (s *session) completions(string) []string {
	out := slices.Collect(maps.Keys(s.vars))
	for _, f := range s.docs {
		out = append(out, f.name)
	}
	out = append(out, expr.Builtins()...)
	return append(out, ":help", ":funcs", ":vars", ":clear", "exit", "quit")
}

// eval evaluates one input (a console command, an assignment or an
// expression), prints the result or the error and reports success.
func (s *session) eval(ctx context.Context, input string) bool {
	input = strings.TrimSpace(input)
	if strings.HasPrefix(input, ":") {
		return s.command(input)
	}
	name, src, isAssign := splitAssignment(input)
	if isAssign {
		if err := validName(name); err != nil {
			s.printError(err)
			return false
		}
	}
	e, err := expr.Parse(src)
	if err != nil {
		s.printError(err)
		return false
	}
	v, err := e.Eval(ctx, s)
	if err != nil {
		s.printError(err)
		return false
	}
	if isAssign {
		s.vars[name] = v
	}
	s.last, s.hasLast = v, true
	s.print(v)
	return true
}

func (s *session) printError(err error) {
	s.errOut.Writeln("<error>Error:</error> " + console.Escape(err.Error()))
}

// command runs a console command such as :help.
func (s *session) command(input string) bool {
	switch input {
	case ":help", ":h", ":?":
		s.help()
	case ":funcs":
		s.listFuncs()
	case ":vars":
		s.listVars()
	case ":clear":
		clear(s.vars)
		s.last, s.hasLast = nil, false
		s.out.Writeln("<comment>Variables cleared.</comment>")
	default:
		s.printError(fmt.Errorf("unknown command %s (try :help)", input))
		return false
	}
	return true
}

func (s *session) banner() {
	s.out.Writeln("<info>" + console.Escape(s.appName()) + "</info> interactive console (Golara " + console.Escape(s.app.Version()) + ", " + console.Escape(s.app.Environment()) + ")")
	s.out.Writeln("Expressions use the template expression language. Type <comment>:help</comment> for help, <comment>exit</comment> to quit.")
}

func (s *session) help() {
	s.out.Writeln("<comment>Input:</comment>")
	for _, l := range [][2]string{
		{"expr", "evaluate an expression and print its value"},
		{"name = expr", "evaluate and store the value in a session variable"},
		{"_", "the last result"},
		{`line \`, "continue on the next line (open brackets and quotes continue too)"},
	} {
		s.out.Writeln("  <info>" + console.Escape(l[0]) + "</info>  " + console.Escape(l[1]))
	}
	s.out.Writeln("<comment>Commands:</comment>")
	for _, l := range [][2]string{
		{":help", "this help"},
		{":funcs", "list every function"},
		{":vars", "list the session variables"},
		{":clear", "forget the session variables and _"},
		{"exit, quit, :q", "leave (or Ctrl+D)"},
	} {
		s.out.Writeln("  <info>" + console.Escape(l[0]) + "</info>  " + console.Escape(l[1]))
	}
	s.out.Writeln("<comment>Keys (in a terminal):</comment>")
	for _, l := range [][2]string{
		{"Up, Down", "browse the history"},
		{"Tab", "complete a function, variable or command name"},
		{"Ctrl+A, Ctrl+E", "go to the start or the end of the line"},
		{"Ctrl+U, Ctrl+K, Ctrl+W", "delete to the start, to the end, the word before the cursor"},
		{"Ctrl+C", "drop the current input"},
		{"Ctrl+D", "leave, on an empty line"},
	} {
		s.out.Writeln("  <info>" + console.Escape(l[0]) + "</info>  " + console.Escape(l[1]))
	}
	s.out.Writeln("<comment>Functions:</comment>")
	for _, f := range s.docs {
		doc := f.doc
		if doc == "" {
			doc = f.name + "(…)"
		}
		s.out.Writeln("  " + console.Escape(doc))
	}
	s.out.Writeln("<comment>Template functions:</comment> " + strings.Join(expr.Builtins(), ", "))
}

func (s *session) listFuncs() {
	names := make([]string, 0, len(s.docs))
	for _, f := range s.docs {
		names = append(names, f.name)
	}
	slices.Sort(names)
	s.out.Writeln("<comment>Console:</comment> " + strings.Join(names, ", "))
	s.out.Writeln("<comment>Template:</comment> " + strings.Join(expr.Builtins(), ", "))
}

func (s *session) listVars() {
	if len(s.vars) == 0 && !s.hasLast {
		s.out.Writeln("<comment>No variables.</comment>")
		return
	}
	for _, name := range slices.Sorted(maps.Keys(s.vars)) {
		s.out.Writeln("<info>" + name + "</info> = " + console.Escape(summary(s.vars[name])))
	}
	if s.hasLast {
		s.out.Writeln("<info>_</info> = " + console.Escape(summary(s.last)))
	}
}

// splitAssignment splits "name = expr" into the name and the expression.
// "a == b", "a => b" and inputs that do not start with a name are not
// assignments; a leading $ on the name is allowed.
func splitAssignment(input string) (name, src string, ok bool) {
	i := 0
	if strings.HasPrefix(input, "$") {
		i = 1
	}
	j := i
	for j < len(input) {
		r, size := utf8.DecodeRuneInString(input[j:])
		if r != '_' && !unicode.IsLetter(r) && (j == i || !unicode.IsDigit(r)) {
			break
		}
		j += size
	}
	if j == i {
		return "", input, false
	}
	k := j
	for k < len(input) && (input[k] == ' ' || input[k] == '\t') {
		k++
	}
	if k >= len(input) || input[k] != '=' {
		return "", input, false
	}
	if k+1 < len(input) && (input[k+1] == '=' || input[k+1] == '>') {
		return "", input, false
	}
	return input[i:j], strings.TrimSpace(input[k+1:]), true
}

// reserved are the words a variable cannot be named.
var reserved = []string{"_", "true", "false", "nil", "null", "and", "or", "not", "exit", "quit"}

// validName reports whether name can be a session variable.
func validName(name string) error {
	if slices.Contains(reserved, strings.ToLower(name)) {
		return fmt.Errorf("cannot assign to %s: it is a reserved name", name)
	}
	return nil
}

// incomplete reports whether src has an open bracket or an unterminated
// string, so the input continues on the next line.
func incomplete(src string) bool {
	depth := 0
	var quote byte
	for i := 0; i < len(src); i++ {
		c := src[i]
		if quote != 0 {
			switch {
			case c == '\\' && quote != '`':
				i++
			case c == quote:
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'', '`':
			quote = c
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		}
	}
	return quote != 0 || depth > 0
}
