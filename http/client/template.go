package client

import (
	"fmt"
	"strings"
)

// expandTemplate expands an RFC 6570 URI template (levels 1–3: {var},
// {+var}, {#var}, {.var}, {/var}, {;var}, {?var}, {&var}, with
// comma-separated variable lists). Undefined variables expand to nothing.
// Values may be strings, numbers, fmt.Stringers or lists of those.
func expandTemplate(tpl string, vars map[string]any) string {
	if !strings.Contains(tpl, "{") {
		return tpl
	}
	var b strings.Builder
	for {
		open := strings.IndexByte(tpl, '{')
		if open < 0 {
			b.WriteString(tpl)
			return b.String()
		}
		end := strings.IndexByte(tpl[open:], '}')
		if end < 0 {
			b.WriteString(tpl)
			return b.String()
		}
		b.WriteString(tpl[:open])
		b.WriteString(expandExpr(tpl[open+1:open+end], vars))
		tpl = tpl[open+end+1:]
	}
}

func expandExpr(expr string, vars map[string]any) string {
	op := byte(0)
	if expr != "" && strings.IndexByte("+#./;?&", expr[0]) >= 0 {
		op, expr = expr[0], expr[1:]
	}
	first, sep, named, ifEmpty, reserved := "", ",", false, "", false
	switch op {
	case '+':
		reserved = true
	case '#':
		first, reserved = "#", true
	case '.':
		first, sep = ".", "."
	case '/':
		first, sep = "/", "/"
	case ';':
		first, sep, named = ";", ";", true
	case '?':
		first, sep, named, ifEmpty = "?", "&", true, "="
	case '&':
		first, sep, named, ifEmpty = "&", "&", true, "="
	}
	var parts []string
	for name := range strings.SplitSeq(expr, ",") {
		name = strings.TrimSuffix(name, "*")
		if i := strings.IndexByte(name, ':'); i >= 0 {
			name = name[:i]
		}
		v, ok := vars[name]
		if !ok || v == nil {
			continue
		}
		val := templateValue(v, reserved)
		switch {
		case named && val == "":
			parts = append(parts, name+ifEmpty)
		case named:
			parts = append(parts, name+"="+val)
		default:
			parts = append(parts, val)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return first + strings.Join(parts, sep)
}

func templateValue(v any, reserved bool) string {
	switch t := v.(type) {
	case []string:
		out := make([]string, len(t))
		for i, s := range t {
			out[i] = templateEscape(s, reserved)
		}
		return strings.Join(out, ",")
	case []any:
		out := make([]string, len(t))
		for i, s := range t {
			out[i] = templateEscape(fmt.Sprint(s), reserved)
		}
		return strings.Join(out, ",")
	}
	return templateEscape(fmt.Sprint(v), reserved)
}

func templateEscape(s string, reserved bool) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		unreserved := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-._~", c) >= 0
		if unreserved || reserved && strings.IndexByte(":/?#[]@!$&'()*+,;=", c) >= 0 {
			b.WriteByte(c)
			continue
		}
		if reserved && c == '%' && i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]) {
			b.WriteByte(c) // keep existing percent-encoding
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&15])
	}
	return b.String()
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}
