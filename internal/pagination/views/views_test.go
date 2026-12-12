package views

import (
	"bytes"
	"context"
	"os"
	"testing"

	"github.com/samehelhawary/golara-framework/internal/gen/katana/compiler"
	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/view"
)

// The checked-in generated code is what golara gen views produces now.
func TestGeneratedIsCurrent(t *testing.T) {
	files, err := compiler.Generate(compiler.Options{Dir: ".", Namespace: "pagination", LineDirectives: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 9 {
		t.Fatalf("%d views", len(files))
	}
	for _, f := range files {
		have, err := os.ReadFile(f.Name)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(bytes.ReplaceAll(have, []byte("\r\n"), []byte("\n")), f.Source) {
			t.Errorf("%s is stale: run go generate", f.Name)
		}
	}
}

// Without a translator the views print their keys; the views register
// under the pagination namespace.
func TestUntranslatedAndRegistered(t *testing.T) {
	old := translator.Load()
	t.Cleanup(func() { translator.Store(old) })
	translator.Store(nil)
	w := katana.NewWriter(context.Background())
	if err := SimpleTailwind(w, Links{HasPages: true, OnFirstPage: true, HasMorePages: true, NextPageURL: "/n?a=1&b=2"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`aria-label="Pagination Navigation"`, "pagination.previous", `href="/n?a=1&amp;b=2"`} {
		if !bytes.Contains(w.Bytes(), []byte(want)) {
			t.Errorf("missing %q in %s", want, w.Bytes())
		}
	}
	w.Reset(context.Background())
	if err := SimpleBootstrap4(w, Links{HasPages: true, OnFirstPage: true}); err != nil || !bytes.Contains(w.Bytes(), []byte("pagination.previous")) {
		t.Errorf("@lang: %v %s", err, w.Bytes())
	}
	if !view.Exists("pagination::tailwind") {
		t.Error("pagination::tailwind is not registered")
	}
	UseTranslator(func(_ context.Context, key string, r map[string]any) string { return "<" + key + ">" })
	w.Reset(context.Background())
	if err := Tailwind(w, Links{HasPages: true, Elements: []Element{{Pages: []PageURL{{Page: 1, URL: "/1"}, {Page: 2, URL: "/2"}}}}, CurrentPage: 1, NextPageURL: "/2", HasMorePages: true}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<pagination.next>", `aria-label="&lt;Go to page :page&gt;"`} {
		if !bytes.Contains(w.Bytes(), []byte(want)) {
			t.Errorf("missing %q in %s", want, w.Bytes())
		}
	}
}
