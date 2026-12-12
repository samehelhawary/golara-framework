package compiler

import (
	"fmt"
	"strconv"
	"strings"
)

func init() {
	register(
		&Spec{Name: "for", Kind: Block, Args: RequiredArgs, End: "endfor", Breakable: true, Loop: true, Emit: emitFor},
		&Spec{Name: "foreach", Kind: Block, Args: RequiredArgs, End: "endforeach", Breakable: true, Loop: true,
			Check: checkForeach, Emit: emitForeach},
		&Spec{Name: "forelse", Kind: Block, Args: RequiredArgs, End: "endforelse", Branches: []string{"empty"},
			Breakable: true, Loop: true, Check: checkForeach, Emit: emitForeach},
		&Spec{Name: "while", Kind: Block, Args: RequiredArgs, End: "endwhile", Breakable: true, Loop: true, Emit: emitWhile},
		&Spec{Name: "break", Kind: Inline, Args: OptionalArgs, Emit: emitJump},
		&Spec{Name: "continue", Kind: Inline, Args: OptionalArgs, Emit: emitJump},
	)
	ends("endfor", "endforeach", "endforelse", "endwhile")
}

func emitFor(e *emitter, d *Directive) error {
	clause, err := e.forClause(d.Args, d.ArgsPos)
	if err != nil {
		return err
	}
	e.at(d.Pos)
	e.label(d)
	e.printf("for %s {\n", clause)
	if err := e.nodes(d.Body); err != nil {
		return err
	}
	e.printf("}\n")
	return nil
}

func emitWhile(e *emitter, d *Directive) error {
	c, err := e.expr(d.Args, d.ArgsPos, "@while condition")
	if err != nil {
		return err
	}
	if c, err = header(c, d.ArgsPos, "@while condition"); err != nil {
		return err
	}
	e.at(d.Pos)
	e.label(d)
	e.printf("for %s {\n", c)
	if err := e.nodes(d.Body); err != nil {
		return err
	}
	e.printf("}\n")
	return nil
}

type foreachArgs struct {
	iter, key, val string
	iterOff        int
}

// checkForeach parses "items as v", "items as k => v" or "items as k, v".
func checkForeach(d *Directive) error {
	malformed := &Error{Pos: d.Pos, Msg: "Malformed @" + d.Name + " statement."}
	if !d.HasArgs {
		return malformed
	}
	from, to := lastTopAs(d.Args)
	if from < 0 {
		return malformed
	}
	iter := strings.TrimSpace(d.Args[:from])
	target := strings.TrimSpace(d.Args[to:])
	if iter == "" || target == "" {
		return malformed
	}
	fa := &foreachArgs{iter: iter, iterOff: strings.Index(d.Args, iter)}
	key, val, pair := strings.Cut(target, "=>")
	if !pair {
		key, val, pair = strings.Cut(target, ",")
	}
	if pair {
		fa.key, fa.val = strings.TrimSpace(key), strings.TrimSpace(val)
		if !isIdent(fa.key) {
			return &Error{Pos: d.Pos, Msg: "Malformed @" + d.Name + " statement: " + strconv.Quote(fa.key) + " is not a Go identifier."}
		}
	} else {
		fa.val = target
	}
	if !isIdent(fa.val) {
		return &Error{Pos: d.Pos, Msg: "Malformed @" + d.Name + " statement: " + strconv.Quote(fa.val) + " is not a Go identifier."}
	}
	d.data = fa
	return nil
}

func emitForeach(e *emitter, d *Directive) error {
	fa := d.data.(*foreachArgs)
	iterPos := e.t.posAt(d.ArgsPos, fa.iterOff)
	iter, err := e.expr(fa.iter, iterPos, "@"+d.Name+" expression")
	if err != nil {
		return err
	}
	if iter, err = header(iter, iterPos, "@"+d.Name+" expression"); err != nil {
		return err
	}
	var vars string
	switch {
	case (fa.key == "" || fa.key == "_") && fa.val == "_":
		vars = ""
	case fa.val == "_":
		vars = fa.key + " := "
	case fa.key == "":
		vars = "_, " + fa.val + " := "
	default:
		vars = fa.key + ", " + fa.val + " := "
	}
	if len(d.Branches) > 1 {
		return &Error{Pos: d.Branches[1].Pos, Msg: "a second @empty in @forelse"}
	}
	// The flag is only needed when @forelse has an @empty branch.
	forelse := d.Name == "forelse" && len(d.Branches) == 1
	scoped := forelse || d.pushLoop
	e.at(d.Pos)
	if scoped {
		e.printf("{\n")
	}
	if forelse {
		e.printf("__empty%d := true\n", d.id)
	}
	src := iter
	if d.pushLoop {
		src = fmt.Sprintf("__items%d", d.id)
		e.printf("%s := %s\nloop := w.PushLoop(len(%s))\n", src, iter, src)
	}
	e.label(d)
	e.printf("for %srange %s {\n", vars, src)
	if forelse {
		e.printf("__empty%d = false\n", d.id)
	}
	if d.pushLoop {
		e.printf("loop.Next()\n")
	}
	// Go rejects unused loop variables; templates often name ones
	// they do not use.
	for _, v := range []string{fa.key, fa.val} {
		if v != "" && v != "_" && !subtreeMentions(d.Body, v) {
			e.printf("_ = %s\n", v)
		}
	}
	if err := e.nodes(d.Body); err != nil {
		return err
	}
	e.printf("}\n")
	if d.pushLoop {
		e.printf("w.PopLoop()\n")
	}
	if forelse {
		e.at(d.Branches[0].Pos)
		e.printf("if __empty%d {\n", d.id)
		if err := e.nodes(d.Branches[0].Body); err != nil {
			return err
		}
		e.printf("}\n")
	}
	if scoped {
		e.printf("}\n")
	}
	return nil
}

// jumpLevel reads @break(n)/@continue(n): a number is a level (at least
// 1, as in the source framework), anything else a condition.
func jumpLevel(d *Directive) (int, bool) {
	if !d.HasArgs {
		return 1, true
	}
	n, err := strconv.Atoi(strings.TrimSpace(d.Args))
	if err != nil {
		return 0, false
	}
	return max(1, n), true
}

// resolveLevel finds the construct a @break or @continue leaves.
func (e *emitter) resolveLevel(d *Directive, stack []*Directive) error {
	level, numeric := jumpLevel(d)
	if !numeric {
		level = 1
	}
	count, pops := 0, 0
	for i := len(stack) - 1; i >= 0; i-- {
		s := stack[i]
		if (d.Name == "break" && s.spec.Breakable) || (d.Name == "continue" && s.spec.Loop) {
			count++
			if count == level {
				if level > 1 {
					s.label = fmt.Sprintf("__L%d", s.id)
					d.target, d.pops = s, pops
				}
				return nil
			}
		}
		if s.pushLoop {
			pops++
		}
	}
	what := "loops"
	if d.Name == "break" {
		what = "loops or @switch blocks"
	}
	if level == 1 {
		where := "a loop"
		if d.Name == "break" {
			where = "a loop or @switch"
		}
		return &Error{Pos: d.Pos, Msg: "@" + d.Name + " outside " + where}
	}
	return &Error{Pos: d.Pos, Msg: fmt.Sprintf("@%s(%d) needs %d enclosing %s, found %d", d.Name, level, level, what, count)}
}

func emitJump(e *emitter, d *Directive) error {
	stmt := d.Name
	if d.target != nil {
		stmt += " " + d.target.label
	}
	stmt = strings.Repeat("w.PopLoop()\n", d.pops) + stmt + "\n"
	e.at(d.Pos)
	if _, numeric := jumpLevel(d); numeric {
		e.printf("%s", stmt)
		return nil
	}
	c, err := e.expr(d.Args, d.ArgsPos, "@"+d.Name+" condition")
	if err != nil {
		return err
	}
	if c, err = header(c, d.ArgsPos, "@"+d.Name+" condition"); err != nil {
		return err
	}
	e.printf("if %s {\n%s}\n", c, stmt)
	return nil
}
