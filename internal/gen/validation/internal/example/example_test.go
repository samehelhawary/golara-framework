package example

import (
	"bytes"
	stdErrors "errors"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/http"
	gen "github.com/samehelhawary/golara-framework/internal/gen/validation"
	"github.com/samehelhawary/golara-framework/internal/httpkit"
	"github.com/samehelhawary/golara-framework/validation"
)

var httpKit = httpkit.Load[*http.Ctx, http.RouteInfo, http.Session]()

func ctx(t *testing.T, body string) *http.Ctx {
	t.Helper()
	r := httptest.NewRequest("POST", "/", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	c := httpKit.Acquire(httptest.NewRecorder(), r)
	t.Cleanup(func() { httpKit.Release(c) })
	return c
}

func TestGeneratedIsCurrent(t *testing.T) {
	src, _, err := gen.Render(".", gen.DefaultOutput)
	if err != nil {
		t.Fatal(err)
	}
	have, err := os.ReadFile(gen.DefaultOutput)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytes.ReplaceAll(have, []byte("\r\n"), []byte("\n")), src) {
		t.Error("zz_generated_rules.go is stale: run go generate")
	}
}

func TestGeneratedValidates(t *testing.T) {
	c := ctx(t, `{"email":"a@b.co","tags":["x"],"shipping":{"city":"Cairo","zip":"12345"},
		"lines":[{"sku":"A","qty":"2","ptr":{"note":"n"},"all":[{"note":"m"}]}],
		"billing":{"city":"Giza","zip":"54321"},"extra":{"k":"v"},"unknown":1}`)
	o, err := validation.Validated[StoreOrder](c)
	if err != nil {
		t.Fatal(err)
	}
	if o.Email != "a@b.co" || o.Tags[0] != "x" || o.Shipping.Zip != "12345" || o.Lines[0].Qty != 2 ||
		o.Lines[0].Ptr == nil || o.Lines[0].Ptr.Note != "n" || o.Lines[0].All[0].Note != "m" ||
		o.Billing == nil || o.Billing.City != "Giza" || o.Extra["k"] != "v" {
		t.Errorf("o = %+v", o)
	}

	c = ctx(t, `{"email":"bad","tags":["toolong"],"shipping":{"zip":"1"},"lines":[{"qty":0}]}`)
	_, err = validation.Validated[StoreOrder](c)
	var verr *validation.Error
	if !stdErrors.As(err, &verr) {
		t.Fatalf("err = %v", err)
	}
	var attrs []string
	for _, f := range verr.Result.Failures() {
		attrs = append(attrs, f.Attribute)
	}
	// billing.* are required although billing is optional: nested rules
	// apply as written, as in the source framework.
	want := "email,shipping.city,shipping.zip,billing.city,billing.zip,tags.0,lines.0.sku,lines.0.qty"
	if got := strings.Join(attrs, ","); got != want {
		t.Errorf("failed attributes = %s, want %s", got, want)
	}
}

func TestGeneratedDecodeErrors(t *testing.T) {
	var o StoreOrder
	if err := o.DecodeValidated(map[string]any{"lines": []any{map[string]any{"qty": "x"}}}); err == nil {
		t.Error("bad nested value accepted")
	}
	if err := o.DecodeValidated(map[string]any{"shipping": map[string]any{"zip": []any{}}}); err == nil {
		t.Error("bad nested struct accepted")
	}
	if err := o.DecodeValidated(map[string]any{"email": []any{}}); err == nil {
		t.Error("list into string accepted")
	}
	if err := o.DecodeValidated(map[string]any{"lines": []any{"not an object"}}); err != nil || len(o.Lines) != 1 {
		t.Errorf("non-object items are skipped: %v", err)
	}
}
