package debugpage

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

type action struct{}

func (action) Show() error { return nil }

func showHandler() error { return nil }

// codePointer reads a function value's code pointer, as the router does.
func codePointer(t *testing.T, f any) uintptr {
	t.Helper()
	pc, err := strconv.ParseUint(strings.TrimPrefix(fmt.Sprintf("%p", f), "0x"), 16, 64)
	if err != nil {
		t.Fatal(err)
	}
	return uintptr(pc)
}

func TestFuncFrame(t *testing.T) {
	t.Parallel()
	if _, ok := FuncFrame(0); ok {
		t.Error("FuncFrame(0) should report false")
	}
	f, ok := FuncFrame(codePointer(t, showHandler))
	if !ok || !strings.HasSuffix(f.Func, "debugpage.showHandler") || filepath.Base(f.File) != "returned_test.go" || f.Line == 0 {
		t.Errorf("FuncFrame(func) = %+v", f)
	}
	f, ok = FuncFrame(codePointer(t, action{}.Show))
	if !ok || !strings.HasSuffix(f.Func, "debugpage.action.Show") {
		t.Errorf("FuncFrame(method value) = %+v", f)
	}
}

func TestReturnedSection(t *testing.T) {
	t.Parallel()
	p := &Page{
		Type: "*errors.errorString", Message: "declined", StackNote: "no stack",
		Chain:        []ChainEntry{{Depth: 1, Type: "*errors.errorString", Message: "declined", Note: "with stack"}},
		Returned:     []Frame{{Func: "example.com/app.Charge", File: "/src/app/charge.go", Line: 3, Kind: KindFramework, Handler: true}, {Func: "net/http.serve", File: "/go/src/net/http/server.go", Line: 1, Kind: KindStdlib}},
		ReturnedNote: "returned here",
	}
	var b strings.Builder
	if err := Render(&b, p); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<section id="returned"><h2>Returned to the framework at</h2><div class="note">returned here</div>`,
		`<details class="frame handler" open>`, `<span class="kind">returned the error</span>`,
		`<details class="frame">`, `*errors.errorString<span class="kind">with stack</span>`,
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("page missing %q", want)
		}
	}
	md := p.Markdown()
	for _, want := range []string{
		"- `*errors.errorString` (with stack): declined", "## Returned to the framework at",
		"1. `example.com/app.Charge` /src/app/charge.go:3 (framework) (handler)",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown missing %q in\n%s", want, md)
		}
	}
}
