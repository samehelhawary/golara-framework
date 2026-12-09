package env

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/samehelhawary/golara-framework/support/omap"
)

// WriteVariable sets key in the environment file at path, the equivalent of
// the source framework's Env::writeVariable. The file must exist.
//
// An existing "KEY=" line with an empty value is filled in. Any other
// existing value is replaced only when overwrite is true. A new key is placed
// after the last line sharing its prefix (the part up to the first '_'), or
// at the end of the file after a blank line. Values that are not purely
// alphanumeric are quoted.
func WriteVariable(path, key, value string, overwrite bool) error {
	return WriteVariables(path, omap.Of(omap.P(key, value)), overwrite)
}

// WriteVariables is WriteVariable for several variables, applied in order.
func WriteVariables(path string, vars *omap.Map[string, string], overwrite bool) error {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("env: the file [%s] does not exist", path)
	}
	if err != nil {
		return fmt.Errorf("env: %w", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("env: %w", err)
	}
	eol := "\n"
	if strings.Contains(string(data), "\r\n") {
		eol = "\r\n"
	}
	lines := strings.Split(string(data), eol)
	for k, v := range vars.All() {
		lines = addVariable(lines, k, v, overwrite)
	}
	return os.WriteFile(path, []byte(strings.Join(lines, eol)), info.Mode().Perm())
}

func addVariable(lines []string, key, value string, overwrite bool) []string {
	prefix, _, _ := strings.Cut(key, "_")
	prefix += "_"
	lastPrefix := -1

	quoted := key + "=" + quoteValue(value)
	plain := key + "=" + value
	toAdd := plain
	if !isAlnum(value) {
		toAdd = quoted
	}
	if value == "" {
		toAdd = key + "="
	}

	for i, line := range lines {
		if strings.HasPrefix(line, prefix) {
			lastPrefix = i
		}
		if line == quoted || line == plain {
			return lines
		}
		if line == key+"=" {
			lines[i] = toAdd
			return lines
		}
		if strings.HasPrefix(line, key+"=") {
			if overwrite {
				lines[i] = toAdd
			}
			return lines
		}
	}

	if lastPrefix == -1 {
		if n := len(lines); n > 0 && lines[n-1] != "" {
			lines = append(lines, "")
		}
		return append(lines, toAdd)
	}
	out := make([]string, 0, len(lines)+1)
	out = append(out, lines[:lastPrefix+1]...)
	out = append(out, toAdd)
	return append(out, lines[lastPrefix+1:]...)
}

func isAlnum(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isAlnumByte(s[i]) {
			return false
		}
	}
	return true
}

func isAlnumByte(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// quoteValue mirrors the source's prepareQuotedValue: single quotes when the
// value contains a double quote, double quotes otherwise, with backslashes
// and the other quote character escaped.
func quoteValue(v string) string {
	if strings.Contains(v, `"`) {
		return "'" + addSlashesExcept(v, '"') + "'"
	}
	return `"` + addSlashesExcept(v, '\'') + `"`
}

// addSlashesExcept is PHP's addslashes without escaping except.
func addSlashesExcept(v string, except byte) string {
	var b strings.Builder
	b.Grow(len(v) + 2)
	for i := 0; i < len(v); i++ {
		c := v[i]
		switch {
		case c == 0:
			b.WriteString(`\0`)
			continue
		case (c == '\'' || c == '"' || c == '\\') && c != except:
			b.WriteByte('\\')
		}
		b.WriteByte(c)
	}
	return b.String()
}
