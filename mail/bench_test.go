package mail

import (
	"context"
	"testing"
)

func BenchmarkRenderMarkdownMailable(b *testing.B) {
	md := testMarkdown()
	p := Prepare(OrderShipped{Name: "Taylor", URL: "https://example.com/orders/1"})
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		if _, _, err := p.RenderBodies(ctx, md); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkInlineCSS(b *testing.B) {
	html, err := renderTemplate(testMarkdown().context(context.Background(), "html"), View("mail.basic"), nil)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		InlineCSS(html, defaultTheme)
	}
}

func BenchmarkSendArray(b *testing.B) {
	m, tr := arrayMailer()
	ctx := context.Background()
	mb := New().To("a@example.com").Subject("x").HTML("<p>x</p>")
	b.ReportAllocs()
	for b.Loop() {
		if _, err := m.Send(ctx, mb); err != nil {
			b.Fatal(err)
		}
		tr.Flush()
	}
}
