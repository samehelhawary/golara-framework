package testing

import (
	"bytes"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"io"
	"math/big"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// JSONString holds a decoded JSON document and asserts against it: the
// source framework's AssertableJsonString. Objects keep the order of their
// keys, so First and the failure messages follow the document.
//
// Expected values are ordinary Go values (maps, slices, structs, numbers,
// strings). They are normalized by encoding them to JSON and decoding the
// result, so map[string]any{"id": 1} matches {"id":1}. Numbers compare by
// value; an integer never matches a string ("10" is not 10).
type JSONString struct {
	raw     []byte
	decoded any
	err     error
}

// invalidJSON is reported when the body is not JSON, or is null or false,
// as the source framework does.
const invalidJSON = "Invalid JSON was returned from the route."

var errInvalidJSON = stderrors.New("invalid JSON was returned from the route")

// NewJSONString decodes body. A body that is not JSON (or decodes to null or
// false) makes every assertion report "Invalid JSON was returned from the
// route.".
func NewJSONString(body []byte) *JSONString {
	j := &JSONString{raw: body}
	v, err := decodeOrdered(body)
	switch {
	case err != nil:
		j.err = fmt.Errorf("%w (%w)", errInvalidJSON, err)
	case v == nil || v == false:
		j.err = errInvalidJSON
	default:
		j.decoded = v
	}
	return j
}

// Decoded returns the document as plain Go values: map[string]any, []any,
// string, bool, nil, int for integers that fit and float64 for other
// numbers.
func (j *JSONString) Decoded() (any, error) {
	if j.err != nil {
		return nil, j.err
	}
	return plain(j.decoded), nil
}

// Path returns the value at a dot path (the source's data_get): numeric
// segments index arrays, "*" collects the matching value of every element,
// and "" is the whole document. ok is false when the path does not exist.
func (j *JSONString) Path(path string) (any, bool) {
	v, ok := dataGet(j.decoded, path)
	return plain(v), ok
}

func (j *JSONString) valid(t TB) bool {
	t.Helper()
	if j.err != nil {
		t.Errorf("%s", invalidJSON)
		return false
	}
	return true
}

// AssertSubset asserts that the document contains expected (assertJson with
// an array). With strict, values must be identical; otherwise they compare
// loosely, as PHP's == does ("1" equals 1).
func (j *JSONString) AssertSubset(t TB, expected any, strict bool) {
	t.Helper()
	if !j.valid(t) {
		return
	}
	exp, ok := normalizeFor(t, expected)
	if !ok {
		return
	}
	patched := replaceRecursive(j.decoded, exp)
	equal := looseEqual(j.decoded, patched)
	if strict {
		equal = strictEqual(j.decoded, patched)
	}
	if !equal {
		t.Errorf("Unable to find JSON: \n\n[%s]\n\nwithin response JSON:\n\n[%s].\n\n",
			encode(exp, true, false), encode(j.decoded, true, false))
	}
}

// AssertExact asserts that the document equals expected exactly; only the
// order of object keys may differ (assertExactJson).
func (j *JSONString) AssertExact(t TB, expected any) {
	t.Helper()
	if !j.valid(t) {
		return
	}
	exp, ok := normalizeFor(t, expected)
	if !ok {
		return
	}
	want, got := encode(sortKeys(exp), true, false), encode(sortKeys(j.decoded), true, false)
	if want != got {
		t.Errorf("Failed asserting that two strings are equal.\n--- Expected\n%s\n+++ Actual\n%s", want, got)
	}
}

// AssertSimilar asserts that the document equals expected when objects and
// arrays are both sorted recursively (assertSimilarJson).
func (j *JSONString) AssertSimilar(t TB, expected any) {
	t.Helper()
	if !j.valid(t) {
		return
	}
	exp, ok := normalizeFor(t, expected)
	if !ok {
		return
	}
	want, got := encode(sortRecursive(exp), false, false), encode(sortRecursive(j.decoded), false, false)
	if want != got {
		t.Errorf("Failed asserting that two strings are equal.\n--- Expected\n%s\n+++ Actual\n%s", want, got)
	}
}

// fragmentNeedles returns, for each entry of a sorted fragment, its display
// form and the strings that find it inside the canonical document.
func fragmentNeedles(frag any) (shows []string, needles [][]string) {
	add := func(show, needle string) {
		shows = append(shows, show)
		needles = append(needles, []string{needle + "]", needle + "}", needle + ","})
	}
	switch f := frag.(type) {
	case *object:
		for _, k := range f.keys {
			n := encodeString(k) + ":" + encode(f.vals[k], false, true)
			add("{"+n+"}", n)
		}
	case []any:
		for _, v := range f {
			n := encode(v, false, true)
			add("["+n+"]", n)
		}
	}
	return shows, needles
}

func containsAny(s string, needles []string) bool {
	for _, n := range needles {
		if strings.Contains(s, n) {
			return true
		}
	}
	return false
}

// AssertFragment asserts that every entry of fragment appears somewhere in
// the document (assertJsonFragment).
func (j *JSONString) AssertFragment(t TB, fragment any) {
	t.Helper()
	if !j.valid(t) {
		return
	}
	frag, ok := normalizeFor(t, fragment)
	if !ok {
		return
	}
	if !isArray(frag) {
		t.Errorf("The JSON fragment must be an object or an array.")
		return
	}
	actual := encode(sortRecursive(j.decoded), false, true)
	shows, needles := fragmentNeedles(sortRecursive(frag))
	for i, n := range needles {
		if !containsAny(actual, n) {
			t.Errorf("Unable to find JSON fragment: \n\n[%s]\n\nwithin\n\n[%s].", shows[i], actual)
		}
	}
}

// AssertMissing asserts that no entry of fragment appears in the document
// (assertJsonMissing). With exact, it fails only when every entry appears
// (assertJsonMissingExact).
func (j *JSONString) AssertMissing(t TB, fragment any, exact bool) {
	t.Helper()
	if !j.valid(t) {
		return
	}
	frag, ok := normalizeFor(t, fragment)
	if !ok {
		return
	}
	if !isArray(frag) {
		t.Errorf("The JSON fragment must be an object or an array.")
		return
	}
	actual := encode(sortRecursive(j.decoded), false, true)
	shows, needles := fragmentNeedles(sortRecursive(frag))
	if exact {
		for _, n := range needles {
			if !containsAny(actual, n) {
				return
			}
		}
		t.Errorf("Found unexpected JSON fragment: \n\n[%s]\n\nwithin\n\n[%s].", encode(frag, false, true), actual)
		return
	}
	for i, n := range needles {
		if containsAny(actual, n) {
			t.Errorf("Found unexpected JSON fragment: \n\n[%s]\n\nwithin\n\n[%s].", shows[i], actual)
		}
	}
}

// AssertMissingPath asserts that path does not exist. A "*" segment matches
// any single key, so "data.*.secret" fails when any element has a secret.
func (j *JSONString) AssertMissingPath(t TB, path string) {
	t.Helper()
	if !j.valid(t) {
		return
	}
	if !strings.Contains(path, "*") {
		if arrHas(j.decoded, path) {
			// The source's PHPUnit message, with the path added.
			t.Errorf("Failed asserting that true is false. Found unexpected path [%s] within the response JSON.", path)
		}
		return
	}
	segs := strings.Split(path, ".")
	for i, s := range segs {
		if s == "*" {
			segs[i] = `[^.]+`
		} else {
			segs[i] = regexp.QuoteMeta(s)
		}
	}
	re := regexp.MustCompile(`^` + strings.Join(segs, `\.`) + `(\.|$)`)
	for _, k := range dotKeys(j.decoded, "") {
		if re.MatchString(k) {
			t.Errorf("Found unexpected path [%s] within the response JSON.", path)
			return
		}
	}
}

// AssertPath asserts that the value at path is identical to expected, or,
// when expected is a func(any) bool, that the func accepts it. A missing
// path has the value nil.
func (j *JSONString) AssertPath(t TB, path string, expected any) {
	t.Helper()
	if !j.valid(t) {
		return
	}
	actual, _ := dataGet(j.decoded, path)
	if fn, ok := expected.(func(any) bool); ok {
		if !fn(plain(actual)) {
			t.Errorf("Failed asserting that false is true: the value at path [%s] was marked as invalid using a closure.", path)
		}
		return
	}
	exp, ok := normalizeFor(t, expected)
	if !ok {
		return
	}
	if !strictEqual(exp, actual) {
		t.Errorf("%s (path [%s])", identicalMessage(actual, exp), path)
	}
}

// AssertPathCanonicalizing asserts that the array at path holds the expected
// values in any order.
func (j *JSONString) AssertPathCanonicalizing(t TB, path string, expected []any) {
	t.Helper()
	if !j.valid(t) {
		return
	}
	if expected == nil {
		expected = []any{}
	}
	exp, ok := normalizeFor(t, expected)
	if !ok {
		return
	}
	actual, _ := dataGet(j.decoded, path)
	if !looseEqual(sortRecursive(exp), sortRecursive(actual)) {
		t.Errorf("Failed asserting that two arrays are equal (path [%s]).\n--- Expected\n%s\n+++ Actual\n%s",
			path, encode(sortRecursive(exp), true, false), encode(sortRecursive(actual), true, false))
	}
}

// structEntry is one key of a JSON structure: a leaf key, or a key with a
// nested structure (Sub), where the key "*" applies Sub to every element.
type structEntry struct {
	key    string
	sub    any
	hasSub bool
}

// structureEntries reads a structure: a []any (or []string) of keys, where
// an element may also be a map[string]any of keys to nested structures, or a
// map[string]any directly. Map keys are read in sorted order.
func structureEntries(s any) ([]structEntry, error) {
	var out []structEntry
	addMap := func(m map[string]any) {
		for _, k := range slices.Sorted(mapKeys(m)) {
			v := m[k]
			if v == nil {
				out = append(out, structEntry{key: k})
				continue
			}
			if str, ok := v.(string); ok {
				out = append(out, structEntry{key: str})
				continue
			}
			out = append(out, structEntry{key: k, sub: v, hasSub: true})
		}
	}
	switch v := s.(type) {
	case []string:
		for _, k := range v {
			out = append(out, structEntry{key: k})
		}
	case map[string]any:
		addMap(v)
	case []any:
		for _, e := range v {
			switch e := e.(type) {
			case string:
				out = append(out, structEntry{key: e})
			case int:
				out = append(out, structEntry{key: strconv.Itoa(e)})
			case map[string]any:
				addMap(e)
			default:
				return nil, fmt.Errorf("unsupported JSON structure element of type %T", e)
			}
		}
	default:
		return nil, fmt.Errorf("unsupported JSON structure of type %T", s)
	}
	return out, nil
}

func mapKeys(m map[string]any) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// AssertStructure asserts that the document has the keys of structure
// (assertJsonStructure). With exact, each level must have no other keys
// (assertExactJsonStructure). A nil structure always passes.
//
// A structure is a []any of keys whose elements may be map[string]any for
// nested keys, the Go form of the source's mixed arrays:
//
//	[]any{"meta", map[string]any{"data": map[string]any{"*": []any{"id", "name"}}}}
func (j *JSONString) AssertStructure(t TB, structure any, exact bool) {
	t.Helper()
	if !j.valid(t) || structure == nil {
		return
	}
	assertStructure(t, j.decoded, structure, exact, "")
}

func assertStructure(t TB, data, structure any, exact bool, path string) bool {
	t.Helper()
	entries, err := structureEntries(structure)
	if err != nil {
		t.Errorf("%v", err)
		return false
	}
	where := "the response JSON"
	if path != "" {
		where = "[" + path + "]"
	}
	if exact {
		if !isArray(data) {
			t.Errorf("Failed asserting that %s is of type array.", where)
			return false
		}
		keys := make([]string, 0, len(entries))
		for _, e := range entries {
			keys = append(keys, e.key)
		}
		if len(keys) != 1 || keys[0] != "*" {
			actual := arrayKeys(data)
			slices.Sort(keys)
			slices.Sort(actual)
			if !slices.Equal(keys, actual) {
				t.Errorf("Failed asserting that two arrays are equal: the keys of %s are [%s], expected [%s].",
					where, strings.Join(actual, ", "), strings.Join(keys, ", "))
				return false
			}
		}
	}
	for _, e := range entries {
		switch {
		case e.hasSub && e.key == "*":
			if !isArray(data) {
				t.Errorf("Failed asserting that %s is of type array.", where)
				return false
			}
			for _, k := range arrayKeys(data) {
				item, _ := arrayGet(data, k)
				if !assertStructure(t, item, e.sub, exact, joinPath(path, k)) {
					return false
				}
			}
		case e.hasSub:
			item, ok := arrayGet(data, e.key)
			if !ok {
				t.Errorf("Failed asserting that %s has the key '%s'.", where, e.key)
				return false
			}
			if !assertStructure(t, item, e.sub, exact, joinPath(path, e.key)) {
				return false
			}
		default:
			if _, ok := arrayGet(data, e.key); !ok {
				t.Errorf("Failed asserting that %s has the key '%s'.", where, e.key)
				return false
			}
		}
	}
	return true
}

func joinPath(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

// AssertCount asserts that the array or object at key ("" for the whole
// document) has count elements.
func (j *JSONString) AssertCount(t TB, count int, key string) {
	t.Helper()
	if !j.valid(t) {
		return
	}
	v, _ := dataGet(j.decoded, key)
	n, ok := countOf(v)
	if !ok {
		t.Errorf("Failed to assert that the response count matched the expected %d: the value at [%s] is not countable.", count, key)
		return
	}
	if n != count {
		t.Errorf("Failed to assert that the response count matched the expected %d (actual %d).", count, n)
	}
}

// AssertIsArray asserts that the value at key ("" for the whole document)
// is a JSON array.
func (j *JSONString) AssertIsArray(t TB, key string) {
	t.Helper()
	if !j.valid(t) {
		return
	}
	v, _ := dataGet(j.decoded, key)
	if _, ok := v.([]any); !ok {
		t.Errorf("Failed asserting that %s is a JSON array.", describeKey(key))
	}
}

// AssertIsObject asserts that the value at key ("" for the whole document)
// is a JSON object.
func (j *JSONString) AssertIsObject(t TB, key string) {
	t.Helper()
	if !j.valid(t) {
		return
	}
	v, _ := dataGet(j.decoded, key)
	if _, ok := v.(*object); !ok {
		t.Errorf("Failed asserting that %s is a JSON object.", describeKey(key))
	}
}

func describeKey(key string) string {
	if key == "" {
		return "the response JSON"
	}
	return "the JSON at [" + key + "]"
}

// ---------------------------------------------------------------------------
// Ordered JSON values.

// object is a JSON object that remembers the order of its keys.
type object struct {
	keys []string
	vals map[string]any
}

func newObject() *object { return &object{vals: map[string]any{}} }

func (o *object) set(k string, v any) {
	if _, ok := o.vals[k]; !ok {
		o.keys = append(o.keys, k)
	}
	o.vals[k] = v
}

func decodeOrdered(b []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	v, err := decodeValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !stderrors.Is(err, io.EOF) {
		return nil, stderrors.New("unexpected data after the JSON value")
	}
	return v, nil
}

func decodeValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	d, ok := tok.(json.Delim)
	if !ok {
		return tok, nil
	}
	switch d {
	case '{':
		o := newObject()
		for dec.More() {
			kt, err := dec.Token()
			if err != nil {
				return nil, err
			}
			k, _ := kt.(string)
			v, err := decodeValue(dec)
			if err != nil {
				return nil, err
			}
			o.set(k, v)
		}
		_, err = dec.Token()
		return o, err
	default: // '['
		list := []any{}
		for dec.More() {
			v, err := decodeValue(dec)
			if err != nil {
				return nil, err
			}
			list = append(list, v)
		}
		_, err = dec.Token()
		return list, err
	}
}

// normalize turns a Go value into the ordered JSON form by encoding it.
func normalize(v any) (any, error) {
	switch v.(type) {
	case nil:
		return nil, nil
	case *object:
		return v, nil
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return decodeOrdered(buf.Bytes())
}

func normalizeFor(t TB, v any) (any, bool) {
	t.Helper()
	n, err := normalize(v)
	if err != nil {
		t.Errorf("cannot encode the expected value as JSON: %v", err)
		return nil, false
	}
	return n, true
}

// plain converts the ordered form to map[string]any / []any, with integers
// as int (or float64 when they do not fit) and other numbers as float64.
func plain(v any) any {
	switch v := v.(type) {
	case *object:
		m := make(map[string]any, len(v.keys))
		for _, k := range v.keys {
			m[k] = plain(v.vals[k])
		}
		return m
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = plain(e)
		}
		return out
	case json.Number:
		if i, err := strconv.Atoi(string(v)); err == nil {
			return i
		}
		f, _ := v.Float64()
		return f
	default:
		return v
	}
}

func isArray(v any) bool {
	switch v.(type) {
	case *object, []any:
		return true
	}
	return false
}

// arrayKeys returns the keys of an object, or the indexes of a list.
func arrayKeys(v any) []string {
	switch v := v.(type) {
	case *object:
		return slices.Clone(v.keys)
	case []any:
		keys := make([]string, len(v))
		for i := range v {
			keys[i] = strconv.Itoa(i)
		}
		return keys
	}
	return nil
}

func listIndex(seg string, n int) (int, bool) {
	i, err := strconv.Atoi(seg)
	if err != nil || i < 0 || i >= n || strconv.Itoa(i) != seg {
		return 0, false
	}
	return i, true
}

// arrayGet reads one key of an object or list.
func arrayGet(v any, key string) (any, bool) {
	switch v := v.(type) {
	case *object:
		e, ok := v.vals[key]
		return e, ok
	case []any:
		if i, ok := listIndex(key, len(v)); ok {
			return v[i], true
		}
	}
	return nil, false
}

func countOf(v any) (int, bool) {
	switch v := v.(type) {
	case *object:
		return len(v.keys), true
	case []any:
		return len(v), true
	}
	return 0, false
}

// arrGet is the source's Arr::get: "" is the value itself, a literal key
// wins over a dot path.
func arrGet(v any, key string) (any, bool) {
	if key == "" {
		return v, true
	}
	if e, ok := arrayGet(v, key); ok {
		return e, true
	}
	if !strings.Contains(key, ".") {
		return nil, false
	}
	for _, seg := range strings.Split(key, ".") {
		e, ok := arrayGet(v, seg)
		if !ok {
			return nil, false
		}
		v = e
	}
	return v, true
}

// arrHas is the source's Arr::has for one key: "" never exists.
func arrHas(v any, key string) bool {
	if key == "" {
		return false
	}
	_, ok := arrGet(v, key)
	return ok
}

// dataGet is the source's data_get: "*" segments collect the rest of the
// path from every element (nil for those without it), and collapse one
// level when the rest has another "*".
func dataGet(v any, path string) (any, bool) {
	if path == "" {
		return v, true
	}
	segs := strings.Split(path, ".")
	for i, seg := range segs {
		if seg == "*" {
			if !isArray(v) {
				return nil, false
			}
			rest := strings.Join(segs[i+1:], ".")
			out := []any{}
			for _, k := range arrayKeys(v) {
				item, _ := arrayGet(v, k)
				r, _ := dataGet(item, rest)
				out = append(out, r)
			}
			if slices.Contains(segs[i+1:], "*") {
				var collapsed []any
				for _, r := range out {
					switch r := r.(type) {
					case []any:
						collapsed = append(collapsed, r...)
					case *object:
						for _, k := range r.keys {
							collapsed = append(collapsed, r.vals[k])
						}
					}
				}
				if collapsed == nil {
					collapsed = []any{}
				}
				out = collapsed
			}
			return out, true
		}
		e, ok := arrayGet(v, seg)
		if !ok {
			return nil, false
		}
		v = e
	}
	return v, true
}

// dotKeys flattens to dot paths, as Arr::dot does: empty arrays are leaves.
func dotKeys(v any, prefix string) []string {
	var out []string
	for _, k := range arrayKeys(v) {
		e, _ := arrayGet(v, k)
		if n, ok := countOf(e); ok && n > 0 {
			out = append(out, dotKeys(e, prefix+k+".")...)
			continue
		}
		out = append(out, prefix+k)
	}
	return out
}

// isList reports whether an object's keys are 0..n-1 in order, which PHP
// treats (and encodes) as a list.
func (o *object) isList() bool {
	for i, k := range o.keys {
		if k != strconv.Itoa(i) {
			return false
		}
	}
	return true
}

// entries returns the key/value pairs of an object or list.
func entries(v any) ([]string, map[string]any) {
	switch v := v.(type) {
	case *object:
		return v.keys, v.vals
	case []any:
		keys := arrayKeys(v)
		m := make(map[string]any, len(v))
		for i, e := range v {
			m[keys[i]] = e
		}
		return keys, m
	}
	return nil, nil
}

// ---------------------------------------------------------------------------
// Comparison.

type number struct {
	isInt bool
	i     *big.Int
	f     float64
}

func parseNumber(n json.Number) number {
	s := string(n)
	if !strings.ContainsAny(s, ".eE") {
		if i, ok := new(big.Int).SetString(s, 10); ok {
			return number{isInt: true, i: i}
		}
	}
	f, _ := n.Float64()
	return number{f: f}
}

func (n number) float() float64 {
	if n.isInt {
		f, _ := new(big.Float).SetInt(n.i).Float64()
		return f
	}
	return n.f
}

// strictEqual is PHP's === after sorting object keys: the same types, the
// same values, and for arrays the same keys. An empty object equals an
// empty list, as both are an empty PHP array.
func strictEqual(a, b any) bool {
	switch av := a.(type) {
	case json.Number:
		bv, ok := b.(json.Number)
		if !ok {
			return false
		}
		an, bn := parseNumber(av), parseNumber(bv)
		if an.isInt != bn.isInt {
			return false
		}
		if an.isInt {
			return an.i.Cmp(bn.i) == 0
		}
		return an.f == bn.f
	case *object, []any:
		if !isArray(b) {
			return false
		}
		return arraysEqual(a, b, strictEqual)
	default:
		if isArray(b) {
			return false
		}
		if _, ok := b.(json.Number); ok {
			return false
		}
		return a == b
	}
}

func arraysEqual(a, b any, eq func(x, y any) bool) bool {
	ak, am := entries(a)
	bk, bm := entries(b)
	if len(ak) != len(bk) {
		return false
	}
	for _, k := range ak {
		bv, ok := bm[k]
		if !ok || !eq(am[k], bv) {
			return false
		}
	}
	return true
}

// truthy is PHP's boolean conversion.
func truthy(v any) bool {
	switch v := v.(type) {
	case nil:
		return false
	case bool:
		return v
	case string:
		return v != "" && v != "0"
	case json.Number:
		return parseNumber(v).float() != 0
	case *object:
		return len(v.keys) > 0
	case []any:
		return len(v) > 0
	}
	return true
}

func numericString(s string) (json.Number, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", false
	}
	if _, err := strconv.ParseFloat(s, 64); err != nil {
		return "", false
	}
	return json.Number(s), true
}

// looseEqual is PHP 8's == for JSON values.
func looseEqual(a, b any) bool {
	if isArray(a) || isArray(b) {
		if isArray(a) && isArray(b) {
			return arraysEqual(a, b, looseEqual)
		}
		other := a
		if isArray(a) {
			other = b
		}
		switch other.(type) {
		case nil, bool:
			return truthy(a) == truthy(b)
		}
		return false
	}
	switch a.(type) {
	case nil, bool:
		return truthy(a) == truthy(b)
	}
	switch b.(type) {
	case nil, bool:
		return truthy(a) == truthy(b)
	}
	an, aNum := a.(json.Number)
	bn, bNum := b.(json.Number)
	as, aStr := a.(string)
	bs, bStr := b.(string)
	switch {
	case aNum && bNum:
		return parseNumber(an).float() == parseNumber(bn).float()
	case aStr && bStr:
		if x, ok := numericString(as); ok {
			if y, ok := numericString(bs); ok {
				return parseNumber(x).float() == parseNumber(y).float()
			}
		}
		return as == bs
	case aNum && bStr:
		if y, ok := numericString(bs); ok {
			return parseNumber(an).float() == parseNumber(y).float()
		}
		return string(an) == bs
	case aStr && bNum:
		return looseEqual(b, a)
	}
	return false
}

// replaceRecursive is PHP's array_replace_recursive(base, repl).
func replaceRecursive(base, repl any) any {
	if !isArray(base) || !isArray(repl) {
		return repl
	}
	out := newObject()
	bk, bm := entries(base)
	for _, k := range bk {
		out.set(k, bm[k])
	}
	rk, rm := entries(repl)
	for _, k := range rk {
		if cur, ok := out.vals[k]; ok && isArray(cur) && isArray(rm[k]) {
			out.set(k, replaceRecursive(cur, rm[k]))
			continue
		}
		out.set(k, rm[k])
	}
	if _, isList := base.([]any); isList && out.isList() {
		list := make([]any, len(out.keys))
		for i, k := range out.keys {
			list[i] = out.vals[k]
		}
		return list
	}
	return out
}

// compareKeys orders keys as PHP's ksort does: integers numerically and
// before other strings, which compare byte-wise.
func compareKeys(a, b string) int {
	ai, aerr := strconv.Atoi(a)
	bi, berr := strconv.Atoi(b)
	switch {
	case aerr == nil && berr == nil:
		return ai - bi
	case aerr == nil:
		return -1
	case berr == nil:
		return 1
	}
	return strings.Compare(a, b)
}

// sortKeys sorts object keys at every level and keeps list order.
func sortKeys(v any) any {
	switch v := v.(type) {
	case *object:
		keys := slices.Clone(v.keys)
		slices.SortFunc(keys, compareKeys)
		o := newObject()
		for _, k := range keys {
			o.set(k, sortKeys(v.vals[k]))
		}
		return o
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = sortKeys(e)
		}
		return out
	}
	return v
}

// sortRecursive is Arr::sortRecursive: objects sorted by key, lists by
// value, at every level.
func sortRecursive(v any) any {
	switch v := v.(type) {
	case *object:
		if v.isList() {
			list := make([]any, len(v.keys))
			for i, k := range v.keys {
				list[i] = v.vals[k]
			}
			return sortRecursive(list)
		}
		return sortKeys(objectMap(v, sortRecursive))
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = sortRecursive(e)
		}
		sort.SliceStable(out, func(i, j int) bool { return compareValues(out[i], out[j]) < 0 })
		return out
	}
	return v
}

func objectMap(o *object, fn func(any) any) *object {
	out := newObject()
	for _, k := range o.keys {
		out.set(k, fn(o.vals[k]))
	}
	return out
}

func compareValues(a, b any) int {
	an, aNum := a.(json.Number)
	bn, bNum := b.(json.Number)
	if aNum && bNum {
		x, y := parseNumber(an).float(), parseNumber(bn).float()
		switch {
		case x < y:
			return -1
		case x > y:
			return 1
		}
		return 0
	}
	as, aStr := a.(string)
	bs, bStr := b.(string)
	if aStr && bStr {
		return strings.Compare(as, bs)
	}
	return strings.Compare(encode(a, false, true), encode(b, false, true))
}

// ---------------------------------------------------------------------------
// Encoding.

func encodeString(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(buf.String(), "\n")
}

// encode writes v as JSON, pretty-printed with four spaces when pretty.
// With php, empty objects and objects keyed 0..n-1 encode as lists, as the
// source's json_encode of a decoded array does.
func encode(v any, pretty, php bool) string {
	var sb strings.Builder
	writeJSON(&sb, v, pretty, php, 0)
	return sb.String()
}

func writeJSON(sb *strings.Builder, v any, pretty, php bool, depth int) {
	nl := func(d int) {
		if pretty {
			sb.WriteByte('\n')
			sb.WriteString(strings.Repeat("    ", d))
		}
	}
	switch v := v.(type) {
	case nil:
		sb.WriteString("null")
	case bool:
		sb.WriteString(strconv.FormatBool(v))
	case json.Number:
		sb.WriteString(string(v))
	case string:
		sb.WriteString(encodeString(v))
	case []any:
		if len(v) == 0 {
			sb.WriteString("[]")
			return
		}
		sb.WriteByte('[')
		for i, e := range v {
			if i > 0 {
				sb.WriteByte(',')
			}
			nl(depth + 1)
			writeJSON(sb, e, pretty, php, depth+1)
		}
		nl(depth)
		sb.WriteByte(']')
	case *object:
		if php && v.isList() {
			list := make([]any, len(v.keys))
			for i, k := range v.keys {
				list[i] = v.vals[k]
			}
			writeJSON(sb, list, pretty, php, depth)
			return
		}
		if len(v.keys) == 0 {
			sb.WriteString("{}")
			return
		}
		sb.WriteByte('{')
		for i, k := range v.keys {
			if i > 0 {
				sb.WriteByte(',')
			}
			nl(depth + 1)
			sb.WriteString(encodeString(k))
			sb.WriteByte(':')
			if pretty {
				sb.WriteByte(' ')
			}
			writeJSON(sb, v.vals[k], pretty, php, depth+1)
		}
		nl(depth)
		sb.WriteByte('}')
	default:
		fmt.Fprintf(sb, "%v", v)
	}
}

// export formats a value the way PHPUnit's failure messages do.
func export(v any) string {
	if s, ok := v.(string); ok {
		return "'" + s + "'"
	}
	return encode(v, false, false)
}

// phpString is PHP's string conversion of a scalar, used in messages.
func phpString(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case bool:
		if v {
			return "1"
		}
		return ""
	case string:
		return v
	case json.Number:
		return string(v)
	}
	return encode(v, false, false)
}

func identicalMessage(actual, expected any) string {
	_, as := actual.(string)
	_, es := expected.(string)
	if as && es {
		return fmt.Sprintf("Failed asserting that two strings are identical.\n--- Expected\n%s\n+++ Actual\n%s",
			export(expected), export(actual))
	}
	return fmt.Sprintf("Failed asserting that %s is identical to %s.", export(actual), export(expected))
}

// gettype is PHP's gettype for a decoded JSON value.
func gettype(v any) string {
	switch v := v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case string:
		return "string"
	case json.Number:
		if parseNumber(v).isInt {
			return "integer"
		}
		return "double"
	}
	return "array"
}
