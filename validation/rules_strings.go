package validation

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/samehelhawary/golara-framework/support/str"
)

func init() {
	Register(RuleDef{Name: "string", Fn: func(v *Value, _ *Params) bool { return isString(v.Value) }})
	Register(RuleDef{Name: "alpha", Fn: ruleAlpha, MaxArgs: 1})
	Register(RuleDef{Name: "alpha_dash", Fn: ruleAlphaDash, MaxArgs: 1})
	Register(RuleDef{Name: "alpha_num", Fn: ruleAlphaNum, MaxArgs: 1})
	Register(RuleDef{Name: "ascii", Fn: func(v *Value, _ *Params) bool {
		s, ok := v.Value.(string)
		return ok && str.IsASCII(s)
	}})
	Register(RuleDef{Name: "base64", Fn: ruleBase64})
	Register(RuleDef{Name: "lowercase", Fn: func(v *Value, _ *Params) bool {
		s, ok := v.Value.(string)
		return ok && strings.ToLower(s) == s
	}})
	Register(RuleDef{Name: "uppercase", Fn: func(v *Value, _ *Params) bool {
		s, ok := v.Value.(string)
		return ok && strings.ToUpper(s) == s
	}})
	Register(RuleDef{Name: "hex_color", Fn: func(v *Value, _ *Params) bool {
		s, ok := v.Value.(string)
		return ok && hexColorRe.MatchString(s)
	}})
	Register(RuleDef{Name: "json", Fn: ruleJSON})
	Register(RuleDef{Name: "encoding", Fn: ruleEncoding, MinArgs: 1, MaxArgs: 1, Prepare: prepareEncoding})
	Register(RuleDef{Name: "starts_with", Fn: affixRule(str.StartsWith, true), MinArgs: 1, MaxArgs: -1})
	Register(RuleDef{Name: "doesnt_start_with", Fn: affixRule(str.StartsWith, false), MinArgs: 1, MaxArgs: -1})
	Register(RuleDef{Name: "ends_with", Fn: affixRule(str.EndsWith, true), MinArgs: 1, MaxArgs: -1})
	Register(RuleDef{Name: "doesnt_end_with", Fn: affixRule(str.EndsWith, false), MinArgs: 1, MaxArgs: -1})
	Register(RuleDef{Name: "regex", Fn: regexRule(true), MinArgs: 1, MaxArgs: -1, Prepare: preparePCRE})
	Register(RuleDef{Name: "not_regex", Fn: regexRule(false), MinArgs: 1, MaxArgs: -1, Prepare: preparePCRE})
}

var (
	alphaRe         = regexp.MustCompile(`\A[\pL\pM]+\z`)
	alphaASCIIRe    = regexp.MustCompile(`\A[a-zA-Z]+\z`)
	alphaDashRe     = regexp.MustCompile(`\A[\pL\pM\pN_-]+\z`)
	alphaDashASCII  = regexp.MustCompile(`\A[a-zA-Z0-9_-]+\z`)
	alphaNumRe      = regexp.MustCompile(`\A[\pL\pM\pN]+\z`)
	alphaNumASCIIRe = regexp.MustCompile(`\A[a-zA-Z0-9]+\z`)
	hexColorRe      = regexp.MustCompile(`(?i)^#(?:(?:[0-9a-f]{3}){1,2}|(?:[0-9a-f]{4}){1,2})$`)
)

func asciiArg(p *Params) bool { return len(p.Args) > 0 && p.Args[0] == "ascii" }

// Source: ValidatesAttributes::validateAlpha
func ruleAlpha(v *Value, p *Params) bool {
	s, ok := v.Value.(string)
	if !ok {
		return false
	}
	if asciiArg(p) {
		return alphaASCIIRe.MatchString(s)
	}
	return utf8.ValidString(s) && alphaRe.MatchString(s)
}

// Source: ValidatesAttributes::validateAlphaDash
func ruleAlphaDash(v *Value, p *Params) bool {
	s, ok := stringOrNumber(v.Value)
	if !ok {
		return false
	}
	if asciiArg(p) {
		return alphaDashASCII.MatchString(s)
	}
	return utf8.ValidString(s) && alphaDashRe.MatchString(s)
}

// Source: ValidatesAttributes::validateAlphaNum
func ruleAlphaNum(v *Value, p *Params) bool {
	s, ok := stringOrNumber(v.Value)
	if !ok {
		return false
	}
	if asciiArg(p) {
		return alphaNumASCIIRe.MatchString(s)
	}
	return utf8.ValidString(s) && alphaNumRe.MatchString(s)
}

// Source: ValidatesAttributes::validateBase64
func ruleBase64(v *Value, _ *Params) bool {
	s, ok := v.Value.(string)
	if !ok || s == "" {
		return false
	}
	b, err := base64.StdEncoding.DecodeString(s)
	return err == nil && base64.StdEncoding.EncodeToString(b) == s
}

// Source: ValidatesAttributes::validateJson
func ruleJSON(v *Value, _ *Params) bool {
	if v.Value == nil || isArray(v.Value) {
		return false
	}
	if !isScalar(v.Value) {
		s, ok := v.Value.(fmt.Stringer)
		return ok && json.Valid([]byte(s.String()))
	}
	return json.Valid([]byte(phpString(v.Value)))
}

// encodings maps the supported encoding names to a validity check.
var encodings = map[string]func(b []byte) bool{
	"utf-8": utf8.Valid,
	"utf8":  utf8.Valid,
	"ascii": func(b []byte) bool {
		for _, c := range b {
			if c > 0x7f {
				return false
			}
		}
		return true
	},
	// Single-byte encodings accept any byte sequence, as mb_check_encoding does.
	"iso-8859-1":   func([]byte) bool { return true },
	"latin1":       func([]byte) bool { return true },
	"windows-1252": func([]byte) bool { return true },
	"cp1252":       func([]byte) bool { return true },
}

func init() { encodings["us-ascii"] = encodings["ascii"] }

func prepareEncoding(args []string) (any, error) {
	check, ok := encodings[strings.ToLower(strings.TrimSpace(args[0]))]
	if !ok {
		return nil, fmt.Errorf("validation rule encoding parameter [%s] is not a valid encoding", args[0])
	}
	return check, nil
}

// Source: ValidatesAttributes::validateEncoding
func ruleEncoding(v *Value, p *Params) bool {
	check, _ := p.State.(func([]byte) bool)
	if check == nil {
		st, err := prepareEncoding(p.Args)
		if err != nil {
			return false
		}
		check = st.(func([]byte) bool)
	}
	if f, ok := fileOf(v.Value); ok {
		b, err := readAll(f)
		return err == nil && check(b)
	}
	if !isScalar(v.Value) && v.Value != nil {
		return false
	}
	return check([]byte(phpString(v.Value)))
}

// affixRule builds starts_with, ends_with and their negations.
func affixRule(match func(string, ...string) bool, want bool) RuleFunc {
	return func(v *Value, p *Params) bool {
		s, ok := stringOrNumber(v.Value)
		if !ok {
			return false
		}
		return match(s, p.Args...) == want
	}
}

func regexRule(want bool) RuleFunc {
	return func(v *Value, p *Params) bool {
		s, ok := stringOrNumber(v.Value)
		if !ok {
			return false
		}
		pc, ok := p.State.(pcre)
		if !ok {
			st, err := preparePCRE(p.Args)
			if err != nil {
				return false
			}
			pc = st.(pcre)
		}
		if pc.utf8 && !utf8.ValidString(s) {
			return false // preg_match returns false: both rules fail
		}
		return pc.re.MatchString(s) == want
	}
}

// preparePCRE compiles a PHP (PCRE) pattern such as "/^[a-z]+$/i". The
// arguments are joined back with commas: a pattern may contain them.
func preparePCRE(args []string) (any, error) {
	re, u, err := compilePCRE(strings.Join(args, ","))
	if err != nil {
		return nil, err
	}
	return pcre{re, u}, nil
}

// pcre is a compiled pattern and whether it had the u flag.
type pcre struct {
	re   *regexp.Regexp
	utf8 bool
}

// CompilePCRE translates a PCRE pattern with delimiters and flags into a Go
// regular expression. The i, m, s, x, U and u flags are supported (u is
// implied: Go matches UTF-8); D and A are honoured. Constructs RE2 lacks
// (lookaround, backreferences, possessive quantifiers) are compile errors.
func CompilePCRE(pattern string) (*regexp.Regexp, error) {
	re, _, err := compilePCRE(pattern)
	return re, err
}

func compilePCRE(pattern string) (*regexp.Regexp, bool, error) {
	pattern = strings.TrimLeft(pattern, " \t\n\r")
	if len(pattern) < 2 {
		return nil, false, fmt.Errorf("validation: invalid regex %q", pattern)
	}
	open := pattern[0]
	if isAlnum(open) || open == '\\' {
		return nil, false, fmt.Errorf("validation: regex %q: delimiter must not be alphanumeric or backslash", pattern)
	}
	closeDelim := open
	switch open {
	case '(':
		closeDelim = ')'
	case '{':
		closeDelim = '}'
	case '[':
		closeDelim = ']'
	case '<':
		closeDelim = '>'
	}
	end := strings.LastIndexByte(pattern, closeDelim)
	if end <= 0 {
		return nil, false, fmt.Errorf("validation: regex %q: no ending delimiter", pattern)
	}
	body, flags := pattern[1:end], pattern[end+1:]
	if open == closeDelim {
		body = strings.ReplaceAll(body, `\`+string(open), regexp.QuoteMeta(string(open)))
	}

	var goFlags strings.Builder
	anchored, unicodeFlag, multiline, dollarEndOnly := false, false, false, false
	for _, f := range flags {
		switch f {
		case 'i', 'm', 's', 'U':
			goFlags.WriteRune(f)
			multiline = multiline || f == 'm'
		case 'x':
			body = stripExtended(body)
		case 'u':
			unicodeFlag = true
		case 'D':
			dollarEndOnly = true
		case 'S':
			// study: no effect on matching
		case 'A':
			anchored = true
		case '\n', '\r', ' ':
		default:
			return nil, false, fmt.Errorf("validation: regex %q: unknown modifier %q", pattern, f)
		}
	}
	body = strings.ReplaceAll(body, `\Z`, `(?:\n?\z)`)
	if !multiline && !dollarEndOnly {
		body = replaceDollar(body) // PCRE's $ also matches before a final newline
	}
	if anchored {
		body = `\A(?:` + body + `)`
	}
	if goFlags.Len() > 0 {
		body = "(?" + goFlags.String() + ")" + body
	}
	re, err := regexp.Compile(body)
	if err != nil {
		return nil, false, fmt.Errorf("validation: regex %q: %w", pattern, err)
	}
	return re, unicodeFlag, nil
}

func isAlnum(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// replaceDollar rewrites the unescaped $ anchors outside character classes
// to PCRE's default meaning: end of subject or before a final newline.
func replaceDollar(s string) string {
	var b strings.Builder
	inClass := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\' && i+1 < len(s):
			b.WriteByte(c)
			b.WriteByte(s[i+1])
			i++
			continue
		case inClass:
			inClass = c != ']'
		case c == '[':
			inClass = true
		case c == '$':
			b.WriteString(`(?:\n?\z)`)
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

// stripExtended removes the whitespace and # comments the x flag ignores,
// outside character classes and escapes.
func stripExtended(s string) string {
	var b strings.Builder
	inClass := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\' && i+1 < len(s):
			b.WriteByte(c)
			b.WriteByte(s[i+1])
			i++
		case inClass:
			if c == ']' {
				inClass = false
			}
			b.WriteByte(c)
		case c == '[':
			inClass = true
			b.WriteByte(c)
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v':
		case c == '#':
			for i < len(s) && s[i] != '\n' {
				i++
			}
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}
