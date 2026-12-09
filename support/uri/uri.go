package uri

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
)

// URI is an immutable URI. The zero value is the empty URI. Components are
// stored percent-encoded; getters return them as stored.
type URI struct {
	scheme       string
	user         string
	pass         string
	host         string
	port         string
	path         string
	query        string
	fragment     string
	hasUser      bool
	hasPass      bool
	hasAuthority bool
	hasQuery     bool
	hasFragment  bool
}

// Errors returned by [Parse].
var (
	ErrInvalidPort = errors.New("uri: invalid port")
	ErrInvalidHost = errors.New("uri: invalid host")
)

// Of parses s and panics if it is not a valid URI, mirroring the source
// framework, which throws. Use [Parse] for untrusted input.
func Of(s string) URI {
	u, err := Parse(s)
	if err != nil {
		panic(err)
	}
	return u
}

// Parse parses an absolute or relative URI reference. Backslashes that a
// browser would read as slashes around the authority of an http(s), ws(s) or
// ftp URI are normalized the same way, so "https:\\evil.com" has host
// "evil.com". Characters not allowed in a component are percent-encoded.
func Parse(s string) (URI, error) {
	var u URI
	if strings.IndexByte(s, '\\') >= 0 {
		s = normalizeAuthorityBackslashes(s)
	}
	rest := s
	if i := schemeEnd(rest); i > 0 {
		u.scheme = strings.ToLower(rest[:i])
		rest = rest[i+1:]
	}
	if strings.HasPrefix(rest, "//") {
		rest = rest[2:]
		end := strings.IndexAny(rest, "/?#")
		if end < 0 {
			end = len(rest)
		}
		if err := u.setAuthority(rest[:end]); err != nil {
			return URI{}, err
		}
		rest = rest[end:]
	}
	if i := strings.IndexByte(rest, '#'); i >= 0 {
		u.fragment, u.hasFragment = encode(rest[i+1:], fragmentSet), true
		rest = rest[:i]
	}
	if i := strings.IndexByte(rest, '?'); i >= 0 {
		u.query, u.hasQuery = encode(rest[i+1:], querySet), true
		rest = rest[:i]
	}
	u.path = encode(rest, pathSet)
	return u, nil
}

// schemeEnd returns the index of the ':' ending a scheme, or -1.
func schemeEnd(s string) int {
	for i := range len(s) {
		c := s[i]
		switch {
		case 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z':
		case i > 0 && ('0' <= c && c <= '9' || c == '+' || c == '-' || c == '.'):
		case i > 0 && c == ':':
			return i
		default:
			return -1
		}
	}
	return -1
}

func (u *URI) setAuthority(auth string) error {
	u.hasAuthority = true
	if at := strings.LastIndexByte(auth, '@'); at >= 0 {
		info := auth[:at]
		auth = auth[at+1:]
		u.hasUser = true
		if c := strings.IndexByte(info, ':'); c >= 0 {
			u.user, u.pass, u.hasPass = encode(info[:c], userSet), encode(info[c+1:], passSet), true
		} else {
			u.user = encode(info, userSet)
		}
	}
	host, port := auth, ""
	if strings.HasPrefix(auth, "[") {
		end := strings.IndexByte(auth, ']')
		if end < 0 {
			return ErrInvalidHost
		}
		host, port = auth[:end+1], auth[end+1:]
		if port != "" && port[0] != ':' {
			return ErrInvalidHost
		}
		port = strings.TrimPrefix(port, ":")
	} else if c := strings.LastIndexByte(auth, ':'); c >= 0 {
		host, port = auth[:c], auth[c+1:]
	}
	if strings.ContainsAny(host, " <>\"{}|^`") {
		return ErrInvalidHost
	}
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 0 || n > 65535 || strings.IndexFunc(port, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
			return ErrInvalidPort
		}
	}
	u.host, u.port = host, port
	return nil
}

var specialSchemes = []string{"http", "https", "ws", "wss", "ftp"}

// normalizeAuthorityBackslashes rewrites backslashes around the authority of
// special schemes the way browsers do.
func normalizeAuthorityBackslashes(s string) string {
	colon := strings.IndexByte(s, ':')
	if colon < 0 || !slices.Contains(specialSchemes, strings.ToLower(s[:colon])) {
		return s
	}
	i := colon + 1
	j := i
	for j < len(s) && (s[j] == '/' || s[j] == '\\') {
		j++
	}
	if j == i {
		return s
	}
	slashes := s[i:j]
	k := j
	for k < len(s) && s[k] != '/' && s[k] != '\\' && s[k] != '?' && s[k] != '#' {
		k++
	}
	var b strings.Builder
	b.Grow(len(s) + 1)
	b.WriteString(s[:i])
	if strings.IndexByte(slashes, '\\') >= 0 {
		b.WriteString("//")
	} else {
		b.WriteString(slashes)
	}
	b.WriteString(s[j:k])
	if k < len(s) && s[k] == '\\' {
		b.WriteByte('/')
		k++
	}
	b.WriteString(s[k:])
	return b.String()
}

// Character sets allowed unencoded in each component.
type charSet uint8

const (
	userSet charSet = iota
	passSet
	pathSet
	querySet
	fragmentSet
)

func allowed(c byte, set charSet) bool {
	if isUnreserved(c) || c == '%' {
		return true
	}
	switch c {
	case '!', '$', '&', '\'', '(', ')', '*', '+', ',', ';', '=':
		return true
	case ':':
		return set != userSet
	case '@':
		return set >= pathSet
	case '/', '?':
		return set >= querySet || c == '/' && set == pathSet
	case '[', ']':
		return set == querySet
	}
	return false
}

func encode(s string, set charSet) string {
	n := 0
	for i := range len(s) {
		if !allowed(s[i], set) {
			n++
		}
	}
	if n == 0 {
		return s
	}
	b := make([]byte, 0, len(s)+2*n)
	for i := range len(s) {
		c := s[i]
		if allowed(c, set) {
			b = append(b, c)
			continue
		}
		b = append(b, '%', upperHex[c>>4], upperHex[c&15])
	}
	return string(b)
}

// Scheme returns the lower-cased scheme, or "".
func (u URI) Scheme() string { return u.scheme }

// Authority returns "user:pass@host:port", or "" without an authority.
func (u URI) Authority() string {
	if !u.hasAuthority {
		return ""
	}
	var b strings.Builder
	u.writeAuthority(&b)
	return b.String()
}

func (u URI) writeAuthority(b *strings.Builder) {
	if u.hasUser {
		b.WriteString(u.user)
		if u.hasPass {
			b.WriteByte(':')
			b.WriteString(u.pass)
		}
		b.WriteByte('@')
	}
	b.WriteString(u.host)
	if u.port != "" {
		b.WriteByte(':')
		b.WriteString(u.port)
	}
}

// User returns the user name, or "".
func (u URI) User() string { return u.user }

// UserInfo returns "user:password" (or just the user without a password).
func (u URI) UserInfo() string {
	if u.hasPass {
		return u.user + ":" + u.pass
	}
	return u.user
}

// Password returns the password, or "".
func (u URI) Password() string { return u.pass }

// Host returns the host as written, or "".
func (u URI) Host() string { return u.host }

// Port returns the explicit port, or 0 when none is set.
func (u URI) Port() int {
	n, _ := strconv.Atoi(u.port)
	return n
}

var defaultPorts = map[string]string{"http": "80", "https": "443", "ws": "80", "wss": "443", "ftp": "21"}

// Origin returns "scheme://host[:port]" for http(s), ws(s) and ftp URIs, with
// the host lower-cased and a default port omitted. Other URIs have no origin
// and return "".
func (u URI) Origin() string {
	def, ok := defaultPorts[u.scheme]
	if !ok || u.host == "" {
		return ""
	}
	o := u.scheme + "://" + strings.ToLower(u.host)
	if u.port != "" && u.port != def {
		o += ":" + u.port
	}
	return o
}

// Path returns the path without leading and trailing slashes, or "/" when
// it is empty.
func (u URI) Path() string {
	p := strings.Trim(u.path, "/")
	if p == "" {
		return "/"
	}
	return p
}

// PathSegments returns the path split on "/"; the root path has none.
func (u URI) PathSegments() []string {
	p := u.Path()
	if p == "/" {
		return []string{}
	}
	return strings.Split(p, "/")
}

// Query returns the query string accessor.
func (u URI) Query() QueryString { return QueryString{raw: u.query} }

// Fragment returns the fragment, or "".
func (u URI) Fragment() string { return u.fragment }

// HasFragment reports whether the URI has a fragment, even an empty one.
func (u URI) HasFragment() bool { return u.hasFragment }

// WithScheme returns a copy with the given scheme.
func (u URI) WithScheme(scheme string) URI {
	u.scheme = strings.ToLower(scheme)
	return u
}

// WithUser returns a copy with the given user information. An empty user
// removes it; an empty password omits the password.
func (u URI) WithUser(user, password string) URI {
	u.user, u.pass = encode(user, userSet), encode(password, passSet)
	u.hasUser, u.hasPass = user != "", user != "" && password != ""
	if !u.hasUser {
		u.user, u.pass = "", ""
	}
	if u.hasUser {
		u.hasAuthority = true
	}
	return u
}

// WithHost returns a copy with the given host.
func (u URI) WithHost(host string) URI {
	u.host, u.hasAuthority = host, true
	return u
}

// WithPort returns a copy with the given port; zero or a negative value
// removes it.
func (u URI) WithPort(port int) URI {
	if port <= 0 {
		u.port = ""
		return u
	}
	u.port = strconv.Itoa(port)
	return u
}

// WithPath returns a copy with the given path; a leading "/" is added if
// missing.
func (u URI) WithPath(path string) URI {
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	u.path = encode(path, pathSet)
	return u
}

// WithFragment returns a copy with the given fragment.
func (u URI) WithFragment(fragment string) URI {
	u.fragment, u.hasFragment = encode(fragment, fragmentSet), true
	return u
}

// WithoutFragment returns a copy without a fragment.
func (u URI) WithoutFragment() URI {
	u.fragment, u.hasFragment = "", false
	return u
}

// WithQuery returns a copy whose query has each entry of q set at its dot
// path, keeping the other existing entries.
func (u URI) WithQuery(q Query) URI {
	merged := parseQuery(u.query)
	for i, k := range q.keys {
		merged.setPath(strings.Split(k, "."), cloneValue(q.vals[i]))
	}
	return u.withEncodedQuery(merged)
}

// ReplaceQuery returns a copy whose query is exactly q.
func (u URI) ReplaceQuery(q Query) URI {
	var fresh Query
	for i, k := range q.keys {
		fresh.setPath(strings.Split(k, "."), cloneValue(q.vals[i]))
	}
	return u.withEncodedQuery(fresh)
}

// WithQueryIfMissing returns a copy with the entries of q that are not yet
// present (by dot path) added.
func (u URI) WithQueryIfMissing(q Query) URI {
	current := u.Query()
	var missing Query
	for i, k := range q.keys {
		if current.Missing(k) {
			missing.keys = append(missing.keys, k)
			missing.vals = append(missing.vals, q.vals[i])
		}
	}
	return u.WithQuery(missing)
}

// PushOntoQuery returns a copy with values appended to the entry at the dot
// path key. A list keeps only unique values; a scalar becomes a list.
func (u URI) PushOntoQuery(key string, values ...any) URI {
	current, _ := u.Query().All().Get(key)
	var list Query
	switch cur := current.(type) {
	case Query:
		if cur.IsList() {
			seen := map[string]bool{}
			add := func(v any) {
				if s, ok := v.(string); ok {
					if seen[s] {
						return
					}
					seen[s] = true
				}
				list.appendValue(v)
			}
			for _, v := range cur.vals {
				add(v)
			}
			for _, v := range values {
				add(normalize(v))
			}
			break
		}
		for i, k := range cur.keys {
			if _, err := strconv.Atoi(k); err == nil {
				list.appendValue(cur.vals[i])
			} else {
				list.put(k, cur.vals[i])
			}
		}
		for _, v := range values {
			list.appendValue(normalize(v))
		}
	case string:
		list.appendValue(cur)
		for _, v := range values {
			list.appendValue(normalize(v))
		}
	default:
		for _, v := range values {
			list.appendValue(normalize(v))
		}
	}
	var q Query
	q.keys, q.vals = []string{key}, []any{list}
	return u.WithQuery(q)
}

// WithoutQuery returns a copy without the entries at the given dot paths.
func (u URI) WithoutQuery(keys ...string) URI {
	q := parseQuery(u.query)
	for _, k := range keys {
		q.Delete(k)
	}
	return u.withEncodedQuery(q)
}

func (u URI) withEncodedQuery(q Query) URI {
	u.query = q.Encode()
	u.hasQuery = u.query != ""
	return u
}

func cloneValue(v any) any {
	if q, ok := v.(Query); ok {
		return q.Clone()
	}
	return v
}

// String returns the URI in its encoded form.
func (u URI) String() string {
	var b strings.Builder
	b.Grow(len(u.scheme) + len(u.user) + len(u.pass) + len(u.host) + len(u.port) + len(u.path) + len(u.query) + len(u.fragment) + 10)
	u.write(&b, u.query)
	return b.String()
}

func (u URI) write(b *strings.Builder, query string) {
	if u.scheme != "" {
		b.WriteString(u.scheme)
		b.WriteByte(':')
	}
	if u.hasAuthority {
		b.WriteString("//")
		u.writeAuthority(b)
		if u.path != "" && u.path[0] != '/' {
			b.WriteByte('/')
		}
	}
	b.WriteString(u.path)
	if u.hasQuery {
		b.WriteByte('?')
		b.WriteString(query)
	}
	if u.hasFragment {
		b.WriteByte('#')
		b.WriteString(u.fragment)
	}
}

// Value is an alias of [URI.String].
func (u URI) Value() string { return u.String() }

// Decode returns the URI with its query string percent-decoded, for display.
func (u URI) Decode() string {
	if u.query == "" {
		return u.String()
	}
	var b strings.Builder
	u.write(&b, rawURLDecode(u.query))
	return b.String()
}

// IsEmpty reports whether the URI renders as an empty (or blank) string.
func (u URI) IsEmpty() bool { return strings.TrimSpace(u.String()) == "" }

// IsNotEmpty is the inverse of [URI.IsEmpty].
func (u URI) IsNotEmpty() bool { return !u.IsEmpty() }

// MarshalText implements encoding.TextMarshaler.
func (u URI) MarshalText() ([]byte, error) { return []byte(u.String()), nil }

// UnmarshalText implements encoding.TextUnmarshaler.
func (u *URI) UnmarshalText(text []byte) error {
	v, err := Parse(string(text))
	if err != nil {
		return err
	}
	*u = v
	return nil
}

// MarshalJSON encodes the URI as a JSON string.
func (u URI) MarshalJSON() ([]byte, error) { return json.Marshal(u.String()) }

// UnmarshalJSON decodes a JSON string into the URI.
func (u *URI) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	return u.UnmarshalText([]byte(s))
}
