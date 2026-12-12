package views

import (
	"context"
	"io/fs"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/translation"
)

func TestHelpers(t *testing.T) {
	w := katana.NewWriter(context.Background())
	if appName(w) != "Golara" || appURL(w) != "" || locale(w) != "en" || year(w) != time.Now().Year() {
		t.Error("defaults")
	}
	ctx := WithApp(context.Background(), App{Name: "Shop", URL: "https://shop.test", Locale: "pt_BR", Now: func() time.Time { return time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC) }})
	w = katana.NewWriter(ctx)
	if appName(w) != "Shop" || appURL(w) != "https://shop.test" || locale(w) != "pt-BR" || year(w) != 2030 {
		t.Error("app")
	}
	w = katana.NewWriter(translation.WithLocale(ctx, "fr"))
	if locale(w) != "fr" {
		t.Error("render locale")
	}
	if got := StripTags(`<p>a <b class="x">b</b><!-- c --></p> 1 < 2`); got != "a b 1 < 2" {
		t.Errorf("StripTags = %q", got)
	}
	slot := katana.NewSlot("**x**", katana.Attributes{})
	if got := strings.TrimSpace(string(markdownOf(slot))); got != "<p><strong>x</strong></p>" {
		t.Errorf("markdownOf = %q", got)
	}
	if stripTags(katana.NewSlot("<i>y</i>", katana.Attributes{})) != "y" {
		t.Error("stripTags")
	}
}

func TestSources(t *testing.T) {
	for _, kind := range []string{"html", "text"} {
		entries, err := fs.ReadDir(Sources, "components/"+kind)
		if err != nil || len(entries) != 8 {
			t.Errorf("%s: %d %v", kind, len(entries), err)
		}
	}
}
