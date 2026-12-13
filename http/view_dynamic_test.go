package http

import (
	"testing"

	"github.com/samehelhawary/golara-framework/katana/dynamic"
)

func TestRenderTemplate(t *testing.T) {
	tpl := dynamic.MustParse(`<h1>{{ title }}</h1>`)
	c, w := newCtx(t, req("GET", "/", nil))
	if err := RenderTemplate(c, 201, tpl, map[string]any{"title": "<Hi>"}); err != nil {
		t.Fatal(err)
	}
	if w.Code != 201 || w.Body.String() != "<h1>&lt;Hi&gt;</h1>" || w.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Errorf("got %d %q %v", w.Code, w.Body.String(), w.Header())
	}

	c, w = newCtx(t, req("GET", "/", nil))
	if err := RenderTemplate(c, 0, dynamic.MustParse(`a{{ missing }}`), nil); err == nil {
		t.Error("failing render returned nil")
	}
	if w.Body.Len() != 0 {
		t.Errorf("failing render wrote %q", w.Body.String())
	}
}
