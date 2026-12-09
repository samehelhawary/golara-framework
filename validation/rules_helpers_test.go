package validation

import (
	"bytes"
	"context"
	"mime/multipart"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// ruleCase is one row of a rule table: the rules for attribute "x", the
// data, and whether validation passes.
type ruleCase struct {
	rules any
	data  map[string]any
	want  bool
}

// X is shorthand for data holding only x.
func X(v any) map[string]any { return map[string]any{"x": v} }

type fixedClock time.Time

func (c fixedClock) Now() time.Time { return time.Time(c) }

// testNow is the clock the date tests run at.
var testNow = time.Date(2024, 6, 15, 12, 0, 0, 0, time.UTC)

func testCtx() context.Context {
	return chrono.WithClock(context.Background(), fixedClock(testNow))
}

func passes(t testing.TB, rules any, data map[string]any) bool {
	t.Helper()
	set, err := Rules{"x": rules}.Compile()
	if err != nil {
		t.Fatalf("compile %v: %v", rules, err)
	}
	return set.Validate(testCtx(), data).Passes()
}

func runCases(t *testing.T, cases []ruleCase) {
	t.Helper()
	for i, c := range cases {
		if got := passes(t, c.rules, c.data); got != c.want {
			t.Errorf("#%d %v with %#v: passes = %v, want %v", i, c.rules, c.data, got, c.want)
		}
	}
}

// upload builds an uploaded file with the given client name and content.
func upload(t testing.TB, name string, content []byte) *http.UploadedFile {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, err := w.CreateFormFile("f", name)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(content)
	_ = w.Close()
	form, err := multipart.NewReader(&body, w.Boundary()).ReadForm(1 << 20)
	if err != nil {
		t.Fatal(err)
	}
	return http.NewUploadedFile(form.File["f"][0])
}
