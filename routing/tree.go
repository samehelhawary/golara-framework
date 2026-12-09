package routing

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Method slots for the fixed-size per-node method table. Other methods are
// kept in a small map.
const (
	mGET = iota
	mHEAD
	mPOST
	mPUT
	mPATCH
	mDELETE
	mOPTIONS
	mQUERY
	numMethods
	mCustom = -1
)

// canonicalMethods lists the standard methods in the order used for the
// Allow header.
var canonicalMethods = [numMethods]string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "QUERY"}

func methodIndex(m string) int {
	switch m {
	case "GET":
		return mGET
	case "HEAD":
		return mHEAD
	case "POST":
		return mPOST
	case "PUT":
		return mPUT
	case "PATCH":
		return mPATCH
	case "DELETE":
		return mDELETE
	case "OPTIONS":
		return mOPTIONS
	case "QUERY":
		return mQUERY
	}
	return mCustom
}

type segKind uint8

const (
	segStatic segKind = iota
	segParam
	segPattern
	segCatchAll
)

// segment is one parsed path segment of a route template.
type segment struct {
	kind     segKind
	lit      string   // static text
	names    []string // parameter names captured by this segment
	optional bool     // {name?}
	src      string   // constraint (param, catch-all) or full segment regex (pattern)
	re       *regexp.Regexp
	groups   []int // pattern: subexpression index per name
}

// staticLimit is the number of static children scanned linearly before a
// node switches to a map.
const staticLimit = 8

type node struct {
	statics   []staticEdge
	staticMap map[string]*node
	patterns  []*regexEdge
	params    []*regexEdge // constrained first, then unconstrained
	catchAlls []*regexEdge // non-fallback first, then fallback
	leaf      *leaf
}

type staticEdge struct {
	lit   string
	child *node
}

type regexEdge struct {
	src      string
	re       *regexp.Regexp
	groups   []int
	fallback bool
	empty    bool // the constraint matches "" (catch-all only)
	child    *node
}

type leaf struct {
	byMethod [numMethods]*endpoint
	custom   map[string]*endpoint
}

// endpoint is a route reached at a node, with the names of the values the
// match captured along the way.
type endpoint struct {
	route *Route
	names []string
}

func (n *node) staticChild(seg string) *node {
	if n.staticMap != nil {
		return n.staticMap[seg]
	}
	for i := range n.statics {
		if n.statics[i].lit == seg {
			return n.statics[i].child
		}
	}
	return nil
}

func (n *node) addStatic(lit string) *node {
	if c := n.staticChild(lit); c != nil {
		return c
	}
	c := &node{}
	n.statics = append(n.statics, staticEdge{lit: lit, child: c})
	if len(n.statics) > staticLimit {
		if n.staticMap == nil {
			n.staticMap = make(map[string]*node, len(n.statics))
		}
		for _, e := range n.statics {
			n.staticMap[e.lit] = e.child
		}
	}
	return c
}

func (n *node) addEdge(list *[]*regexEdge, s segment, fallback bool) *node {
	for _, e := range *list {
		if e.src == s.src && e.fallback == fallback {
			return e.child
		}
	}
	e := &regexEdge{src: s.src, re: s.re, groups: s.groups, fallback: fallback, child: &node{}}
	if s.kind == segCatchAll && s.re != nil {
		e.empty = s.re.MatchString("")
	}
	switch {
	case s.kind == segParam && s.src != "":
		// Constrained params are tried before unconstrained ones.
		i := 0
		for i < len(*list) && (*list)[i].src != "" {
			i++
		}
		*list = append((*list)[:i], append([]*regexEdge{e}, (*list)[i:]...)...)
	case s.kind == segCatchAll && !fallback:
		i := 0
		for i < len(*list) && !(*list)[i].fallback {
			i++
		}
		*list = append((*list)[:i], append([]*regexEdge{e}, (*list)[i:]...)...)
	default:
		*list = append(*list, e)
	}
	return e.child
}

// insert adds the route reached by segs for the given methods. A later
// registration for the same path and method replaces an earlier one, as in
// the source framework.
func (n *node) insert(segs []segment, rt *Route, methods []string) {
	cur := n
	var names []string
	for _, s := range segs {
		switch s.kind {
		case segStatic:
			cur = cur.addStatic(s.lit)
		case segParam:
			cur = cur.addEdge(&cur.params, s, false)
		case segPattern:
			cur = cur.addEdge(&cur.patterns, s, false)
		case segCatchAll:
			cur = cur.addEdge(&cur.catchAlls, s, rt.fallback)
		}
		names = append(names, s.names...)
	}
	if cur.leaf == nil {
		cur.leaf = &leaf{}
	}
	ep := &endpoint{route: rt, names: names}
	for _, m := range methods {
		if i := methodIndex(m); i != mCustom {
			cur.leaf.byMethod[i] = ep
		} else {
			if cur.leaf.custom == nil {
				cur.leaf.custom = make(map[string]*endpoint)
			}
			cur.leaf.custom[m] = ep
		}
	}
}

// matcher carries the method being matched and the captured values. The
// first values live in a fixed array so a match does not allocate.
type matcher struct {
	method int
	custom string
	n      int
	vals   [16]string
	more   []string
}

func (m *matcher) setMethod(method string) {
	m.method = methodIndex(method)
	m.custom = method
}

func (m *matcher) push(v string) {
	if m.n < len(m.vals) {
		m.vals[m.n] = v
	} else {
		m.more = append(m.more, v)
	}
	m.n++
}

func (m *matcher) pop(k int) {
	m.n -= k
	if m.n >= len(m.vals) {
		m.more = m.more[:m.n-len(m.vals)]
	} else {
		m.more = m.more[:0]
	}
}

func (m *matcher) val(i int) string {
	if i < len(m.vals) {
		return m.vals[i]
	}
	return m.more[i-len(m.vals)]
}

func (l *leaf) get(m *matcher) *endpoint {
	if l == nil {
		return nil
	}
	if m.method != mCustom {
		return l.byMethod[m.method]
	}
	return l.custom[m.custom]
}

// match finds the endpoint for path[pos:], trying static children first,
// then segment patterns, then parameters (constrained before unconstrained),
// then catch-alls. It backtracks when a branch fails.
func (n *node) match(path string, pos int, m *matcher) *endpoint {
	if pos >= len(path) {
		if e := n.leaf.get(m); e != nil {
			return e
		}
		if pos == 0 {
			// The root path can be taken by a catch-all that accepts "".
			for _, c := range n.catchAlls {
				if c.empty {
					if e := c.child.leaf.get(m); e != nil {
						m.push("")
						return e
					}
				}
			}
		}
		return nil
	}

	seg, next := path[pos:], len(path)
	if i := strings.IndexByte(seg, '/'); i >= 0 {
		seg, next = seg[:i], pos+i+1
	}

	if child := n.staticChild(seg); child != nil {
		if e := child.match(path, next, m); e != nil {
			return e
		}
	}
	for _, p := range n.patterns {
		loc := p.re.FindStringSubmatchIndex(seg)
		if loc == nil {
			continue
		}
		for _, g := range p.groups {
			if loc[2*g] < 0 {
				m.push("")
			} else {
				m.push(seg[loc[2*g]:loc[2*g+1]])
			}
		}
		if e := p.child.match(path, next, m); e != nil {
			return e
		}
		m.pop(len(p.groups))
	}
	if seg != "" {
		for _, p := range n.params {
			if p.re != nil && !p.re.MatchString(seg) {
				continue
			}
			m.push(seg)
			if e := p.child.match(path, next, m); e != nil {
				return e
			}
			m.pop(1)
		}
	}
	rest := path[pos:]
	for _, c := range n.catchAlls {
		if c.re.MatchString(rest) {
			if e := c.child.leaf.get(m); e != nil {
				m.push(rest)
				return e
			}
		}
	}
	return nil
}

// parseTemplate splits a normalized template into segments, resolving each
// parameter's constraint from wheres. It returns the segments and every
// parameter name in order.
func parseTemplate(uri string, wheres map[string]string) ([]segment, []string, error) {
	if uri == "" {
		return nil, nil, nil
	}
	parts := strings.Split(uri, "/")
	segs := make([]segment, 0, len(parts))
	var names []string
	for i, part := range parts {
		s, err := parseSegment(part, wheres, i == len(parts)-1)
		if err != nil {
			return nil, nil, fmt.Errorf("routing: invalid route %q: %w", "/"+uri, err)
		}
		segs = append(segs, s)
		names = append(names, s.names...)
	}
	seen := make(map[string]bool, len(names))
	for _, n := range names {
		if seen[n] {
			return nil, nil, fmt.Errorf("routing: route %q uses parameter {%s} more than once", "/"+uri, n)
		}
		seen[n] = true
	}
	return segs, names, nil
}

var paramName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func parseSegment(part string, wheres map[string]string, last bool) (segment, error) {
	if !strings.ContainsAny(part, "{}") {
		return segment{kind: segStatic, lit: part}, nil
	}
	// A whole-segment parameter: {name} or {name?}.
	if strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}") && strings.Count(part, "{") == 1 && strings.Count(part, "}") == 1 {
		name := part[1 : len(part)-1]
		optional := strings.HasSuffix(name, "?")
		name = strings.TrimSuffix(name, "?")
		if !paramName.MatchString(name) {
			return segment{}, fmt.Errorf("invalid parameter name %q", name)
		}
		s := segment{kind: segParam, names: []string{name}, optional: optional}
		if src, ok := wheres[name]; ok && src != "" {
			re, err := compileAnchored(src)
			if err != nil {
				return segment{}, err
			}
			s.src, s.re = src, re
			if last && crossesSlash(re) {
				s.kind = segCatchAll
			}
		}
		return s, nil
	}
	return parsePatternSegment(part, wheres)
}

// parsePatternSegment compiles a segment that mixes text and parameters,
// such as "{id}.{ext}". A parameter without a constraint matches anything
// up to the next literal character, as the source's route compiler does.
func parsePatternSegment(part string, wheres map[string]string) (segment, error) {
	var b strings.Builder
	// The source compiles route regexes in dotall mode.
	b.WriteString("(?s)^")
	var names []string
	rest := part
	for rest != "" {
		open := strings.IndexByte(rest, '{')
		if open < 0 {
			if strings.ContainsRune(rest, '}') {
				return segment{}, fmt.Errorf("unbalanced braces in %q", part)
			}
			b.WriteString(regexp.QuoteMeta(rest))
			break
		}
		if strings.ContainsRune(rest[:open], '}') {
			return segment{}, fmt.Errorf("unbalanced braces in %q", part)
		}
		b.WriteString(regexp.QuoteMeta(rest[:open]))
		closing := strings.IndexByte(rest[open:], '}')
		if closing < 0 {
			return segment{}, fmt.Errorf("unbalanced braces in %q", part)
		}
		name := strings.TrimSuffix(rest[open+1:open+closing], "?")
		if !paramName.MatchString(name) {
			return segment{}, fmt.Errorf("invalid parameter name %q", name)
		}
		rest = rest[open+closing+1:]
		src := wheres[name]
		if src == "" {
			src = `[^/]+`
			if rest != "" && rest[0] != '{' {
				src = `[^/` + regexp.QuoteMeta(rest[:1]) + `]+`
			}
		}
		b.WriteString("(?P<p" + strconv.Itoa(len(names)) + ">" + src + ")")
		names = append(names, name)
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		return segment{}, err
	}
	groups := make([]int, len(names))
	for i := range names {
		groups[i] = re.SubexpIndex("p" + strconv.Itoa(i))
	}
	return segment{kind: segPattern, names: names, src: b.String(), re: re, groups: groups}, nil
}

func compileAnchored(src string) (*regexp.Regexp, error) {
	re, err := regexp.Compile(`(?s)^(?:` + src + `)$`)
	if err != nil {
		return nil, fmt.Errorf("invalid constraint %q: %w", src, err)
	}
	return re, nil
}

// crossesSlash reports whether a constraint can match values that contain
// a slash, such as ".*". Such a parameter in the last segment takes the rest
// of the path, like the source's where('any', '.*').
func crossesSlash(re *regexp.Regexp) bool {
	for _, sample := range [...]string{"a/b", "/", "a/", "/a", "1/2", "a/b/c"} {
		if re.MatchString(sample) {
			return true
		}
	}
	return false
}

// variants expands trailing optional parameters: "a/{b?}/{c?}" becomes
// "a", "a/{b}" and "a/{b}/{c}". Optional parameters that are not trailing
// are treated as required.
func variants(segs []segment) [][]segment {
	first := len(segs)
	for first > 0 && segs[first-1].optional && (segs[first-1].kind == segParam || segs[first-1].kind == segCatchAll) {
		first--
	}
	out := make([][]segment, 0, len(segs)-first+1)
	for k := first; k <= len(segs); k++ {
		out = append(out, segs[:k])
	}
	return out
}
