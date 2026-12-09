package arr

import (
	"net/url"
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/support/omap"
)

// Query builds a URL query string with bracket notation for nested data
// (a[b]=c, list[0]=x), percent-encoding as RFC 3986 requires. nil values
// are skipped and booleans become 1 or 0. Keys of a plain Go map are
// emitted in sorted order; use an *omap.Map to control the order.
func Query(data any) string {
	var b strings.Builder
	queryInto(&b, data, "")
	return b.String()
}

func queryInto(b *strings.Builder, data any, prefix string) {
	emit := func(k string, v any) {
		name := k
		if prefix != "" {
			name = prefix + "[" + k + "]"
		}
		switch x := v.(type) {
		case nil:
			return
		case map[string]any, []any, *omap.Map[string, any]:
			queryInto(b, x, name)
			return
		case bool:
			v = "0"
			if x {
				v = "1"
			}
		}
		if b.Len() > 0 {
			b.WriteByte('&')
		}
		b.WriteString(rawURLEncode(name))
		b.WriteByte('=')
		b.WriteString(rawURLEncode(keyString(v)))
	}
	if m, ok := data.(map[string]any); ok {
		for _, k := range slices.Sorted(mapKeys(m)) {
			emit(k, m[k])
		}
		return
	}
	each(data, emit)
}

func rawURLEncode(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}
