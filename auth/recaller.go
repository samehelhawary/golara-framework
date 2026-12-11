package auth

import (
	"strconv"
	"strings"
)

// Recaller parses the "remember me" cookie value, "id|token|passwordHash":
// the source framework's Illuminate\Auth\Recaller. Values written by PHP's
// serialize() (s:N:"...";), as older source framework versions did, are
// unwrapped first.
type Recaller struct{ value string }

// NewRecaller parses a cookie value.
func NewRecaller(value string) Recaller { return Recaller{value: unserializeString(value)} }

// ID returns the user identifier segment.
func (r Recaller) ID() string { return segment(r.value, 0) }

// Token returns the remember token segment.
func (r Recaller) Token() string { return segment(r.value, 1) }

// Hash returns the password hash segment.
func (r Recaller) Hash() string { return segment(r.value, 2) }

// Valid reports whether the value has an identifier, a token and a hash
// segment.
func (r Recaller) Valid() bool {
	if !strings.Contains(r.value, "|") {
		return false
	}
	s := strings.Split(r.value, "|")
	return len(s) >= 3 && strings.TrimSpace(s[0]) != "" && strings.TrimSpace(s[1]) != ""
}

// Segments returns all the segments.
func (r Recaller) Segments() []string { return strings.Split(r.value, "|") }

func segment(v string, i int) string {
	s := strings.SplitN(v, "|", 4)
	if i < len(s) {
		return s[i]
	}
	return ""
}

// unserializeString unwraps a PHP-serialized string (s:N:"...";) and
// returns other values unchanged.
func unserializeString(v string) string {
	rest, ok := strings.CutPrefix(v, "s:")
	if !ok {
		return v
	}
	n, rest, ok := strings.Cut(rest, ":")
	if !ok {
		return v
	}
	size, err := strconv.Atoi(n)
	if err != nil || size < 0 || len(rest) != size+3 || rest[0] != '"' || rest[size+1:] != `";` {
		return v
	}
	return rest[1 : size+1]
}
