package arr

import (
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/support/omap"
)

// ToCSSClasses joins class names with spaces. Each item is a string,
// which is always included, or a map[string]bool / *omap.Map[string, bool]
// whose keys are included when their value is true. Plain map keys are
// emitted in sorted order.
func ToCSSClasses(items ...any) string {
	return strings.Join(conditional(items, func(s string) string { return s }), " ")
}

// ToCSSStyles is ToCSSClasses for inline styles: every declaration is
// terminated with a single ";".
func ToCSSStyles(items ...any) string {
	return strings.Join(conditional(items, finishSemicolon), " ")
}

func finishSemicolon(s string) string {
	return strings.TrimRight(s, ";") + ";"
}

func conditional(items []any, fn func(string) string) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		switch x := it.(type) {
		case string:
			out = append(out, fn(x))
		case map[string]bool:
			for _, k := range slices.Sorted(mapKeys(x)) {
				if x[k] {
					out = append(out, fn(k))
				}
			}
		case *omap.Map[string, bool]:
			for k, on := range x.All() {
				if on {
					out = append(out, fn(k))
				}
			}
		}
	}
	return out
}
