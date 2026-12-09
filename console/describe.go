package console

import (
	"context"
	"fmt"
	"strings"
)

func (a *Application) longVersion() string {
	if a.version == "" {
		return a.name
	}
	return a.name + " <info>" + a.version + "</info>"
}

func describe(c Command) string {
	if d, ok := c.(Describer); ok {
		return d.Description()
	}
	return ""
}

func hidden(c Command) bool {
	h, ok := c.(Hider)
	return ok && h.Hidden()
}

// optionSynopsis renders an option for help output, such as
// "-o, --only[=ONLY]".
func optionSynopsis(o Option) string {
	var b strings.Builder
	if o.Shortcut != "" {
		b.WriteString("-" + o.Shortcut + ", ")
	} else {
		b.WriteString("    ")
	}
	b.WriteString("--" + o.Name)
	if o.AcceptValue {
		b.WriteString("[=" + strings.ToUpper(o.Name) + "]")
	}
	if o.Negatable {
		b.WriteString("|--no-" + o.Name)
	}
	return b.String()
}

func defaultNote(def string, defs []string) string {
	switch {
	case len(defs) > 0:
		q := make([]string, len(defs))
		for i, d := range defs {
			q[i] = fmt.Sprintf("%q", d)
		}
		return " <comment>[default: [" + Escape(strings.Join(q, ",")) + "]]</comment>"
	case def != "":
		return " <comment>[default: " + Escape(fmt.Sprintf("%q", def)) + "]</comment>"
	}
	return ""
}

// twoColumns writes "  <info>left</info>  description" rows aligned on width.
func twoColumns(out *Output, width int, left, right string) {
	pad := strings.Repeat(" ", max(width-Width(left), 0)+2)
	out.Writeln("  <info>" + Escape(left) + "</info>" + pad + right)
}

func (a *Application) describeCommand(out *Output, r *registered) {
	def := r.def.withGlobals()
	width := 0
	for _, arg := range def.Arguments {
		width = max(width, Width(arg.Name))
	}
	for _, o := range def.Options {
		width = max(width, Width(optionSynopsis(o)))
	}

	if d := describe(r.cmd); d != "" {
		out.Writeln("<comment>Description:</comment>")
		out.Writeln("  " + d)
		out.Writeln("")
	}
	out.Writeln("<comment>Usage:</comment>")
	out.Writeln("  " + Escape(r.def.Synopsis(true)))
	if al, ok := r.cmd.(Aliaser); ok {
		for _, alias := range al.Aliases() {
			out.Writeln("  " + alias)
		}
	}
	out.Writeln("")
	if len(def.Arguments) > 0 {
		out.Writeln("<comment>Arguments:</comment>")
		for _, arg := range def.Arguments {
			twoColumns(out, width, arg.Name, arg.Description+defaultNote(arg.Default, arg.DefaultArray))
		}
		out.Writeln("")
	}
	out.Writeln("<comment>Options:</comment>")
	for _, o := range def.Options {
		desc := o.Description + defaultNote(o.Default, o.DefaultArray)
		if o.Array {
			desc += " <comment>(multiple values allowed)</comment>"
		}
		twoColumns(out, width, optionSynopsis(o), desc)
	}
	if h, ok := r.cmd.(Helper); ok && h.Help() != "" {
		out.Writeln("")
		out.Writeln("<comment>Help:</comment>")
		for _, line := range strings.Split(h.Help(), "\n") {
			out.Writeln("  " + line)
		}
	}
}

func (a *Application) describeApplication(out *Output, namespace string, raw bool) error {
	regs := a.sorted()
	var visible []*registered
	for _, r := range regs {
		if hidden(r.cmd) {
			continue
		}
		if namespace != "" && !strings.HasPrefix(r.def.Name, namespace+":") {
			continue
		}
		visible = append(visible, r)
	}
	if namespace != "" && len(visible) == 0 {
		return &InputError{msg: fmt.Sprintf("There are no commands defined in the %q namespace.", namespace)}
	}
	if raw {
		width := 0
		for _, r := range visible {
			width = max(width, Width(r.def.Name))
		}
		for _, r := range visible {
			out.Writeln(Escape(r.def.Name) + strings.Repeat(" ", width-Width(r.def.Name)+1) + describe(r.cmd))
		}
		return nil
	}

	width := 0
	for _, r := range visible {
		width = max(width, Width(r.def.Name))
	}
	for _, o := range GlobalOptions {
		width = max(width, Width(optionSynopsis(o)))
	}

	out.Writeln(a.longVersion())
	out.Writeln("")
	out.Writeln("<comment>Usage:</comment>")
	out.Writeln("  command [options] [arguments]")
	out.Writeln("")
	out.Writeln("<comment>Options:</comment>")
	for _, o := range GlobalOptions {
		twoColumns(out, width, optionSynopsis(o), o.Description)
	}
	out.Writeln("")
	if namespace != "" {
		out.Writeln(`<comment>Available commands for the "` + namespace + `" namespace:</comment>`)
	} else {
		out.Writeln("<comment>Available commands:</comment>")
	}

	// Commands without a namespace come first, then one block per namespace.
	var global []*registered
	groups := map[string][]*registered{}
	var order []string
	for _, r := range visible {
		ns, _, ok := strings.Cut(r.def.Name, ":")
		if !ok {
			global = append(global, r)
			continue
		}
		if _, seen := groups[ns]; !seen {
			order = append(order, ns)
		}
		groups[ns] = append(groups[ns], r)
	}
	for _, r := range global {
		twoColumns(out, width, r.def.Name, describe(r.cmd))
	}
	for _, ns := range order {
		if namespace == "" {
			out.Writeln(" <comment>" + Escape(ns) + "</comment>")
		}
		for _, r := range groups[ns] {
			twoColumns(out, width, r.def.Name, describe(r.cmd))
		}
	}
	return nil
}

type listCommand struct{ app *Application }

func (c *listCommand) Signature() string {
	return "list {namespace? : The namespace name} {--raw : To output raw command list}"
}

func (c *listCommand) Description() string { return "List commands" }

func (c *listCommand) Handle(_ context.Context, io *IO) error {
	return c.app.describeApplication(io.Output(), io.Argument("namespace"), io.OptionBool("raw"))
}

type helpCommand struct{ app *Application }

func (c *helpCommand) Signature() string {
	return "help {command_name=help : The command name}"
}

func (c *helpCommand) Description() string { return "Display help for a command" }

func (c *helpCommand) Handle(_ context.Context, io *IO) error {
	r, err := c.app.find(io.Argument("command_name"), true)
	if err != nil {
		return err
	}
	c.app.describeCommand(io.Output(), r)
	return nil
}
