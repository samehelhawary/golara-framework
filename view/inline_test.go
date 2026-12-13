package view

import (
	"context"
	"errors"
	"testing"

	"github.com/samehelhawary/golara-framework/katana/dynamic"
)

func TestRenderInline(t *testing.T) {
	ctx := WithShared(context.Background(), "site", "Golara <dev>")
	out, err := RenderInline(ctx, `{{ shared("site") }}|{{ shared("missing", "def") }}|{{ shared() ?? "none" }}|{{ greet(name) }}`,
		map[string]any{"name": "Ann"},
		dynamic.WithFuncs(map[string]any{"greet": func(s string) string { return "hi " + s }}))
	if err != nil {
		t.Fatal(err)
	}
	if want := "Golara &lt;dev&gt;|def|none|hi Ann"; out != want {
		t.Errorf("got %q, want %q", out, want)
	}
	if _, err := RenderInline(ctx, "@if(", nil); !errors.Is(err, dynamic.ErrSyntax) {
		t.Errorf("parse error = %v", err)
	}
	if _, err := RenderInline(ctx, "{{ nope }}", nil); err == nil {
		t.Error("undefined variable rendered")
	}
}
