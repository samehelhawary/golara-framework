// Package markdown converts mail Markdown to HTML the way the source
// framework's Illuminate\Mail\Markdown::parse does: CommonMark with the
// table extension, raw HTML passed through (mail components render HTML
// tables inside the Markdown) and unsafe link destinations (javascript:,
// vbscript:, file:, data: other than images) removed.
package markdown

import (
	"bytes"
	"sync/atomic"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var current atomic.Pointer[goldmark.Markdown]

// Use sets the goldmark extensions added to the converter (the source
// framework's mail.markdown.extensions); the table extension is always
// on.
func Use(extensions ...goldmark.Extender) {
	md := newConverter(extensions)
	current.Store(&md)
}

func newConverter(extensions []goldmark.Extender) goldmark.Markdown {
	return goldmark.New(
		goldmark.WithExtensions(append([]goldmark.Extender{extension.Table}, extensions...)...),
		goldmark.WithParserOptions(parser.WithASTTransformers(util.Prioritized(safeLinks{}, 100))),
		goldmark.WithRendererOptions(html.WithUnsafe(), html.WithXHTML()),
	)
}

func converter() goldmark.Markdown {
	if md := current.Load(); md != nil {
		return *md
	}
	md := newConverter(nil)
	current.CompareAndSwap(nil, &md)
	return *current.Load()
}

// Parse converts Markdown to HTML.
func Parse(src string) string {
	var buf bytes.Buffer
	if err := converter().Convert([]byte(src), &buf); err != nil {
		// goldmark only fails when the writer does; a bytes.Buffer
		// does not.
		return src
	}
	return buf.String()
}

// safeLinks empties unsafe link and image destinations, as CommonMark's
// allow_unsafe_links = false does (html.WithUnsafe, needed for raw HTML,
// would otherwise keep them).
type safeLinks struct{}

func (safeLinks) Transform(doc *ast.Document, _ text.Reader, _ parser.Context) {
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch l := n.(type) {
		case *ast.Link:
			if html.IsDangerousURL(bytes.ToLower(l.Destination)) {
				l.Destination = nil
			}
		case *ast.Image:
			if html.IsDangerousURL(bytes.ToLower(l.Destination)) {
				l.Destination = nil
			}
		}
		return ast.WalkContinue, nil
	})
}
