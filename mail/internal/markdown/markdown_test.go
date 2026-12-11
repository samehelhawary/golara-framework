package markdown

import (
	"strings"
	"testing"

	"github.com/yuin/goldmark/extension"
)

// MarkdownParserTest::testItCanParseMarkdownWithCustomExtensionsViaConfig
func TestUse(t *testing.T) {
	if got := Parse("~~x~~"); strings.Contains(got, "<del>") {
		t.Fatalf("no strikethrough by default: %q", got)
	}
	Use(extension.Strikethrough)
	t.Cleanup(func() { Use() })
	if got := Parse("~~x~~"); !strings.Contains(got, "<del>x</del>") {
		t.Errorf("with the extension: %q", got)
	}
	if got := Parse(`<a href="javascript:x">raw</a> ![i](data:image/png;base64,AA) [l](vbscript:x)`); strings.Contains(got, "vbscript") || !strings.Contains(got, "data:image/png") {
		t.Errorf("unsafe links: %q", got)
	}
}
