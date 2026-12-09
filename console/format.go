package console

import (
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/text/width"
)

// Style is a text style for console output: colors and options.
type Style struct {
	Fg, Bg  string
	Options []string
}

var colorCodes = map[string]int{
	"black": 0, "red": 1, "green": 2, "yellow": 3, "blue": 4, "magenta": 5, "cyan": 6, "white": 7, "default": 9,
}

var brightColorCodes = map[string]int{
	"gray": 0, "bright-red": 1, "bright-green": 2, "bright-yellow": 3, "bright-blue": 4,
	"bright-magenta": 5, "bright-cyan": 6, "bright-white": 7,
}

var optionCodes = map[string][2]int{
	"bold": {1, 22}, "underscore": {4, 24}, "blink": {5, 25}, "reverse": {7, 27}, "conceal": {8, 28},
}

// namedStyles are the styles available as <name>…</name> tags, matching the
// source framework's console output styles.
var namedStyles = map[string]Style{
	"error":    {Fg: "white", Bg: "red"},
	"info":     {Fg: "green"},
	"comment":  {Fg: "yellow"},
	"question": {Fg: "black", Bg: "cyan"},
	"warning":  {Fg: "yellow"},
}

func colorCode(name string, base, brightBase int) (int, bool) {
	if c, ok := colorCodes[name]; ok {
		return base + c, true
	}
	if c, ok := brightColorCodes[name]; ok {
		return brightBase + c, true
	}
	return 0, false
}

// apply wraps text in the ANSI escape codes of s.
func (s Style) apply(text string) string {
	var set, unset []string
	if c, ok := colorCode(s.Fg, 30, 90); ok {
		set, unset = append(set, strconv.Itoa(c)), append(unset, "39")
	}
	if c, ok := colorCode(s.Bg, 40, 100); ok {
		set, unset = append(set, strconv.Itoa(c)), append(unset, "49")
	}
	for _, o := range s.Options {
		if c, ok := optionCodes[o]; ok {
			set, unset = append(set, strconv.Itoa(c[0])), append(unset, strconv.Itoa(c[1]))
		}
	}
	if len(set) == 0 {
		return text
	}
	return "\x1b[" + strings.Join(set, ";") + "m" + text + "\x1b[" + strings.Join(unset, ";") + "m"
}

// parseStyle parses an inline style such as "fg=red;bg=blue;options=bold".
func parseStyle(spec string) (Style, bool) {
	if s, ok := namedStyles[spec]; ok {
		return s, true
	}
	var s Style
	for _, part := range strings.Split(spec, ";") {
		key, val, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			return Style{}, false
		}
		switch key {
		case "fg":
			if _, ok := colorCode(val, 0, 0); !ok {
				return Style{}, false
			}
			s.Fg = val
		case "bg":
			if _, ok := colorCode(val, 0, 0); !ok {
				return Style{}, false
			}
			s.Bg = val
		case "options":
			for _, o := range strings.Split(val, ",") {
				if _, ok := optionCodes[o]; !ok {
					return Style{}, false
				}
				s.Options = append(s.Options, o)
			}
		default:
			return Style{}, false
		}
	}
	return s, true
}

var tagRe = regexp.MustCompile(`<(([a-z](?:[^\\<>]*))|/([a-z](?:[^\\<>]*))?)>`)

// Format renders the style tags in s. With decorated true the tags become
// ANSI escape codes; otherwise they are removed. Unknown tags are kept as
// text. A tag can be escaped as \<info>.
func Format(s string, decorated bool) string {
	if !strings.Contains(s, "<") {
		return s
	}
	var b strings.Builder
	var stack []Style
	pos := 0
	write := func(text string) {
		text = strings.ReplaceAll(text, `\<`, "<")
		if decorated && len(stack) > 0 && text != "" {
			text = stack[len(stack)-1].apply(text)
		}
		b.WriteString(text)
	}
	for _, m := range tagRe.FindAllStringSubmatchIndex(s, -1) {
		start, end := m[0], m[1]
		if start > 0 && s[start-1] == '\\' {
			continue
		}
		write(s[pos:start])
		pos = end
		if s[start+1] == '/' {
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			} else {
				// A closing tag with nothing open is kept as text.
				write(s[start:end])
			}
			continue
		}
		style, ok := parseStyle(s[m[4]:m[5]])
		if !ok {
			write(s[start:end])
			continue
		}
		stack = append(stack, style)
	}
	write(s[pos:])
	return b.String()
}

var ansiRe = regexp.MustCompile("\x1b\\[[0-9;]*m")

// StripTags removes style tags and ANSI escape codes from s.
func StripTags(s string) string {
	return ansiRe.ReplaceAllString(Format(s, false), "")
}

// Width returns the display width of s in terminal columns, ignoring style
// tags and counting East Asian wide characters as two columns.
func Width(s string) int {
	n := 0
	for _, r := range StripTags(s) {
		switch width.LookupRune(r).Kind() {
		case width.EastAsianWide, width.EastAsianFullwidth:
			n += 2
		default:
			n++
		}
	}
	return n
}

// Escape escapes style tags in s so it is printed literally.
func Escape(s string) string {
	return tagRe.ReplaceAllStringFunc(s, func(t string) string { return `\` + t })
}
