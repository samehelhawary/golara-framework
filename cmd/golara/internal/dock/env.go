package dock

import (
	"errors"
	"io/fs"
	"os"
	"regexp"
	"strings"
)

// SetEnv sets keys in the .env file at path and keeps the rest of the
// file as it is. A key's line is replaced in place; when the key only
// appears commented out ("# DB_HOST=..."), the first such line is
// replaced; a key that does not appear is appended. A missing file is
// created. It returns the keys whose value changed.
func SetEnv(path string, values [][2]string) ([]string, error) {
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	text := string(b)
	nl := "\n"
	if strings.Contains(text, "\r\n") {
		nl = "\r\n"
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	var changed []string
	for _, kv := range values {
		key, line := kv[0], kv[0]+"="+quote(kv[1])
		set, commented := -1, -1
		re := regexp.MustCompile(`^\s*(#\s*)?(export\s+)?` + regexp.QuoteMeta(key) + `\s*=`)
		for i, l := range lines {
			m := re.FindStringSubmatch(l)
			if m == nil {
				continue
			}
			if m[1] == "" {
				set = i
				break
			}
			if commented < 0 {
				commented = i
			}
		}
		switch {
		case set >= 0:
			if lines[set] == line {
				continue
			}
			lines[set] = line
		case commented >= 0:
			lines[commented] = line
		default:
			lines = append(lines, line)
		}
		changed = append(changed, key)
	}
	if len(changed) == 0 {
		return nil, nil
	}
	out := strings.Join(lines, nl) + nl
	return changed, os.WriteFile(path, []byte(out), 0o600)
}

// quote quotes a value that the .env parser would otherwise split.
func quote(v string) string {
	if strings.ContainsAny(v, " #\"'$") {
		return `"` + strings.ReplaceAll(v, `"`, `\"`) + `"`
	}
	return v
}
