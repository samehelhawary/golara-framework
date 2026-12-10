package compiler

import (
	"strings"
)

func init() {
	ifBranches := []string{"elseif", "else"}
	register(
		&Spec{Name: "if", Kind: Block, Args: RequiredArgs, End: "endif", Branches: ifBranches,
			Emit: emitConditional(func(e *emitter, d *Directive) (string, error) {
				return e.expr(d.Args, d.ArgsPos, "@if condition")
			})},
		&Spec{Name: "unless", Kind: Block, Args: RequiredArgs, End: "endunless", Branches: ifBranches,
			Emit: emitConditional(func(e *emitter, d *Directive) (string, error) {
				c, err := e.expr(d.Args, d.ArgsPos, "@unless condition")
				return "!(" + c + ")", err
			})},
		&Spec{Name: "isset", Kind: Block, Args: RequiredArgs, End: "endisset", Branches: ifBranches,
			Emit: emitConditional(func(e *emitter, d *Directive) (string, error) {
				return e.calls("katana.Isset", d)
			})},
		// @empty(x) is a conditional; bare @empty inside @forelse is
		// that block's branch (the parser decides).
		&Spec{Name: "empty", Kind: Block, Args: OptionalArgs, End: "endempty", Branches: ifBranches,
			Check: func(d *Directive) error {
				if !d.HasArgs {
					return &Error{Pos: d.Pos, Msg: "@empty needs a value: @empty(x), or is used inside @forelse"}
				}
				return nil
			},
			Emit: emitConditional(func(e *emitter, d *Directive) (string, error) {
				return e.calls("katana.Empty", d)
			})},
		&Spec{Name: "elseif", Kind: Branch, Args: RequiredArgs},
		&Spec{Name: "else", Kind: Branch},
		&Spec{Name: "switch", Kind: Block, Args: RequiredArgs, End: "endswitch", Branches: []string{"case", "default"},
			Breakable: true, Emit: emitSwitch},
		&Spec{Name: "case", Kind: Branch, Args: RequiredArgs},
		&Spec{Name: "default", Kind: Branch},
	)
	ends("endif", "endunless", "endisset", "endempty", "endswitch")
}

// calls returns fn(a) && fn(b)… for the directive's argument list.
func (e *emitter) calls(fn string, d *Directive) (string, error) {
	xs, err := e.exprList(d.Args, d.ArgsPos, "@"+d.Name+" argument")
	if err != nil {
		return "", err
	}
	for i, x := range xs {
		xs[i] = fn + "(" + x + ")"
	}
	return strings.Join(xs, " && "), nil
}

// branchCond gives the condition of a Branch directive that continues a
// conditional with "else if" (@elseauth, @elsecan…).
type branchCond struct {
	name string
	cond func(e *emitter, br *Directive) (string, error)
}

// emitConditional emits an if statement with its @elseif and @else
// branches, and the branches of more; cond gives the condition of the
// opening directive.
func emitConditional(cond func(e *emitter, d *Directive) (string, error), more ...branchCond) func(e *emitter, d *Directive) error {
	return func(e *emitter, d *Directive) error {
		c, err := cond(e, d)
		if err != nil {
			return err
		}
		if c, err = header(c, d.ArgsPos, "@"+d.Name+" condition"); err != nil {
			return err
		}
		e.at(d.Pos)
		e.printf("if %s {\n", c)
		return e.conditionalRest(d, more)
	}
}

// conditionalRest emits the body and branches of a conditional whose
// "if … {" line is written.
func (e *emitter) conditionalRest(d *Directive, more []branchCond) error {
	if err := e.nodes(d.Body); err != nil {
		return err
	}
	seenElse := false
	for _, br := range d.Branches {
		if seenElse {
			return &Error{Pos: br.Pos, Msg: "@" + br.Name + " after @else"}
		}
		bc := branchCond{name: "elseif", cond: func(e *emitter, br *Directive) (string, error) {
			return e.expr(br.Args, br.ArgsPos, "@elseif condition")
		}}
		for _, m := range more {
			if m.name == br.Name {
				bc = m
			}
		}
		switch br.Name {
		case bc.name:
			c, err := bc.cond(e, br)
			if err != nil {
				return err
			}
			if c, err = header(c, br.ArgsPos, "@"+br.Name+" condition"); err != nil {
				return err
			}
			e.at(br.Pos)
			e.printf("} else if %s {\n", c)
		default:
			seenElse = true
			e.at(br.Pos)
			e.printf("} else {\n")
		}
		if err := e.nodes(br.Body); err != nil {
			return err
		}
	}
	e.printf("}\n")
	return nil
}

func (e *emitter) label(d *Directive) {
	if d.label != "" {
		e.printf("%s:\n", d.label)
	}
}

func emitSwitch(e *emitter, d *Directive) error {
	x, err := e.expr(d.Args, d.ArgsPos, "@switch value")
	if err != nil {
		return err
	}
	if x, err = header(x, d.ArgsPos, "@switch value"); err != nil {
		return err
	}
	for _, n := range d.Body {
		if t, ok := n.(*Text); !ok || strings.TrimSpace(t.Value) != "" {
			return &Error{Pos: n.Position(), Msg: "only @case and @default may follow @switch"}
		}
	}
	e.at(d.Pos)
	e.label(d)
	e.printf("switch %s {\n", x)
	seenDefault := false
	for _, br := range d.Branches {
		e.at(br.Pos)
		if br.Name == "case" {
			xs, err := e.exprList(br.Args, br.ArgsPos, "@case value")
			if err != nil {
				return err
			}
			e.printf("case %s:\n", strings.Join(xs, ", "))
		} else {
			if seenDefault {
				return &Error{Pos: br.Pos, Msg: "a second @default in @switch"}
			}
			seenDefault = true
			e.printf("default:\n")
		}
		if err := e.nodes(caseBody(br.Body)); err != nil {
			return err
		}
	}
	e.printf("}\n")
	return nil
}

// caseBody drops a plain @break ending a case and what follows it (in
// the source framework's PHP that was unreachable; Go cases do not fall
// through).
func caseBody(ns []Node) []Node {
	for i, n := range ns {
		if d, ok := n.(*Directive); ok && d.Name == "break" && !d.HasArgs {
			return ns[:i]
		}
	}
	return ns
}
