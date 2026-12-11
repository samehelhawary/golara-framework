package cache

import (
	"strconv"
	"strings"
)

// parseCounter reads the integer of Increment: plain digits, or PHP's
// serialize() form "i:N;" that the source framework's database and file
// stores write.
func parseCounter(v []byte) (int64, bool) {
	s := string(v)
	if rest, ok := strings.CutPrefix(s, "i:"); ok {
		if digits, ok := strings.CutSuffix(rest, ";"); ok {
			s = digits
		}
	}
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil
}

// formatCounter writes the integer of Increment: plain digits, or "i:N;"
// for a store that keeps PHP-compatible values.
func formatCounter(n int64, php bool) []byte {
	if php {
		b := append([]byte("i:"), strconv.FormatInt(n, 10)...)
		return append(b, ';')
	}
	return strconv.AppendInt(nil, n, 10)
}
