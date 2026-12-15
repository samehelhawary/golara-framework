package compiler

import (
	"strconv"
	"strings"
)

// Import paths of the packages helper directives call.
const (
	translationImport = "github.com/samehelhawary/golara-framework/translation"
	ctxdataImport     = "github.com/samehelhawary/golara-framework/ctxdata"
	viteImport        = "github.com/samehelhawary/golara-framework/vite"
)

func init() {
	ifBranches := []string{"elseif", "else"}
	inline := func(name string, args ArgMode, emit func(e *emitter, d *Directive) error) *Spec {
		return &Spec{Name: name, Kind: Inline, Args: args, Emit: emit}
	}
	block := func(name string, args ArgMode, branches []string, emit func(e *emitter, d *Directive) error) *Spec {
		return &Spec{Name: name, Kind: Block, Args: args, End: "end" + strings.ToLower(name), Branches: branches, Emit: emit}
	}
	authBranches := func(elseName string) []string { return []string{elseName, "elseif", "else"} }
	canBranches := []string{"elsecan", "elsecannot", "elsecanany", "elseif", "else"}
	canConds := []branchCond{
		{name: "elsecan", cond: func(e *emitter, d *Directive) (string, error) { return e.canCall("katana.Can", d) }},
		{name: "elsecannot", cond: func(e *emitter, d *Directive) (string, error) {
			c, err := e.canCall("katana.Can", d)
			return "!" + c, err
		}},
		{name: "elsecanany", cond: func(e *emitter, d *Directive) (string, error) { return e.canCall("katana.CanAny", d) }},
	}
	register(
		inline("csrf", NoArgs, emitStmt(func(*emitter, *Directive) (string, error) { return "katana.CSRFField(w)", nil })),
		inline("method", RequiredArgs, emitStmt(func(e *emitter, d *Directive) (string, error) {
			a, err := e.oneArg(d, "a method: @method('PUT')")
			if err != nil {
				return "", err
			}
			m, err := e.valueArg(a, "@method value")
			return "katana.MethodField(w, " + m + ")", err
		})),
		inline("dump", RequiredArgs, emitStmt(func(e *emitter, d *Directive) (string, error) {
			xs, err := e.values(d)
			return "katana.Dump(w, " + strings.Join(xs, ", ") + ")", err
		})),
		inline("dd", RequiredArgs, func(e *emitter, d *Directive) error {
			xs, err := e.values(d)
			if err != nil {
				return err
			}
			e.at(d.Pos)
			e.printf("if katana.Dump(w, %s); true {\nreturn katana.ErrDumped\n}\n", strings.Join(xs, ", "))
			return nil
		}),
		inline("json", RequiredArgs, emitStmt(func(e *emitter, d *Directive) (string, error) { return e.encodeCall("katana.JSON", d) })),
		inline("js", RequiredArgs, emitStmt(func(e *emitter, d *Directive) (string, error) { return e.encodeCall("katana.JS", d) })),
		inline("checked", RequiredArgs, emitAttrFlag("checked")),
		inline("selected", RequiredArgs, emitAttrFlag("selected")),
		inline("disabled", RequiredArgs, emitAttrFlag("disabled")),
		inline("readonly", RequiredArgs, emitAttrFlag("readonly")),
		inline("required", RequiredArgs, emitAttrFlag("required")),
		// @lang('key', …) is inline; bare @lang or @lang(['k' => v])
		// opens a block whose rendered body is the key (@endlang).
		&Spec{Name: "lang", Kind: Block, Args: OptionalArgs, End: "endlang",
			BlockIf: func(d *Directive) bool {
				a := strings.TrimSpace(d.Args)
				return a == "" || strings.HasPrefix(a, "[") && len(splitTop(a)) == 1
			},
			Emit: emitLang},
		inline("choice", RequiredArgs, emitStmt(func(e *emitter, d *Directive) (string, error) { return e.transCall(d, true) })),
		inline("inject", RequiredArgs, emitInject),
		inline("vite", OptionalArgs, emitErrStmt(func(e *emitter, d *Directive) (string, error) {
			v := e.pkg(viteImport, "vite")
			as := e.args(d)
			if strings.TrimSpace(d.Args) == "" {
				return v + ".Render(w, nil)", nil
			}
			if len(as) > 2 {
				return "", &Error{Pos: d.Pos, Msg: "@vite takes entry points and an optional build directory"}
			}
			entries, err := e.stringSlice(as[0], "@vite entry point")
			if err != nil {
				return "", err
			}
			call := v + ".Render(w, " + entries
			if len(as) == 2 {
				dir, err := e.valueArg(as[1], "@vite build directory")
				if err != nil {
					return "", err
				}
				call += ", " + dir
			}
			return call + ")", nil
		})),
		inline("viteReactRefresh", NoArgs, emitErrStmt(func(e *emitter, _ *Directive) (string, error) {
			return e.pkg(viteImport, "vite") + ".ReactRefresh(w)", nil
		})),
		inline("fonts", OptionalArgs, emitErrStmt(func(e *emitter, d *Directive) (string, error) {
			v := e.pkg(viteImport, "vite")
			if strings.TrimSpace(d.Args) == "" {
				return v + ".Fonts(w)", nil
			}
			a, err := e.oneArg(d, "font aliases: @fonts(['Inter'])")
			if err != nil {
				return "", err
			}
			xs, err := e.spreadList(a, "@fonts alias")
			if err != nil {
				return "", err
			}
			return v + ".Fonts(w, " + xs + ")", nil
		})),
		block("env", RequiredArgs, ifBranches, emitConditional(func(e *emitter, d *Directive) (string, error) {
			var xs []string
			for _, a := range e.args(d) {
				x, err := e.spreadList(a, "@env environment")
				if err != nil {
					return "", err
				}
				xs = append(xs, x)
			}
			if len(xs) > 1 && strings.HasSuffix(xs[len(xs)-1], "...") {
				return "", &Error{Pos: d.ArgsPos, Msg: "@env takes environment names or one list of them"}
			}
			return "katana.Env(w, " + strings.Join(xs, ", ") + ")", nil
		})),
		block("production", NoArgs, ifBranches, emitConditional(func(*emitter, *Directive) (string, error) {
			return `katana.Env(w, "production")`, nil
		})),
		block("auth", OptionalArgs, authBranches("elseauth"), emitConditional(authCond(false),
			branchCond{name: "elseauth", cond: authCond(false)})),
		&Spec{Name: "elseauth", Kind: Branch, Args: OptionalArgs},
		block("guest", OptionalArgs, authBranches("elseguest"), emitConditional(authCond(true),
			branchCond{name: "elseguest", cond: authCond(true)})),
		&Spec{Name: "elseguest", Kind: Branch, Args: OptionalArgs},
		block("can", RequiredArgs, canBranches, emitConditional(canConds[0].cond, canConds...)),
		block("cannot", RequiredArgs, canBranches, emitConditional(canConds[1].cond, canConds...)),
		block("canany", RequiredArgs, canBranches, emitConditional(canConds[2].cond, canConds...)),
		&Spec{Name: "elsecan", Kind: Branch, Args: RequiredArgs},
		&Spec{Name: "elsecannot", Kind: Branch, Args: RequiredArgs},
		&Spec{Name: "elsecanany", Kind: Branch, Args: RequiredArgs},
		block("feature", RequiredArgs, ifBranches, emitConditional(featureCond)),
		block("featureany", RequiredArgs, ifBranches, emitConditional(func(e *emitter, d *Directive) (string, error) {
			a, err := e.oneArg(d, "a list of features: @featureany(['a', 'b'])")
			if err != nil {
				return "", err
			}
			names, err := e.stringSlice(a, "@featureany features")
			return "katana.FeatureAny(w, " + names + ")", err
		})),
		block("error", RequiredArgs, ifBranches, emitScoped("message", func(e *emitter, d *Directive) (string, error) {
			as := e.args(d)
			if len(as) > 2 {
				return "", &Error{Pos: d.Pos, Msg: "@error takes a field and an optional error bag"}
			}
			xs := make([]string, len(as))
			for i, a := range as {
				x, err := e.valueArg(a, "@error argument")
				if err != nil {
					return "", err
				}
				xs[i] = x
			}
			return "katana.ErrorMessage(w, " + strings.Join(xs, ", ") + ")", nil
		})),
		block("session", RequiredArgs, ifBranches, emitScoped("value", func(e *emitter, d *Directive) (string, error) {
			a, err := e.oneArg(d, "a session key: @session('status')")
			if err != nil {
				return "", err
			}
			k, err := e.valueArg(a, "@session key")
			return "katana.Session(w, " + k + ")", err
		})),
		block("context", RequiredArgs, ifBranches, emitScoped("value", func(e *emitter, d *Directive) (string, error) {
			a, err := e.oneArg(d, "a context key: @context('trace')")
			if err != nil {
				return "", err
			}
			k, err := e.valueArg(a, "@context key")
			return e.pkg(ctxdataImport, "ctxdata") + ".Get(w.Context(), " + k + ")", err
		})),
	)
	ends("endlang", "endenv", "endproduction", "endauth", "endguest", "endcan", "endcannot", "endcanany",
		"endfeature", "endfeatureany", "enderror", "endsession", "endcontext")
}

// pkg makes the generated file import path and returns the name to use
// for it: the template's own alias when it imports path with @use.
func (e *emitter) pkg(path, name string) string {
	if a, ok := e.imports[path]; ok && a != "" {
		return a
	}
	e.imports[path] = ""
	return name
}

// oneArg returns the only argument of d.
func (e *emitter) oneArg(d *Directive, usage string) (arg, error) {
	as := e.args(d)
	if len(as) != 1 || as[0].src == "" {
		return arg{}, &Error{Pos: d.Pos, Msg: "@" + d.Name + " takes " + usage}
	}
	return as[0], nil
}

// values returns d's arguments as Go values ('…' strings accepted).
func (e *emitter) values(d *Directive) ([]string, error) {
	as := e.args(d)
	out := make([]string, len(as))
	for i, a := range as {
		x, err := e.valueArg(a, "@"+d.Name+" argument")
		if err != nil {
			return nil, err
		}
		out[i] = x
	}
	return out, nil
}

// phpList returns the items of a PHP list literal ['a', 'b'] and true,
// or false when s is not one.
func (e *emitter) phpList(a arg, what string) ([]string, bool, error) {
	s := a.src
	if !strings.HasPrefix(s, "[") || !strings.HasSuffix(s, "]") || topArrow(s[1:len(s)-1]) >= 0 {
		return nil, false, nil
	}
	var out []string
	off := 1
	for _, part := range splitTop(s[1 : len(s)-1]) {
		lead := len(part) - len(strings.TrimLeft(part, " \t\r\n"))
		at := e.t.posAt(a.pos, off+lead)
		off += len(part) + 1
		if strings.TrimSpace(part) == "" {
			continue
		}
		x, err := e.valueArg(arg{src: strings.TrimSpace(part), pos: at}, what)
		if err != nil {
			return nil, true, err
		}
		out = append(out, x)
	}
	return out, true, nil
}

// stringSlice returns a []string expression for a: a PHP list
// ['a', 'b'], one quoted string, or a Go expression of type []string.
func (e *emitter) stringSlice(a arg, what string) (string, error) {
	if xs, ok, err := e.phpList(a, what); ok || err != nil {
		return "[]string{" + strings.Join(xs, ", ") + "}", err
	}
	if v, ok := stringLit(a.src); ok {
		return "[]string{" + strconv.Quote(v) + "}", nil
	}
	return e.expr(a.src, a.pos, what)
}

// spreadList returns variadic arguments for a: a PHP list's items, a
// Go slice spread with "…" (xs...), or one value.
func (e *emitter) spreadList(a arg, what string) (string, error) {
	if xs, ok, err := e.phpList(a, what); ok || err != nil {
		return strings.Join(xs, ", "), err
	}
	if s, ok := strings.CutSuffix(a.src, "..."); ok {
		x, err := e.expr(s, a.pos, what)
		return x + "...", err
	}
	return e.valueArg(a, what)
}

// emitStmt emits the statement stmt returns.
func emitStmt(stmt func(e *emitter, d *Directive) (string, error)) func(e *emitter, d *Directive) error {
	return func(e *emitter, d *Directive) error {
		s, err := stmt(e, d)
		if err != nil {
			return err
		}
		e.at(d.Pos)
		e.printf("%s\n", s)
		return nil
	}
}

// emitErrStmt emits a call returning an error, returned when not nil.
func emitErrStmt(call func(e *emitter, d *Directive) (string, error)) func(e *emitter, d *Directive) error {
	return func(e *emitter, d *Directive) error {
		c, err := call(e, d)
		if err != nil {
			return err
		}
		e.at(d.Pos)
		e.printf("if err := %s; err != nil {\nreturn err\n}\n", c)
		return nil
	}
}

// emitAttrFlag emits @checked(cond) and the like: the attribute name
// when cond holds.
func emitAttrFlag(name string) func(e *emitter, d *Directive) error {
	return func(e *emitter, d *Directive) error {
		c, err := e.expr(d.Args, d.ArgsPos, "@"+d.Name+" condition")
		if err != nil {
			return err
		}
		if c, err = header(c, d.ArgsPos, "@"+d.Name+" condition"); err != nil {
			return err
		}
		e.at(d.Pos)
		e.printf("if %s {\nw.Raw(%q)\n}\n", c, name)
		return nil
	}
}

// emitScoped emits "if local, ok := call; ok {" for @error, @session and
// @context, whose bodies see the value as local (message, value), and
// their branches.
func emitScoped(local string, call func(e *emitter, d *Directive) (string, error)) func(e *emitter, d *Directive) error {
	return func(e *emitter, d *Directive) error {
		c, err := call(e, d)
		if err != nil {
			return err
		}
		name := local
		used := subtreeMentions(d.Body, local)
		for _, br := range d.Branches {
			used = used || subtreeMentions(br.Body, local) || mentions(br.Args, local)
		}
		if !used {
			name = "_"
		}
		e.at(d.Pos)
		e.printf("if %s, ok := %s; ok {\n", name, c)
		return e.conditionalRest(d, nil)
	}
}

func authCond(guest bool) func(e *emitter, d *Directive) (string, error) {
	return func(e *emitter, d *Directive) (string, error) {
		call := "katana.Authenticated(w)"
		if strings.TrimSpace(d.Args) != "" {
			var xs []string
			for _, a := range e.args(d) {
				x, err := e.spreadList(a, "@"+d.Name+" guard")
				if err != nil {
					return "", err
				}
				xs = append(xs, x)
			}
			call = "katana.Authenticated(w, " + strings.Join(xs, ", ") + ")"
		}
		if guest {
			call = "!" + call
		}
		return call, nil
	}
}

// featureCond is the condition of @feature('name') and of
// @feature('name', value), which compares the feature's value.
func featureCond(e *emitter, d *Directive) (string, error) {
	as := e.args(d)
	if len(as) == 0 || len(as) > 2 || as[0].src == "" {
		return "", &Error{Pos: d.Pos, Msg: "@feature takes a feature and an optional value: @feature('beta') or @feature('theme', 'dark')"}
	}
	xs := []string{"w"}
	for i, a := range as {
		what := "@feature name"
		if i == 1 {
			what = "@feature value"
		}
		x, err := e.valueArg(a, what)
		if err != nil {
			return "", err
		}
		xs = append(xs, x)
	}
	return "katana.Feature(" + strings.Join(xs, ", ") + ")", nil
}

// canCall returns fn(w, ability, args...) for @can and @canany: the
// first argument names the ability (abilities for CanAny), the others
// are its arguments; a PHP list of arguments is spread.
func (e *emitter) canCall(fn string, d *Directive) (string, error) {
	as := e.args(d)
	if len(as) == 0 || as[0].src == "" {
		return "", &Error{Pos: d.Pos, Msg: "@" + d.Name + " takes an ability and its arguments"}
	}
	var first string
	var err error
	if fn == "katana.CanAny" {
		first, err = e.stringSlice(as[0], "@"+d.Name+" abilities")
	} else {
		first, err = e.valueArg(as[0], "@"+d.Name+" ability")
	}
	if err != nil {
		return "", err
	}
	xs := []string{"w", first}
	for _, a := range as[1:] {
		x, err := e.spreadList(a, "@"+d.Name+" argument")
		if err != nil {
			return "", err
		}
		xs = append(xs, x)
	}
	return fn + "(" + strings.Join(xs, ", ") + ")", nil
}

// encodeCall returns fn(w, value[, flags]) for @json and @js.
func (e *emitter) encodeCall(fn string, d *Directive) (string, error) {
	as := e.args(d)
	switch {
	case len(as) == 3:
		return "", &Error{Pos: as[2].pos, Msg: "@" + d.Name + ": Go's JSON encoder has no depth limit"}
	case len(as) > 3:
		return "", &Error{Pos: d.Pos, Msg: "@" + d.Name + " takes a value and optional flags"}
	}
	xs, err := e.values(d)
	if err != nil {
		return "", err
	}
	return fn + "(w, " + strings.Join(xs, ", ") + ")", nil
}

// transCall returns the unescaped output of a translation (@lang,
// @choice): the source framework echoes translation lines raw.
func (e *emitter) transCall(d *Directive, choice bool) (string, error) {
	tr := e.pkg(translationImport, "translation")
	as := e.args(d)
	lo, hi := 1, 3
	if choice {
		lo, hi = 2, 4
	}
	if len(as) < lo || len(as) > hi || as[0].src == "" {
		usage := "a key, replacements and a locale: @lang('auth.failed', ['name' => n])"
		if choice {
			usage = "a key, a number, replacements and a locale: @choice('apples', n)"
		}
		return "", &Error{Pos: d.Pos, Msg: "@" + d.Name + " takes " + usage}
	}
	key, err := e.valueArg(as[0], "@"+d.Name+" key")
	if err != nil {
		return "", err
	}
	ctx := "w.Context()"
	args := []string{ctx, key}
	rest := as[1:]
	if choice {
		n, err := e.expr(rest[0].src, rest[0].pos, "@choice number")
		if err != nil {
			return "", err
		}
		args = append(args, n)
		rest = rest[1:]
	}
	if len(rest) > 0 {
		r, err := e.phpMap(rest[0], tr+".Args", "@"+d.Name+" replacements")
		if err != nil {
			return "", err
		}
		if r != "" {
			args = append(args, r)
		}
	}
	if len(rest) > 1 {
		loc, err := e.valueArg(rest[1], "@"+d.Name+" locale")
		if err != nil {
			return "", err
		}
		args[0] = tr + ".WithLocale(w.Context(), " + loc + ")"
	}
	fn := ".T("
	if choice {
		fn = ".Choice("
	}
	return "katana.Unescaped(w, " + tr + fn + strings.Join(args, ", ") + "))", nil
}

// phpMap returns typ{"k": v, …} for a PHP array ['k' => v, …] (empty
// for []), or a as a Go expression.
func (e *emitter) phpMap(a arg, typ, what string) (string, error) {
	s := a.src
	if s == "[]" {
		return "", nil
	}
	if !strings.HasPrefix(s, "[") || !strings.HasSuffix(s, "]") {
		return e.expr(s, a.pos, what)
	}
	var items []string
	off := 1
	for _, part := range splitTop(s[1 : len(s)-1]) {
		lead := len(part) - len(strings.TrimLeft(part, " \t\r\n"))
		at := e.t.posAt(a.pos, off+lead)
		off += len(part) + 1
		item := strings.TrimSpace(part)
		if item == "" {
			continue
		}
		k := topArrow(item)
		if k < 0 {
			return "", &Error{Pos: at, Msg: "invalid " + what + ": expected 'key' => value"}
		}
		key, err := e.valueArg(arg{src: strings.TrimSpace(item[:k]), pos: at}, what)
		if err != nil {
			return "", err
		}
		val, err := e.expr(item[k+2:], e.t.posAt(at, k+2), what)
		if err != nil {
			return "", err
		}
		items = append(items, key+": "+val)
	}
	return typ + "{" + strings.Join(items, ", ") + "}", nil
}

// emitInject emits @inject(name, Type): name resolved from the
// container. A quoted name is accepted; the type is Go.
func emitInject(e *emitter, d *Directive) error {
	as := e.args(d)
	if len(as) != 2 {
		return &Error{Pos: d.Pos, Msg: "@inject takes a variable name and a Go type: @inject(metrics, *services.Metrics)"}
	}
	name := as[0].src
	if v, ok := stringLit(name); ok {
		name = v
	}
	name = strings.TrimPrefix(name, "$")
	if !isIdent(name) {
		return &Error{Pos: as[0].pos, Msg: "@inject: " + strconv.Quote(as[0].src) + " is not a variable name"}
	}
	typ, err := typeExpr(as[1].src)
	if err != nil {
		return &Error{Pos: as[1].pos, Msg: "invalid Go @inject type: expected a Go type such as *services.Metrics"}
	}
	errVar := "__err" + strconv.Itoa(e.id())
	e.at(d.Pos)
	e.printf("%s, %s := katana.Inject[%s](w)\nif %s != nil {\nreturn %s\n}\n_ = %s\n", name, errVar, typ, errVar, errVar, name)
	return nil
}

// emitLang emits @lang: inline with a key, or the block form, which
// translates its rendered body, trimmed, with the optional replacements.
func emitLang(e *emitter, d *Directive) error {
	if d.EndName == "" {
		return emitStmt(func(e *emitter, d *Directive) (string, error) { return e.transCall(d, false) })(e, d)
	}
	tr := e.pkg(translationImport, "translation")
	args := ""
	if a := strings.TrimSpace(d.Args); a != "" {
		r, err := e.phpMap(arg{src: a, pos: d.ArgsPos}, tr+".Args", "@lang replacements")
		if err != nil {
			return err
		}
		if r != "" {
			args = ", " + r
		}
	}
	m := "__m" + strconv.Itoa(e.id())
	e.at(d.Pos)
	e.printf("{\n%s := w.Mark()\n", m)
	if err := e.nodes(d.Body); err != nil {
		return err
	}
	e.printf("katana.Unescaped(w, %s.T(w.Context(), strings.TrimSpace(string(w.TakeHTML(%s)))%s))\n}\n", tr, m, args)
	e.pkg("strings", "strings")
	return nil
}
