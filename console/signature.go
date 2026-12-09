package console

import (
	stderrors "errors"
	"regexp"
	"strings"
)

// ErrEmptySignature is returned by Parse when the signature has no command name.
var ErrEmptySignature = stderrors.New("console: unable to determine command name from signature")

// Argument describes a positional argument of a command.
type Argument struct {
	Name        string
	Description string
	// Required arguments must be given; Bind fails when they are missing.
	Required bool
	// Array arguments collect every remaining positional value.
	Array bool
	// Default is the value of an optional scalar argument that was not given.
	Default string
	// DefaultArray is the value of an optional array argument that was not given.
	DefaultArray []string
}

// Option describes a named option of a command.
type Option struct {
	Name        string
	Shortcut    string
	Description string
	// AcceptValue is false for boolean flags such as --force.
	AcceptValue bool
	// Array options can be repeated: --id=1 --id=2.
	Array bool
	// Negatable flags also accept --no-<name>.
	Negatable bool
	// Default is the value of a scalar value option that was not given.
	Default string
	// DefaultArray is the value of an array option that was not given.
	DefaultArray []string
}

// Definition is a parsed command signature: the command name plus its
// arguments and options, in declaration order.
type Definition struct {
	Name      string
	Arguments []Argument
	Options   []Option
}

var (
	signatureNameRe  = regexp.MustCompile(`[^\s\x0B]+`)
	signatureTokenRe = regexp.MustCompile(`(?s)\{\s*(.*?)\s*\}`)
	optionPrefixRe   = regexp.MustCompile(`^-{2,}(.*)`)
	descriptionRe    = regexp.MustCompile(`\s+:\s+`)
	shortcutSplitRe  = regexp.MustCompile(`\s*\|\s*`)
	listSplitRe      = regexp.MustCompile(`,\s?`)
)

// Parse parses a command signature in the source framework's syntax:
//
//	mail:send {user} {queue?} {--O|only=*} {--force : Skip confirmation}
//
// Arguments: {name} required, {name?} optional, {name=default},
// {name*} required array, {name?*} optional array, {name=*a,b} array with
// defaults. Options: {--flag}, {--opt=} (takes a value), {--opt=default},
// {--opt=*} (array), {--opt=*a,b}, {--S|opt} (shortcut). Any token may end
// with " : description".
func Parse(signature string) (Definition, error) {
	name := signatureNameRe.FindString(signature)
	if name == "" {
		return Definition{}, ErrEmptySignature
	}
	def := Definition{Name: name}
	for _, m := range signatureTokenRe.FindAllStringSubmatch(signature, -1) {
		token := m[1]
		if om := optionPrefixRe.FindStringSubmatch(token); om != nil {
			def.Options = append(def.Options, parseOption(om[1]))
		} else {
			def.Arguments = append(def.Arguments, parseArgument(token))
		}
	}
	return def, nil
}

// MustParse is like Parse but panics on error. Use it for signatures that
// are constants.
func MustParse(signature string) Definition {
	d, err := Parse(signature)
	if err != nil {
		panic(err)
	}
	return d
}

func extractDescription(token string) (string, string) {
	parts := descriptionRe.Split(strings.TrimSpace(token), 2)
	if len(parts) == 2 {
		return parts[0], parts[1]
	}
	return token, ""
}

func parseArgument(token string) Argument {
	token, desc := extractDescription(token)
	switch {
	case strings.HasSuffix(token, "?*"):
		return Argument{Name: strings.Trim(token, "?*"), Array: true, Description: desc}
	case strings.HasSuffix(token, "*"):
		return Argument{Name: strings.Trim(token, "*"), Array: true, Required: true, Description: desc}
	case strings.HasSuffix(token, "?"):
		return Argument{Name: strings.Trim(token, "?"), Description: desc}
	}
	if name, rest, ok := strings.Cut(token, "="); ok && name != "" {
		if after, isArray := strings.CutPrefix(rest, "*"); isArray && after != "" {
			return Argument{Name: name, Array: true, Description: desc, DefaultArray: listSplitRe.Split(after, -1)}
		}
		// {name=} is an optional argument without a default.
		return Argument{Name: name, Description: desc, Default: rest}
	}
	return Argument{Name: token, Required: true, Description: desc}
}

func parseOption(token string) Option {
	token, desc := extractDescription(token)
	var shortcut string
	if parts := shortcutSplitRe.Split(token, 2); len(parts) == 2 {
		shortcut, token = parts[0], parts[1]
	}
	opt := Option{Shortcut: shortcut, Description: desc}
	switch {
	case strings.HasSuffix(token, "=*"):
		opt.Name, opt.AcceptValue, opt.Array = strings.TrimRight(token, "=*"), true, true
	case strings.HasSuffix(token, "="):
		opt.Name, opt.AcceptValue = strings.TrimRight(token, "="), true
	default:
		name, rest, ok := strings.Cut(token, "=")
		switch {
		case !ok || name == "":
			opt.Name = token
		case strings.HasPrefix(rest, "*"):
			opt.Name, opt.AcceptValue, opt.Array = name, true, true
			opt.DefaultArray = listSplitRe.Split(rest[1:], -1)
		default:
			opt.Name, opt.AcceptValue, opt.Default = name, true, rest
		}
	}
	return opt
}

// Argument returns the argument with the given name.
func (d Definition) Argument(name string) (Argument, bool) {
	for _, a := range d.Arguments {
		if a.Name == name {
			return a, true
		}
	}
	return Argument{}, false
}

// Option returns the option with the given name.
func (d Definition) Option(name string) (Option, bool) {
	if i := d.optionIndex(name); i >= 0 {
		return d.Options[i], true
	}
	return Option{}, false
}

func (d Definition) optionIndex(name string) int {
	for i, o := range d.Options {
		if o.Name == name {
			return i
		}
	}
	return -1
}

func (d Definition) shortcutIndex(s string) int {
	for i, o := range d.Options {
		if o.Shortcut == "" {
			continue
		}
		// A shortcut may list alternatives, as in "v|vv|vvv".
		for _, alt := range strings.Split(o.Shortcut, "|") {
			if alt == s {
				return i
			}
		}
	}
	return -1
}

// AddOption appends o unless an option with the same name exists.
func (d *Definition) AddOption(o Option) {
	if d.optionIndex(o.Name) < 0 {
		d.Options = append(d.Options, o)
	}
}

// Synopsis returns the usage line, for example
// "mail:send [options] [--] <user> [<queue>]".
func (d Definition) Synopsis(short bool) string {
	var b strings.Builder
	b.WriteString(d.Name)
	if len(d.Options) > 0 {
		if short {
			b.WriteString(" [options]")
		} else {
			for _, o := range d.Options {
				b.WriteString(" [")
				if o.Shortcut != "" {
					b.WriteString("-" + strings.Split(o.Shortcut, "|")[0] + "|")
				}
				b.WriteString("--" + o.Name)
				if o.AcceptValue {
					b.WriteString("[=" + strings.ToUpper(o.Name) + "]")
				}
				b.WriteString("]")
			}
		}
	}
	if len(d.Arguments) > 0 {
		b.WriteString(" [--]")
	}
	for _, a := range d.Arguments {
		s := "<" + a.Name + ">"
		if a.Array {
			s += "..."
		}
		if !a.Required {
			s = "[" + s + "]"
		}
		b.WriteString(" " + s)
	}
	return b.String()
}
