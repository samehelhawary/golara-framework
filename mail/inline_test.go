package mail

import (
	"strings"
	"testing"
)

// The cases follow tijsverkoyen/css-to-inline-styles' CssToInlineStyles
// tests: specificity order, !important, inline styles winning, and the
// default theme's selectors.
func TestInlineCSS(t *testing.T) {
	for _, c := range []struct{ name, html, css, want string }{
		{"element", `<p>x</p>`, `p { color: red; }`, `<p style="color: red;">x</p>`},
		{"class beats element", `<p class="a">x</p>`, `.a { color: blue; } p { color: red; }`, `<p class="a" style="color: blue;">x</p>`},
		{"id beats class", `<p id="i" class="a">x</p>`, `#i { color: green; } .a { color: blue; }`, `<p id="i" class="a" style="color: green;">x</p>`},
		{"later wins at equal specificity", `<p>x</p>`, `p { color: red; } p { color: blue; }`, `<p style="color: blue;">x</p>`},
		{"important", `<p class="a">x</p>`, `p { color: red !important; } .a { color: blue; }`, `<p class="a" style="color: red !important;">x</p>`},
		{"inline wins", `<p style="color: black">x</p>`, `p { color: red; margin: 0; }`, `<p style="margin: 0; color: black;">x</p>`},
		{"descendant", `<div class="d"><span>x</span></div><span>y</span>`, `.d span { color: red; }`, `<div class="d"><span style="color: red;">x</span></div><span>y</span>`},
		{"child", `<div><p><b>x</b></p><b>y</b></div>`, `div > b { color: red; }`, `<div><p><b>x</b></p><b style="color: red;">y</b></div>`},
		{"adjacent and sibling", `<div><h1></h1><p>a</p><p>b</p></div>`, `h1 + p { margin: 0; } h1 ~ p { color: red; }`, `<div><h1></h1><p style="margin: 0; color: red;">a</p><p style="color: red;">b</p></div>`},
		{"not", `<body><br><p>x</p></body>`, `body *:not(br):not(code) { box-sizing: border-box; }`, `<body><br><p style="box-sizing: border-box;">x</p></body>`},
		{"last-of-type", `<td class="panel-item"><p>a</p><p>b</p></td>`, `.panel-item p:last-of-type { margin: 0; }`, `<td class="panel-item"><p>a</p><p style="margin: 0;">b</p></td>`},
		{"first-child and last-child", `<ul><li>a</li><li>b</li></ul>`, `li:first-child { color: red; } li:last-child { color: blue; }`, `<ul><li style="color: red;">a</li><li style="color: blue;">b</li></ul>`},
		{"only-child and first-of-type", `<div><i>a</i></div>`, `i:only-child { color: red; } i:first-of-type { margin: 0; }`, `<div><i style="color: red; margin: 0;">a</i></div>`},
		{"attributes", `<a href="https://x" target="_blank" lang="en-US" class="b c">x</a>`, `a[target] { a: 1; } a[href^="https"] { b: 2; } a[href$=x] { c: 3; } a[href*="//"] { d: 4; } a[class~=c] { e: 5; } a[lang|=en] { f: 6; } a[target="_self"] { g: 7; }`, `<a href="https://x" target="_blank" lang="en-US" class="b c" style="a: 1; b: 2; c: 3; d: 4; e: 5; f: 6;">x</a>`},
		{"group and media skipped", `<p>x</p><b>y</b>`, `@media (max-width: 1px) { p { color: red; } } p, b { margin: 0; }`, `<p style="margin: 0;">x</p><b style="margin: 0;">y</b>`},
		{"style element and comments", `<style>/* c */ p { color: red; }</style><p>x</p>`, ``, `<style>/* c */ p { color: red; }</style><p style="color: red;">x</p>`},
		{"self-closing and quotes", `<img src="a.png"/><p>x</p>`, `img { border: 0; font-family: "A B"; }`, `<img src="a.png" style="border: 0; font-family: 'A B';"/><p>x</p>`},
		{"unsupported selectors skipped", `<p>x</p>`, `p::before { a: 1; } p:hover { b: 2; } p { c: 3; }`, `<p style="c: 3;">x</p>`},
		{"unquoted and bare style", `<p style=color:red>x</p><i style>y</i>`, `p { margin: 0; } i { a: 1; }`, `<p style="margin: 0; color: red;">x</p><i style="a: 1;">y</i>`},
		{"comments and doctype", `<!DOCTYPE html><!-- <p> --><p>x</p>`, `p { a: 1; }`, `<!DOCTYPE html><!-- <p> --><p style="a: 1;">x</p>`},
		{"no rules", `<p>x</p>`, `/* nothing */`, `<p>x</p>`},
		{"escaping", `<p>x</p>`, `p { content: '&'; }`, `<p style="content: '&amp;';">x</p>`},
	} {
		if got := InlineCSS(c.html, c.css); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}

func TestInlineCSSMalformed(t *testing.T) {
	for _, html := range []string{`<p`, `<p class="x`, `</p`, `<!-- x`, `<!x`, `a < b`, `<p>x</div></p>`, `<style>p{}`} {
		_ = InlineCSS(html, "p { a: 1; } { b: 2 } p {")
	}
	if got := InlineCSS(`<p>x</p>`, `p { a: 1; `); !strings.Contains(got, "a: 1;") {
		t.Errorf("unclosed rule = %q", got)
	}
	for _, sel := range []string{"", ".", "#", "[x", "a:not(b", "a:not", "a:not(b c)", "a b ! c", "a[]"} {
		if _, ok := parseSelector(sel); ok {
			t.Errorf("parseSelector(%q) ok", sel)
		}
	}
}
