package env

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/samehelhawary/golara-framework/support/omap"
)

// ParseError describes a syntax error in an environment file.
type ParseError struct {
	// Line is the 1-based line where the faulty entry starts.
	Line int
	// Msg describes the problem.
	Msg string
}

func (e *ParseError) Error() string { return fmt.Sprintf("env: line %d: %s", e.Line, e.Msg) }

// Parse reads an environment file and returns its variables in file order.
// ${NAME} references resolve against the process environment first, then
// against variables defined earlier in the file.
//
// The syntax follows the phpdotenv library that the source framework uses:
//
//	# full-line comment
//	export NAME=value          # "export " is ignored
//	PLAIN=value # comment      # unquoted values end at whitespace or '#'
//	EMPTY=
//	SINGLE='literal ${NOT} \n' # no escapes, no interpolation, may span lines
//	DOUBLE="a\tb ${PLAIN} \$"  # \" \\ \$ \n \r \t \f \v escapes, may span lines
//
// An unquoted value that contains whitespace is an error; quote it. A name
// may use letters, digits, '_' and '.'. When a name repeats, the last value
// wins. An unresolved ${NAME} is kept literally.
func Parse(r io.Reader) (*omap.Map[string, string], error) {
	return ParseWithLookup(r, os.LookupEnv)
}

// ParseWithLookup is Parse with a custom process-environment lookup, used
// for ${NAME} interpolation. A nil lookup resolves only against the file.
func ParseWithLookup(r io.Reader, lookup func(string) (string, bool)) (*omap.Map[string, string], error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	src := strings.TrimPrefix(string(data), "\uFEFF")
	src = strings.ReplaceAll(src, "\r\n", "\n")
	p := &parser{src: src, line: 1, lookup: lookup, out: omap.New[string, string](16)}
	if err := p.run(); err != nil {
		return nil, err
	}
	return p.out, nil
}

type parser struct {
	src    string
	pos    int
	line   int
	lookup func(string) (string, bool)
	out    *omap.Map[string, string]
}

func (p *parser) eof() bool { return p.pos >= len(p.src) }

func (p *parser) fail(line int, format string, args ...any) error {
	return &ParseError{Line: line, Msg: fmt.Sprintf(format, args...)}
}

func (p *parser) run() error {
	for {
		p.skipBlank()
		if p.eof() {
			return nil
		}
		line := p.line
		end := strings.IndexAny(p.src[p.pos:], "=\n")
		if end < 0 || p.src[p.pos+end] == '\n' {
			stop := len(p.src)
			if end >= 0 {
				stop = p.pos + end
			}
			return p.fail(line, "missing '=' in entry %q", strings.TrimSpace(p.src[p.pos:stop]))
		}
		name := strings.TrimSpace(p.src[p.pos : p.pos+end])
		if rest, ok := strings.CutPrefix(name, "export"); ok && rest != "" && (rest[0] == ' ' || rest[0] == '\t') {
			name = strings.TrimSpace(rest)
		}
		if !validName(name) {
			return p.fail(line, "invalid variable name %q", name)
		}
		p.pos += end + 1
		value, err := p.value(line)
		if err != nil {
			return err
		}
		p.out.Set(name, value)
	}
}

// skipBlank skips whitespace, empty lines and full-line comments.
func (p *parser) skipBlank() {
	for !p.eof() {
		switch c := p.src[p.pos]; c {
		case ' ', '\t', '\r', '\f', '\v':
			p.pos++
		case '\n':
			p.line++
			p.pos++
		case '#':
			p.skipToEOL()
		default:
			return
		}
	}
}

// skipToEOL moves to the newline that ends the current line, leaving it
// unread so the caller can count it.
func (p *parser) skipToEOL() {
	if i := strings.IndexByte(p.src[p.pos:], '\n'); i >= 0 {
		p.pos += i
	} else {
		p.pos = len(p.src)
	}
}

func validName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if !isAlnumByte(c) && c != '_' && c != '.' {
			return false
		}
	}
	return true
}

func (p *parser) value(line int) (string, error) {
	for !p.eof() && (p.src[p.pos] == ' ' || p.src[p.pos] == '\t') {
		p.pos++
	}
	if p.eof() {
		return "", nil
	}
	var b strings.Builder
	switch p.src[p.pos] {
	case '\'':
		p.pos++
		end := strings.IndexByte(p.src[p.pos:], '\'')
		if end < 0 {
			return "", p.fail(line, "missing closing single quote")
		}
		s := p.src[p.pos : p.pos+end]
		p.line += strings.Count(s, "\n")
		p.pos += end + 1
		return s, p.trailing(line)
	case '"':
		p.pos++
		if err := p.double(line, &b); err != nil {
			return "", err
		}
		return b.String(), p.trailing(line)
	case '#':
		p.skipToEOL()
		return "", nil
	}
	return p.unquoted(line, &b)
}

func (p *parser) unquoted(line int, b *strings.Builder) (string, error) {
	for !p.eof() {
		switch c := p.src[p.pos]; c {
		case '\n':
			return b.String(), nil
		case '#':
			p.skipToEOL()
			return b.String(), nil
		case ' ', '\t', '\r', '\f', '\v':
			return b.String(), p.trailing(line)
		case '$':
			p.variable(b)
		default:
			b.WriteByte(c)
			p.pos++
		}
	}
	return b.String(), nil
}

func (p *parser) double(line int, b *strings.Builder) error {
	for !p.eof() {
		c := p.src[p.pos]
		switch c {
		case '"':
			p.pos++
			return nil
		case '\\':
			if p.pos+1 >= len(p.src) {
				return p.fail(line, "missing closing double quote")
			}
			esc := p.src[p.pos+1]
			switch esc {
			case '"', '\\', '$':
				b.WriteByte(esc)
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case 'f':
				b.WriteByte('\f')
			case 'v':
				b.WriteByte('\v')
			default:
				return p.fail(line, "unexpected escape sequence \\%c", esc)
			}
			p.pos += 2
		case '$':
			p.variable(b)
		default:
			if c == '\n' {
				p.line++
			}
			b.WriteByte(c)
			p.pos++
		}
	}
	return p.fail(line, "missing closing double quote")
}

// trailing checks that only whitespace or a comment follows a value.
func (p *parser) trailing(line int) error {
	for !p.eof() {
		switch c := p.src[p.pos]; c {
		case ' ', '\t', '\r', '\f', '\v':
			p.pos++
		case '\n':
			return nil
		case '#':
			p.skipToEOL()
			return nil
		default:
			return p.fail(line, "unexpected characters after value; quote values that contain whitespace")
		}
	}
	return nil
}

// variable handles a '$' at p.pos: ${NAME} is interpolated, anything else is
// copied literally.
func (p *parser) variable(b *strings.Builder) {
	rest := p.src[p.pos:]
	if strings.HasPrefix(rest, "${") {
		if end := strings.IndexByte(rest, '}'); end > 2 && validName(rest[2:end]) {
			b.WriteString(p.resolve(rest[2:end], rest[:end+1]))
			p.pos += end + 1
			return
		}
	}
	b.WriteByte('$')
	p.pos++
}

func (p *parser) resolve(name, literal string) string {
	if p.lookup != nil {
		if v, ok := p.lookup(name); ok {
			return v
		}
	}
	if v, ok := p.out.Get(name); ok {
		return v
	}
	return literal
}
