package httptest

import (
	stderrors "errors"
	"io"
	stdhttp "net/http"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
)

// fakeT records failures instead of failing the real test.
type fakeT struct {
	testing.TB
	failed []string
}

func (f *fakeT) Helper()                        {}
func (f *fakeT) Errorf(format string, a ...any) { f.failed = append(f.failed, format) }
func (f *fakeT) Fatalf(format string, a ...any) { f.failed = append(f.failed, format) }

func handler(c *http.Ctx) error {
	switch c.Path() {
	case "json":
		return c.JSON(201, map[string]any{"user": map[string]any{"name": c.InputString("name"), "age": 30}})
	case "fail":
		return errors.HTTP(422, "Invalid.")
	}
	c.SetHeader("X-Test", "yes")
	return c.String(200, "hello "+c.InputString("name"))
}

func TestRequestsAndAssertions(t *testing.T) {
	Call(t, handler, NewRequest("GET", "/?name=sam", nil)).
		AssertOK().AssertHeader("X-Test", "yes").AssertSee("hello", "sam").AssertDontSee("bye")

	Call(t, handler, JSONRequest("POST", "/json", map[string]string{"name": "Sameh"})).
		AssertStatus(201).AssertJSON("user.name", "Sameh").AssertJSON("user.age", 30)

	Call(t, handler, FormRequest("POST", "/", map[string]string{"name": "a b&c"})).AssertSee("hello a b&c")
	Call(t, handler, NewRequest("GET", "/fail", nil)).AssertStatus(422).AssertSee("Invalid.")

	for _, body := range []any{"s", []byte("b"), strings.NewReader("r")} {
		r := NewRequest("POST", "/", body)
		if b, _ := io.ReadAll(r.Body); len(b) != 1 {
			t.Errorf("body %T not used", body)
		}
	}
	Serve(t, stdhttp.NotFoundHandler(), NewRequest("GET", "/", nil)).AssertStatus(404)
}

func TestAssertionFailures(t *testing.T) {
	ft := &fakeT{TB: t}
	resp := Serve(ft, http.StdHandler(handler, nil), NewRequest("GET", "/?name=x", nil))
	resp.AssertStatus(500).AssertHeader("X-Test", "no").AssertSee("missing").AssertDontSee("hello").AssertJSON("a", 1)
	if len(ft.failed) != 6 {
		t.Errorf("failures = %d, want 6: %v", len(ft.failed), ft.failed)
	}
	jt := &fakeT{TB: t}
	Serve(jt, http.StdHandler(handler, nil), JSONRequest("POST", "/json", nil)).AssertJSON("user.missing", 1).AssertJSON("user.age", 31)
	if len(jt.failed) != 2 {
		t.Errorf("JSON failures = %v", jt.failed)
	}
}

// TestSharedAssertionNames checks the names this response shares with the
// testing package's response: AssertOk and AssertJSONPath.
func TestSharedAssertionNames(t *testing.T) {
	Call(t, handler, JSONRequest("POST", "/json", map[string]string{"name": "Sameh"})).
		AssertStatus(201).
		AssertJSONPath("user.name", "Sameh").
		AssertJSONPath("user.age", func(v any) bool { return v.(float64) > 18 })
	Call(t, handler, NewRequest("GET", "/?name=sam", nil)).AssertOk()

	ft := &fakeT{TB: t}
	Serve(ft, http.StdHandler(handler, nil), JSONRequest("POST", "/json", nil)).
		AssertOk().
		AssertJSONPath("user.age", func(v any) bool { return v.(float64) > 40 }).
		AssertJSONPath("user.missing", 1)
	if len(ft.failed) != 3 {
		t.Errorf("failures = %d, want 3: %v", len(ft.failed), ft.failed)
	}
}

func TestPanicsOnBadInput(t *testing.T) {
	for name, fn := range map[string]func(){
		"body type": func() { NewRequest("GET", "/", 42) },
		"json":      func() { JSONRequest("POST", "/", func() {}) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: expected panic", name)
				}
			}()
			fn()
		}()
	}
	_ = stderrors.New
}
