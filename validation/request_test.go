package validation

import (
	"context"
	"encoding/json"
	stdErrors "errors"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/http/middleware"
)

// Ports FoundationFormRequestTest and the precognition integration tests
// (PrecognitionTest) of the source framework.

func jsonCtx(t testing.TB, body string, headers ...string) (*http.Ctx, *httptest.ResponseRecorder) {
	t.Helper()
	r := httptest.NewRequest("POST", "/posts", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json")
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Add(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	c := httpKit.Acquire(w, r)
	if tt, ok := t.(*testing.T); ok {
		tt.Cleanup(func() { httpKit.Release(c) })
	}
	return c, w
}

// precognitive runs fn inside HandlePrecognitiveRequests.
func precognitive(t *testing.T, c *http.Ctx, fn func(c *http.Ctx) error) error {
	t.Helper()
	return middleware.HandlePrecognitiveRequests()(fn)(c)
}

var storeRulesCalls atomic.Int32

type storePost struct {
	Title string   `json:"title"`
	Tags  []string `json:"tags"`
	Count int      `json:"count"`
}

func (r *storePost) Rules() RuleList {
	storeRulesCalls.Add(1)
	return RuleList{
		{Attribute: "title", Rules: "required|string|max:10"},
		{Attribute: "tags", Rules: "array"},
		{Attribute: "tags.*", Rules: "string"},
		{Attribute: "count", Rules: "integer"},
	}
}

func TestValidatedFillsStructAndCachesRules(t *testing.T) {
	before := storeRulesCalls.Load()
	for range 3 {
		c, _ := jsonCtx(t, `{"title":"Hi","tags":["a","b"],"count":3,"extra":"x"}`)
		req, err := Validated[storePost](c)
		if err != nil {
			t.Fatal(err)
		}
		if req.Title != "Hi" || len(req.Tags) != 2 || req.Count != 3 {
			t.Fatalf("req = %+v", req)
		}
	}
	if n := storeRulesCalls.Load() - before; n > 1 {
		t.Errorf("Rules called %d times, want at most once (cached per type)", n)
	}
}

func TestValidatedFailureReturnsError(t *testing.T) {
	c, _ := jsonCtx(t, `{"title":"far too long a title"}`)
	_, err := Validated[storePost](c)
	var verr *Error
	if !stdErrors.As(err, &verr) {
		t.Fatalf("err = %T %v", err, err)
	}
	if verr.StatusCode() != 422 || len(verr.Result.FailuresFor("title")) != 1 {
		t.Errorf("err = %+v", verr)
	}
}

type mapRules struct {
	Name string `json:"name"`
}

func (r *mapRules) Rules() Rules { return Rules{"name": "required"} }

type ctxRules struct {
	ID string `json:"id"`
}

func (r *ctxRules) Rules(c *http.Ctx) Rules {
	return Rules{"id": "required|in:" + c.Header("X-Allowed")}
}

type ctxList struct {
	ID string `json:"id"`
}

func (r *ctxList) Rules(c *http.Ctx) RuleList {
	return RuleList{{Attribute: "id", Rules: "required|in:" + c.Header("X-Allowed")}}
}

type noRules struct{}

type badRules struct{}

func (r *badRules) Rules() Rules { return Rules{"a": "no_such_rule"} }

type badCtxRules struct{}

func (r *badCtxRules) Rules(*http.Ctx) Rules { return Rules{"a": "no_such_rule"} }

func TestValidatedRuleForms(t *testing.T) {
	c, _ := jsonCtx(t, `{"name":"x"}`)
	if r, err := Validated[mapRules](c); err != nil || r.Name != "x" {
		t.Errorf("map: %v %v", r, err)
	}
	c, _ = jsonCtx(t, `{"id":"b"}`, "X-Allowed", "a,b")
	if r, err := Validated[ctxRules](c); err != nil || r.ID != "b" {
		t.Errorf("ctx map: %v %v", r, err)
	}
	c, _ = jsonCtx(t, `{"id":"b"}`, "X-Allowed", "a")
	if _, err := Validated[ctxList](c); err == nil {
		t.Error("ctx list: want failure")
	}
	c, _ = jsonCtx(t, `{}`)
	if _, err := Validated[noRules](c); err == nil || !strings.Contains(err.Error(), "no Rules method") {
		t.Errorf("no rules: %v", err)
	}
	if _, err := Validated[badRules](c); err == nil {
		t.Error("bad rules: want compile error")
	}
	if _, err := Validated[badCtxRules](c); err == nil {
		t.Error("bad ctx rules: want compile error")
	}
}

// full implements every optional interface.
type full struct {
	Name  string `json:"name"`
	Email string `json:"email"`

	calls []string
}

func (r *full) Rules() Rules { return Rules{"name": "required|min:3", "email": "required|email"} }

func (r *full) PrepareForValidation(c *http.Ctx, data map[string]any) map[string]any {
	r.calls = append(r.calls, "prepare")
	out := map[string]any{}
	for k, v := range data {
		out[k] = v
	}
	if s, ok := out["name"].(string); ok {
		out["name"] = strings.TrimSpace(s)
	}
	return out
}

func (r *full) Authorize(c *http.Ctx) error {
	r.calls = append(r.calls, "authorize")
	if c.Header("X-Deny") != "" {
		return ErrUnauthorized
	}
	return nil
}
func (r *full) Messages() map[string]string   { return map[string]string{"name.min": "Too short."} }
func (r *full) Attributes() map[string]string { return map[string]string{"email": "email address"} }
func (r *full) StopOnFirstFailure() bool      { return true }
func (r *full) ErrorBag() string              { return "post" }
func (r *full) RedirectTo(c *http.Ctx) string { return "/posts/create" }
func (r *full) ValidationOptions(*http.Ctx) []Option {
	return []Option{ExcludeUnvalidatedArrayKeys(true)}
}
func (r *full) After(res *Result) {
	r.calls = append(r.calls, "after")
	if res.Data()["name"] == "admin" {
		res.AddFailure("name", "not_in")
	}
}
func (r *full) PassedValidation(c *http.Ctx) error {
	if c.Header("X-Passed-Fail") != "" {
		return stdErrors.New("passed hook failed")
	}
	return nil
}
func (r *full) FailedValidation(c *http.Ctx, err *Error) error {
	if c.Header("X-Failed-Replace") != "" {
		return stdErrors.New("replaced")
	}
	return err
}

func TestValidatedOptionalInterfaces(t *testing.T) {
	// Prepared data is validated and decoded.
	c, _ := jsonCtx(t, `{"name":"  Taylor  ","email":"t@example.com"}`)
	r, err := Validated[full](c)
	if err != nil || r.Name != "Taylor" {
		t.Fatalf("r=%+v err=%v", r, err)
	}

	// Unauthorized: 403 before validation.
	c, _ = jsonCtx(t, `{}`, "X-Deny", "1")
	if _, err := Validated[full](c); !stdErrors.Is(err, ErrUnauthorized) {
		t.Errorf("deny: %v", err)
	}

	// Failure carries the error bag and redirect; stop on first failure.
	c, _ = jsonCtx(t, `{"name":"ab","email":"bad"}`)
	_, err = Validated[full](c)
	var verr *Error
	if !stdErrors.As(err, &verr) {
		t.Fatalf("err = %v", err)
	}
	if verr.ErrorBag != "post" || verr.RedirectTo != "/posts/create" {
		t.Errorf("verr = %+v", verr)
	}
	if n := len(verr.Result.Failures()); n != 1 {
		t.Errorf("failures = %d, want 1 (stop on first failure)", n)
	}

	// After hook adds failures.
	c, _ = jsonCtx(t, `{"name":"admin","email":"a@b.co"}`)
	if _, err := Validated[full](c); !stdErrors.As(err, &verr) || len(verr.Result.FailuresFor("name")) != 1 {
		t.Errorf("after: %v", err)
	}

	// FailedValidation may replace the error.
	c, _ = jsonCtx(t, `{}`, "X-Failed-Replace", "1")
	if _, err := Validated[full](c); err == nil || err.Error() != "replaced" {
		t.Errorf("failed hook: %v", err)
	}

	// PassedValidation errors are returned.
	c, _ = jsonCtx(t, `{"name":"Taylor","email":"t@example.com"}`, "X-Passed-Fail", "1")
	if _, err := Validated[full](c); err == nil || err.Error() != "passed hook failed" {
		t.Errorf("passed hook: %v", err)
	}
}

type errAuth struct{}

func (r *errAuth) Rules() Rules              { return Rules{} }
func (r *errAuth) Authorize(*http.Ctx) error { return stdErrors.New("nope") }

func TestValidatedAuthorizerErr(t *testing.T) {
	c, _ := jsonCtx(t, `{}`)
	if _, err := Validated[errAuth](c); err == nil || err.Error() != "nope" {
		t.Errorf("err = %v", err)
	}
}

type ownDecode struct{ Got map[string]any }

func (r *ownDecode) Rules() Rules { return Rules{"a": "required"} }
func (r *ownDecode) DecodeValidated(data map[string]any) error {
	if data["a"] == "boom" {
		return stdErrors.New("decode failed")
	}
	r.Got = data
	return nil
}

type badJSON struct {
	A int `json:"a"`
}

func (r *badJSON) Rules() Rules { return Rules{"a": "required"} }

func TestValidatedDecoding(t *testing.T) {
	c, _ := jsonCtx(t, `{"a":"x","b":"y"}`)
	r, err := Validated[ownDecode](c)
	if err != nil || r.Got["a"] != "x" || r.Got["b"] != nil {
		t.Errorf("r=%+v err=%v", r, err)
	}
	c, _ = jsonCtx(t, `{"a":"boom"}`)
	if _, err := Validated[ownDecode](c); err == nil {
		t.Error("decoder error lost")
	}
	c, _ = jsonCtx(t, `{"a":"not a number"}`)
	if _, err := Validated[badJSON](c); err == nil || !strings.Contains(err.Error(), "decode") {
		t.Errorf("json decode: %v", err)
	}
}

func TestValidatedCallerOptions(t *testing.T) {
	c, _ := jsonCtx(t, `{"title":"ok"}`)
	_, err := Validated[storePost](c, After(func(r *Result) { r.AddFailure("title", "in") }))
	if err == nil {
		t.Error("caller After option ignored")
	}
}

// Precognition (the source framework's PrecognitionTest).

func TestPrecognitionSuccessReturns204(t *testing.T) {
	c, w := jsonCtx(t, `{"title":"Hi"}`, "Precognition", "true")
	ran := false
	err := precognitive(t, c, func(c *http.Ctx) error {
		_, err := Validated[storePost](c)
		if err == nil {
			ran = true
		}
		return err
	})
	if ran {
		t.Fatal("handler continued after a precognitive validation")
	}
	var re *http.ResponseError
	if !stdErrors.As(err, &re) {
		t.Fatalf("err = %T %v", err, err)
	}
	if err := re.Render(c); err != nil {
		t.Fatal(err)
	}
	if w.Code != 204 || w.Header().Get("Precognition-Success") != "true" || w.Header().Get("Precognition") != "true" {
		t.Errorf("code=%d headers=%v", w.Code, w.Header())
	}
}

func TestPrecognitionFailureIs422(t *testing.T) {
	c, _ := jsonCtx(t, `{"title":"far too long a title","count":"x"}`, "Precognition", "true")
	err := precognitive(t, c, func(c *http.Ctx) error { _, err := Validated[storePost](c); return err })
	var verr *Error
	if !stdErrors.As(err, &verr) || len(verr.Result.Failures()) != 2 {
		t.Fatalf("err = %v", err)
	}
}

func TestPrecognitionValidateOnly(t *testing.T) {
	// Only "title" is validated: count's failure is ignored.
	c, _ := jsonCtx(t, `{"title":"Hi","count":"x"}`, "Precognition", "true", "Precognition-Validate-Only", "title")
	err := precognitive(t, c, func(c *http.Ctx) error { _, err := Validated[storePost](c); return err })
	var re *http.ResponseError
	if !stdErrors.As(err, &re) {
		t.Fatalf("err = %v", err)
	}

	// Wildcards match one segment; failures outside the list are dropped.
	c, _ = jsonCtx(t, `{"tags":["a",1],"count":"x"}`, "Precognition", "true", "Precognition-Validate-Only", "tags.*,missing")
	err = precognitive(t, c, func(c *http.Ctx) error { _, err := Validated[storePost](c); return err })
	var verr *Error
	if !stdErrors.As(err, &verr) {
		t.Fatalf("err = %v", err)
	}
	if got := len(verr.Result.Failures()); got != 1 || len(verr.Result.FailuresFor("tags.1")) != 1 {
		t.Errorf("failures = %+v", verr.Result.Failures())
	}

	// An empty header validates nothing, as the source's empty filter does.
	c, _ = jsonCtx(t, `{"count":"x"}`, "Precognition", "true", "Precognition-Validate-Only", "")
	err = precognitive(t, c, func(c *http.Ctx) error { _, err := Validated[storePost](c); return err })
	if !stdErrors.As(err, &re) {
		t.Errorf("empty validate-only: %v", err)
	}
}

func TestPrecognitionHeaderWithoutMiddlewareIsIgnored(t *testing.T) {
	c, _ := jsonCtx(t, `{"title":"Hi"}`, "Precognition", "true")
	if r, err := Validated[storePost](c); err != nil || r.Title != "Hi" {
		t.Errorf("r=%v err=%v", r, err)
	}
}

func TestValidateRequest(t *testing.T) {
	c, _ := jsonCtx(t, `{"a":"x","b":"y"}`)
	got, err := ValidateRequest(c, Rules{"a": "required"})
	if err != nil || got["a"] != "x" || got["b"] != nil {
		t.Errorf("got=%v err=%v", got, err)
	}
	if _, err := ValidateRequest(c, RuleList{{Attribute: "c", Rules: "required"}}); err == nil {
		t.Error("RuleList failure lost")
	}
	if _, err := ValidateRequest(c, Rules{"a": "string"}.MustCompile()); err != nil {
		t.Error(err)
	}
	if _, err := ValidateRequest(c, "required"); err == nil {
		t.Error("unsupported rules accepted")
	}
	if _, err := ValidateRequest(c, Rules{"a": "no_such_rule"}); err == nil {
		t.Error("compile error lost")
	}
	c, _ = jsonCtx(t, `{"a":"x"}`, "Precognition", "true")
	err = precognitive(t, c, func(c *http.Ctx) error { _, err := ValidateRequest(c, Rules{"a": "required"}); return err })
	var re *http.ResponseError
	if !stdErrors.As(err, &re) {
		t.Errorf("precognitive: %v", err)
	}
}

func TestDecodeField(t *testing.T) {
	file := &http.UploadedFile{}
	data := map[string]any{
		"s": "x", "n": 3.0, "si": "42", "b": "on", "bf": 1.0, "bad_bool": "maybe",
		"f": "1.5", "fi": 2, "u": "7", "un": -1, "uf": 1.5, "t": "2026-01-02 03:04:05",
		"tt": time.Unix(0, 0), "file": file, "files": []any{file, "x"},
		"m": map[string]any{"k": 1}, "list": []any{"a", nil, "c"}, "ints": []any{1.0, "2"}, "bools": []any{1.0, "0"},
		"badints": []any{"x"}, "null": nil, "obj": map[string]any{"A": 1}, "nb": true, "nf": 1.5,
		"i64": int64(9),
	}
	var s string
	var i int
	var i8 int8
	var i16 int16
	var i32 int32
	var i64 int64
	var u uint
	var u8 uint8
	var u16 uint16
	var u32 uint32
	var u64 uint64
	var f32 float32
	var f64 float64
	var b bool
	var tm time.Time
	var uf *http.UploadedFile
	var ufs []*http.UploadedFile
	var m map[string]any
	var a any
	var ss []string
	var is []int
	var i64s []int64
	var fs []float64
	var bs []bool
	var as []any
	var obj struct{ A int }

	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(DecodeField(data, "s", &s))
	must(DecodeField(data, "n", &s))
	must(DecodeField(data, "si", &i))
	must(DecodeField(data, "si", &i8))
	must(DecodeField(data, "si", &i16))
	must(DecodeField(data, "si", &i32))
	must(DecodeField(data, "i64", &i64))
	must(DecodeField(data, "u", &u))
	must(DecodeField(data, "u", &u8))
	must(DecodeField(data, "u", &u16))
	must(DecodeField(data, "u", &u32))
	must(DecodeField(data, "fi", &u64))
	must(DecodeField(data, "f", &f32))
	must(DecodeField(data, "fi", &f64))
	must(DecodeField(data, "b", &b))
	must(DecodeField(data, "t", &tm))
	must(DecodeField(data, "file", &uf))
	must(DecodeField(data, "files", &ufs))
	must(DecodeField(data, "m", &m))
	must(DecodeField(data, "s", &a))
	must(DecodeField(data, "list", &ss))
	must(DecodeField(data, "ints", &is))
	must(DecodeField(data, "ints", &i64s))
	must(DecodeField(data, "ints", &fs))
	must(DecodeField(data, "bools", &bs))
	must(DecodeField(data, "list", &as))
	must(DecodeField(data, "obj", &obj))
	if s != "3" || i != 42 || i8 != 42 || i64 != 9 || u != 7 || u64 != 2 || f32 != 1.5 || f64 != 2 || !b || tm.Year() != 2026 ||
		uf != file || len(ufs) != 1 || m["k"] != 1 || a != "x" || len(ss) != 3 || ss[2] != "c" || is[1] != 2 ||
		!bs[0] || len(as) != 3 || obj.A != 1 {
		t.Errorf("decoded: s=%q i=%d u=%d f32=%v b=%v tm=%v ss=%v is=%v obj=%v", s, i, u, f32, b, tm, ss, is, obj)
	}
	must(DecodeField(data, "tt", &tm))
	must(DecodeField(data, "bf", &b))
	must(DecodeField(data, "nb", &i))
	must(DecodeField(data, "nb", &s))
	must(DecodeField(data, "nf", &s))
	if !b || i != 1 || s != "1.5" {
		t.Errorf("b=%v i=%d s=%q", b, i, s)
	}

	// Missing keys keep the value; null zeroes it.
	s = "keep"
	must(DecodeField(data, "missing", &s))
	must(DecodeField(data, "null", &i))
	if s != "keep" || i != 0 {
		t.Errorf("s=%q i=%d", s, i)
	}

	for name, fn := range map[string]func() error{
		"bad bool":   func() error { return DecodeField(data, "bad_bool", &b) },
		"list str":   func() error { return DecodeField(data, "list", &s) },
		"bad int":    func() error { return DecodeField(data, "s", &i) },
		"frac int":   func() error { return DecodeField(data, "f", &i) },
		"frac int f": func() error { return DecodeField(data, "uf", &i) },
		"neg uint":   func() error { return DecodeField(data, "un", &u) },
		"frac uint":  func() error { return DecodeField(data, "uf", &u) },
		"bad float":  func() error { return DecodeField(data, "s", &f64) },
		"bad time":   func() error { return DecodeField(data, "s", &tm) },
		"not map":    func() error { return DecodeField(data, "s", &m) },
		"not list":   func() error { return DecodeField(data, "s", &ss) },
		"not anys":   func() error { return DecodeField(data, "s", &as) },
		"bad item":   func() error { return DecodeField(data, "badints", &is) },
		"bad json":   func() error { return DecodeField(data, "s", &obj) },
		"chan json":  func() error { return DecodeField(map[string]any{"c": make(chan int)}, "c", &obj) },
	} {
		if err := fn(); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestWithoutFiles(t *testing.T) {
	f := &http.UploadedFile{}
	got := withoutFiles(map[string]any{"a": f, "b": []any{f, "x", map[string]any{"c": f, "d": 1}}})
	m := got.(map[string]any)
	if _, ok := m["a"]; ok {
		t.Error("file kept")
	}
	list := m["b"].([]any)
	if len(list) != 2 || len(list[1].(map[string]any)) != 1 {
		t.Errorf("got %v", got)
	}
}

func TestFailuresError(t *testing.T) {
	f := Failures{{Rule: "password.mixed"}, {Rule: "password.numbers"}}
	if f.Error() != "validation: password.mixed, password.numbers" {
		t.Error(f.Error())
	}
	// A custom rule returning Failures records each.
	set := RuleList{{Attribute: "p", Rules: []any{multiRule{}}}}.MustCompile()
	res := set.Validate(context.Background(), map[string]any{"p": "x"})
	if got := res.FailuresFor("p"); len(got) != 2 || got[0].Rule != "a" || got[1].Rule != "b" {
		t.Errorf("failures = %+v", got)
	}
}

type multiRule struct{}

func (multiRule) Validate(*Value) error { return Failures{{Rule: "a"}, {Rule: "b"}} }

func BenchmarkValidatedSmallForm(b *testing.B) {
	const body = `{"title":"Hello","tags":["a","b"],"count":3}`
	b.ReportAllocs()
	for b.Loop() {
		r := httptest.NewRequest("POST", "/posts", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		c := httpKit.Acquire(httptest.NewRecorder(), r)
		if _, err := Validated[storePost](c); err != nil {
			b.Fatal(err)
		}
		httpKit.Release(c)
	}
}

func TestScalarConverters(t *testing.T) {
	if scalarString(json.Number("12")) != "12" || scalarString(false) != "" || scalarString(true) != "1" || scalarString(7) != "7" {
		t.Error("scalarString")
	}
	for _, v := range []any{true, 1.0, 1, int64(1), "yes"} {
		if b, err := toBool(v); err != nil || !b {
			t.Errorf("toBool(%v) = %v %v", v, b, err)
		}
	}
	for _, v := range []any{1, int64(1), 1.0, true, "1"} {
		if n, err := toInt(v, 64); err != nil || n != 1 {
			t.Errorf("toInt(%v) = %v %v", v, n, err)
		}
	}
	if n, _ := toInt(false, 64); n != 0 {
		t.Error("toInt(false)")
	}
	for _, v := range []any{1, 1.0, "1"} {
		if n, err := toUint(v, 64); err != nil || n != 1 {
			t.Errorf("toUint(%v) = %v %v", v, n, err)
		}
	}
	for _, v := range []any{1.0, 1, int64(1), "1"} {
		if f, err := toFloat(v, 64); err != nil || f != 1 {
			t.Errorf("toFloat(%v) = %v %v", v, f, err)
		}
	}
	if err := decode(&struct{}{}, map[string]any{"c": make(chan int)}); err == nil {
		t.Error("decode marshal error lost")
	}
}

// boolAuth uses the bool form of Authorize, which 1.0 refuses.
type boolAuth struct {
	Name string `json:"name"`
}

func (r *boolAuth) Rules() Rules                     { return Rules{"name": "required"} }
func (r *boolAuth) Authorize(c *http.Ctx) bool       { return c.Header("X-Deny") == "" }
func (r *boolAuth) PassedValidation(*http.Ctx) error { return nil }

var (
	_ RulesProvider   = (*boolAuth)(nil)
	_ PassedValidator = (*boolAuth)(nil)
	_ Authorizer      = (*full)(nil)
)

// A request with the old bool Authorize is refused with an error that
// names the fix, never let through as one without an authorizer.
func TestBoolAuthorizerIsRefused(t *testing.T) {
	c, _ := jsonCtx(t, `{"name":"x"}`)
	_, err := Validated[boolAuth](c)
	if err == nil || stdErrors.Is(err, ErrUnauthorized) || !strings.Contains(err.Error(), "must return error") {
		t.Errorf("err = %v", err)
	}
}
