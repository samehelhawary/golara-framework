package console

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// GlobalOptions returns the options Bind adds to every command
// definition, matching the options the source framework's console
// application accepts everywhere. It is a new slice on every call.
func GlobalOptions() []Option { return slices.Clone(globalOptions) }

var globalOptions = []Option{
	{Name: "help", Shortcut: "h", Description: "Display help for the given command. When no command is given display help for the <info>list</info> command"},
	{Name: "quiet", Shortcut: "q", Description: "Do not output any message"},
	{Name: "version", Shortcut: "V", Description: "Display this application version"},
	{Name: "ansi", Negatable: true, Description: "Force (or disable --no-ansi) ANSI output"},
	{Name: "no-interaction", Shortcut: "n", Description: "Do not ask any interactive question"},
	{Name: "env", AcceptValue: true, Description: "The environment the command should run under"},
	{Name: "verbose", Shortcut: "v|vv|vvv", Description: "Increase the verbosity of messages: 1 for normal output, 2 for more verbose output and 3 for debug"},
}

// InputError is returned by Bind when the command line does not match the
// definition: an unknown option, a missing argument, too many arguments.
type InputError struct{ msg string }

func (e *InputError) Error() string { return e.msg }

func inputErrorf(format string, args ...any) error {
	return &InputError{msg: fmt.Sprintf(format, args...)}
}

// optValue is the state of one option after binding.
type optValue struct {
	given  bool
	value  string // last value for scalar options; "" for flags
	hasVal bool   // a value was passed (--opt=x or --opt x)
	values []string
	count  int // occurrences, used by --verbose
	negate bool
}

// Input is a command line bound to a Definition.
type Input struct {
	def  Definition
	args map[string][]string
	opts map[string]*optValue
}

// Bind parses argv (without the command name) against d plus GlobalOptions.
//
// It follows the source framework's console rules: --opt=value and
// --opt value, -o value and -ovalue, bundled flags such as -abc, repeated
// array options, and "--" to end option parsing.
func (d Definition) Bind(argv []string) (*Input, error) {
	in, missing, err := d.bind(argv)
	if err != nil {
		return nil, err
	}
	if len(missing) > 0 {
		return nil, missingError(missing)
	}
	return in, nil
}

func missingError(missing []string) error {
	return inputErrorf("Not enough arguments (missing: %q).", strings.Join(missing, ", "))
}

// withGlobals returns a copy of d that includes GlobalOptions.
func (d Definition) withGlobals() Definition {
	out := Definition{Name: d.Name, Arguments: d.Arguments}
	out.Options = make([]Option, 0, len(d.Options)+len(globalOptions))
	out.Options = append(out.Options, d.Options...)
	for _, g := range globalOptions {
		out.AddOption(g)
	}
	return out
}

// bind binds argv and reports missing required arguments separately, so the
// application can prompt for them.
func (d Definition) bind(argv []string) (*Input, []string, error) {
	def := d.withGlobals()
	in := &Input{def: def, args: map[string][]string{}, opts: make(map[string]*optValue, len(def.Options))}
	var positional []string
	parseOptions := true

	for i := 0; i < len(argv); i++ {
		tok := argv[i]
		next := func() (string, bool) {
			if i+1 < len(argv) {
				n := argv[i+1]
				if n == "" || n[0] != '-' {
					i++
					return n, true
				}
			}
			return "", false
		}
		switch {
		case !parseOptions:
			positional = append(positional, tok)
		case tok == "--":
			parseOptions = false
		case strings.HasPrefix(tok, "--"):
			if err := in.longOption(tok[2:], next); err != nil {
				return nil, nil, err
			}
		case len(tok) > 1 && tok[0] == '-':
			if err := in.shortOption(tok[1:], next); err != nil {
				return nil, nil, err
			}
		default:
			positional = append(positional, tok)
		}
	}

	missing, err := in.bindArguments(positional)
	if err != nil {
		return nil, nil, err
	}
	return in, missing, nil
}

func (in *Input) bindArguments(positional []string) ([]string, error) {
	args := in.def.Arguments
	i := 0
	for _, a := range args {
		if i >= len(positional) {
			break
		}
		if a.Array {
			in.args[a.Name] = append([]string(nil), positional[i:]...)
			i = len(positional)
			break
		}
		in.args[a.Name] = []string{positional[i]}
		i++
	}
	if i < len(positional) {
		if len(args) == 0 {
			return nil, inputErrorf("No arguments expected for %q command, got %q.", in.def.Name, positional[i])
		}
		names := make([]string, len(args))
		for j, a := range args {
			names[j] = strconv.Quote(a.Name)
		}
		return nil, inputErrorf("Too many arguments, expected arguments %s.", strings.Join(names, " "))
	}
	var missing []string
	for _, a := range args {
		if _, ok := in.args[a.Name]; !ok && a.Required {
			missing = append(missing, a.Name)
		}
	}
	return missing, nil
}

func (in *Input) state(name string) *optValue {
	v := in.opts[name]
	if v == nil {
		v = &optValue{}
		in.opts[name] = v
	}
	return v
}

func (in *Input) longOption(tok string, next func() (string, bool)) error {
	name, value, hasValue := strings.Cut(tok, "=")
	idx := in.def.optionIndex(name)
	if idx < 0 {
		if base, ok := strings.CutPrefix(name, "no-"); ok {
			if j := in.def.optionIndex(base); j >= 0 && in.def.Options[j].Negatable {
				if hasValue {
					return inputErrorf("The \"--%s\" option does not accept a value.", name)
				}
				st := in.state(base)
				st.given, st.negate = true, true
				return nil
			}
		}
		return inputErrorf("The \"--%s\" option does not exist.", name)
	}
	o := in.def.Options[idx]
	if !hasValue && o.AcceptValue {
		value, hasValue = next()
	}
	return in.setOption(o, "--"+name, value, hasValue)
}

func (in *Input) shortOption(tok string, next func() (string, bool)) error {
	// -vv and -vvv select a verbosity level.
	if idx := in.def.shortcutIndex(tok); idx >= 0 && in.def.Options[idx].Name == "verbose" {
		st := in.state("verbose")
		st.given = true
		st.count += len(tok)
		return nil
	}
	for k, r := range tok {
		s := string(r)
		idx := in.def.shortcutIndex(s)
		if idx < 0 {
			return inputErrorf("The \"-%s\" option does not exist.", s)
		}
		o := in.def.Options[idx]
		if o.AcceptValue {
			rest := tok[k+len(s):]
			if rest != "" {
				return in.setOption(o, "-"+s, strings.TrimPrefix(rest, "="), true)
			}
			v, ok := next()
			return in.setOption(o, "-"+s, v, ok)
		}
		if err := in.setOption(o, "-"+s, "", false); err != nil {
			return err
		}
	}
	return nil
}

func (in *Input) setOption(o Option, display, value string, hasValue bool) error {
	if !o.AcceptValue && hasValue {
		return inputErrorf("The \"%s\" option does not accept a value.", display)
	}
	st := in.state(o.Name)
	st.given = true
	st.count++
	if hasValue {
		st.hasVal = true
		st.value = value
		if o.Array {
			st.values = append(st.values, value)
		}
	}
	return nil
}

// Definition returns the definition the input was bound to, including the
// global options.
func (in *Input) Definition() Definition { return in.def }

// Argument returns the value of a scalar argument, or its default. For an
// array argument it returns the first value.
func (in *Input) Argument(name string) string {
	if v, ok := in.args[name]; ok && len(v) > 0 {
		return v[0]
	}
	if a, ok := in.def.Argument(name); ok {
		if a.Array && len(a.DefaultArray) > 0 {
			return a.DefaultArray[0]
		}
		return a.Default
	}
	return ""
}

// ArgumentArray returns the values of an array argument, or its default.
func (in *Input) ArgumentArray(name string) []string {
	if v, ok := in.args[name]; ok {
		return append([]string(nil), v...)
	}
	if a, ok := in.def.Argument(name); ok {
		if a.Array {
			return append([]string(nil), a.DefaultArray...)
		}
		if a.Default != "" {
			return []string{a.Default}
		}
	}
	return nil
}

// Arguments returns every argument: a string for scalar arguments and a
// []string for array arguments.
func (in *Input) Arguments() map[string]any {
	out := make(map[string]any, len(in.def.Arguments))
	for _, a := range in.def.Arguments {
		if a.Array {
			out[a.Name] = in.ArgumentArray(a.Name)
		} else {
			out[a.Name] = in.Argument(a.Name)
		}
	}
	return out
}

// HasArgument reports whether the definition declares the argument.
func (in *Input) HasArgument(name string) bool {
	_, ok := in.def.Argument(name)
	return ok
}

// ArgumentGiven reports whether the argument was passed on the command line.
func (in *Input) ArgumentGiven(name string) bool {
	_, ok := in.args[name]
	return ok
}

// SetOption sets an option as if it was given on the command line: a value
// option takes value, a flag is set ("" or "0" clears it), an array
// option gets value appended.
func (in *Input) SetOption(name, value string) {
	o, ok := in.def.Option(name)
	if !ok {
		return
	}
	if !o.AcceptValue {
		if value == "" || value == "0" {
			delete(in.opts, name)
			return
		}
		in.opts[name] = &optValue{given: true, count: 1}
		return
	}
	st := in.opts[name]
	if st == nil {
		st = &optValue{}
		in.opts[name] = st
	}
	st.given, st.hasVal, st.value = true, true, value
	if o.Array {
		st.values = append(st.values, value)
	}
	st.count++
}

// SetArgument sets an argument value, for example after prompting for it.
func (in *Input) SetArgument(name string, values ...string) {
	in.args[name] = values
}

// Option returns the value of a value option, or its default. A value
// option given without a value returns "". For flags it returns "1" when
// given and "" otherwise.
func (in *Input) Option(name string) string {
	o, ok := in.def.Option(name)
	if !ok {
		return ""
	}
	st := in.opts[name]
	if !o.AcceptValue {
		if st != nil && st.given && !st.negate {
			return "1"
		}
		return ""
	}
	if st != nil && st.hasVal {
		return st.value
	}
	if st != nil && st.given {
		return ""
	}
	if o.Array && len(o.DefaultArray) > 0 {
		return o.DefaultArray[0]
	}
	return o.Default
}

// OptionBool reports whether a flag (or a value option) was given. A
// negatable flag given as --no-<name> reports false.
func (in *Input) OptionBool(name string) bool {
	st := in.opts[name]
	return st != nil && st.given && !st.negate
}

// OptionNegated reports whether a negatable flag was given as --no-<name>.
func (in *Input) OptionNegated(name string) bool {
	st := in.opts[name]
	return st != nil && st.negate
}

// OptionGiven reports whether the option appeared on the command line, with
// or without a value.
func (in *Input) OptionGiven(name string) bool {
	st := in.opts[name]
	return st != nil && st.given
}

// OptionArray returns the values of an array option, or its default.
func (in *Input) OptionArray(name string) []string {
	o, ok := in.def.Option(name)
	if !ok {
		return nil
	}
	if st := in.opts[name]; st != nil && len(st.values) > 0 {
		return append([]string(nil), st.values...)
	}
	if !o.Array && in.OptionGiven(name) {
		return []string{in.Option(name)}
	}
	return append([]string(nil), o.DefaultArray...)
}

// OptionCount returns how many times a flag was given (-vvv counts 3).
func (in *Input) OptionCount(name string) int {
	if st := in.opts[name]; st != nil {
		return st.count
	}
	return 0
}

// HasOption reports whether the definition declares the option.
func (in *Input) HasOption(name string) bool {
	_, ok := in.def.Option(name)
	return ok
}

// Options returns every option of the command (global options excluded):
// a bool for flags, a string for value options and a []string for array
// options.
func (in *Input) Options() map[string]any {
	out := make(map[string]any, len(in.def.Options))
	for _, o := range in.def.Options {
		if isGlobal(o.Name) {
			continue
		}
		switch {
		case !o.AcceptValue:
			out[o.Name] = in.OptionBool(o.Name)
		case o.Array:
			out[o.Name] = in.OptionArray(o.Name)
		default:
			out[o.Name] = in.Option(o.Name)
		}
	}
	return out
}

// Has reports whether every key names an argument or option that was given.
func (in *Input) Has(keys ...string) bool {
	for _, k := range keys {
		if !in.ArgumentGiven(k) && !in.OptionGiven(k) {
			return false
		}
	}
	return true
}

// Filled reports whether every key has a non-empty value.
func (in *Input) Filled(keys ...string) bool {
	for _, k := range keys {
		if strings.TrimSpace(in.value(k)) == "" {
			return false
		}
	}
	return true
}

// AnyFilled reports whether at least one key has a non-empty value.
func (in *Input) AnyFilled(keys ...string) bool {
	for _, k := range keys {
		if strings.TrimSpace(in.value(k)) != "" {
			return true
		}
	}
	return false
}

// Missing reports whether none of the keys was given.
func (in *Input) Missing(keys ...string) bool {
	for _, k := range keys {
		if in.Has(k) {
			return false
		}
	}
	return true
}

func (in *Input) value(key string) string {
	if in.HasArgument(key) {
		return strings.Join(in.ArgumentArray(key), ",")
	}
	if o, ok := in.def.Option(key); ok && o.Array {
		return strings.Join(in.OptionArray(key), ",")
	}
	return in.Option(key)
}

func isGlobal(name string) bool {
	for _, g := range globalOptions {
		if g.Name == name {
			return true
		}
	}
	return name == "isolated"
}
