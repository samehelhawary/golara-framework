package dynamic

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/katana/expr"
)

func render(t *testing.T, src string, data map[string]any, opts ...Option) string {
	t.Helper()
	var b bytes.Buffer
	if err := RenderString(context.Background(), &b, src, data, opts...); err != nil {
		t.Fatalf("%q: %v", src, err)
	}
	return b.String()
}

func renderErr(src string, data map[string]any, opts ...Option) error {
	var b bytes.Buffer
	err := RenderString(context.Background(), &b, src, data, opts...)
	if err == nil {
		return fmt.Errorf("no error, rendered %q", b.String())
	}
	if b.Len() != 0 {
		return fmt.Errorf("a failed render wrote %q", b.String())
	}
	return err
}

func TestRender(t *testing.T) {
	data := map[string]any{
		"name": "Ann <A>", "n": 3, "items": []any{"a", "b", "c"}, "none": []any{}, "html": katana.HTML("<b>"),
		"m": map[string]any{"x": 1, "y": 2}, "yes": true, "nothing": nil, "user": map[string]any{"Name": "Bo", "admin": false},
	}
	tests := []struct{ src, want string }{
		// echoes
		{`{{ name }}`, "Ann &lt;A&gt;"},
		{`{!! name !!}`, "Ann <A>"},
		{`{{{ name }}}`, "Ann &lt;A&gt;"},
		{`{{ html }}`, "<b>"},
		{`{{ e(name) }}`, "Ann &lt;A&gt;"},
		{`{{ nothing }}|{{ n * 1.5 }}|{{ yes }}`, "|4.5|true"},
		{`a{{-- note {{ x }} --}}b`, "ab"},
		{`@{{ name }} @{!! x !!}`, "{{ name }} {!! x !!}"},
		{`@@if @@foreach`, "@if @foreach"},
		{`joe@if.com user@else.org @unknown @`, "joe@if.com user@else.org @unknown @"},
		{"@verbatim\n{{ x }} @if(y)\n@endverbatim\n", "\n{{ x }} @if(y)\n\n"},
		{`{ x } {{ unclosed`, "{ x } {{ unclosed"},
		{`{{ "}}" }}`, "}}"},
		{`<b>{{ m["x"] }}</b>`, "<b>1</b>"},
		{`{{ user.admin }}{{ $user->Name }}{{ user.Admin }}{{ user.name }}`, "falseBofalse"},
		// conditionals
		{"@if(n > 2)\nbig\n@elseif(n > 1)\nmid\n@else\nsmall\n@endif\n", "big\n"},
		{"@if(n > 5)\nbig\n@elseif(n > 1)\nmid\n@else\nsmall\n@endif\n", "mid\n"},
		{"@if(n > 5) big @elseif(n > 4) mid @else small @endif", " small "},
		{"@if(n > 5) big @endif.", "."},
		{"@unless(yes) no @else yes @endunless", " yes "},
		{"@isset(name, n) set @endisset @isset(missing) x @else unset @endisset", " set   unset "},
		{"@isset(m.z) x @elseif(true) y @endisset", " y "},
		{"@empty(none) empty @endempty @empty(items) x @else full @endempty", " empty   full "},
		{"@IF(yes)yes @ENDIF", "yes "},
		// switch
		{"@switch(n)\n  @case(1)\n    one\n    @break\n  @case(2, 3)\n    two or three\n    @break\n  @default\n    many\n@endswitch\n", "    two or three\n    "},
		{"@switch(n) @case(1) one @break @default many @endswitch", " many "},
		{"@switch(n) @case(1) one @endswitch|", "|"},
		{"@switch(\"x\") @case(\"x\") x @break @case(\"y\") y @endswitch", " x "},
		// loops
		{"@foreach(items as item)\n{{ item }}\n@endforeach\n", "a\nb\nc\n"},
		{"@foreach($items as $i => $item){{ $i }}={{ $item }} @endforeach", "0=a 1=b 2=c "},
		{"@foreach(items as i, item){{ i }}{{ item }}@endforeach", "0a1b2c"},
		{"@foreach(m as k => v){{ k }}{{ v }}@endforeach", "x1y2"},
		{"@foreach(3 as i){{ i }}@endforeach", "012"},
		{"@foreach(nothing as i)x @endforeach.", "."},
		{"@forelse(none as i)x @empty empty @endforelse", " empty "},
		{"@forelse(items as i){{ i }}@empty empty @endforelse", "abc"},
		{"@forelse(items as i){{ i }}@endforelse", "abc"},
		{"@foreach(items as i){{ loop.index }}{{ loop.iteration }}{{ loop.remaining }}{{ loop.count }}@if(loop.first)F @endif @if(loop.last)L @endif @if(loop.even)E @endif @if(loop.odd)O @endif|@endforeach",
			"0123F    O |1213  E  |2303 L   O |"},
		{"@foreach(items as i)@foreach([1, 2] as j){{ loop.parent.index }}{{ loop.depth }}{{ $loop->Parent->Depth }}@endforeach;@endforeach", "021021;121121;221221;"},
		{"@foreach(items as i){{ loop.parent ?? \"top\" }}@endforeach", "toptoptop"},
		{"@foreach(items as i)@if(i == \"b\") @continue @endif{{ i }}@endforeach", "a c"},
		{"@foreach(items as i)@continue(i == \"b\"){{ i }}@endforeach", "ac"},
		{"@foreach(items as i)@break(i == \"b\"){{ i }}@endforeach", "a"},
		{"@foreach(items as i)@foreach(items as j)@continue(2){{ j }}@endforeach{{ i }}@endforeach", ""},
		{"@foreach(items as i)@foreach(items as j)@if(j == \"b\") @break(2) @endif{{ i }}{{ j }}@endforeach @endforeach", "aa "},
		{"@foreach(items as i)@switch(i)@case(\"b\") @continue @default {{ i }} @endswitch @endforeach", " a    c  "},
		{"@foreach(items as i)@switch(i)@case(\"b\") @break(2) @default {{ i }} @endswitch @endforeach", " a   "},
		{"@for(i := 0; i < 3; i++){{ i }}@endfor", "012"},
		{"@for($i = 10; $i > 4; $i -= 2){{ $i }} @endfor", "10 8 6 "},
		{"@for(i := 0; i < 1; i += 0.5){{ i }} @endfor", "0 0.5 "},
		{"@for(i := 3; i > 0; i--){{ i }}@break(i == 2)@endfor", "32"},
		{"@for(i := range 3){{ i }}@endfor", "012"},
		{"@for(i := range items){{ i }}@continue @endfor", "abc"},
		// helpers
		{`@json(m) @json(name) @json("a/b", 0)`, `{"x":1,"y":2} "Ann \u003CA\u003E" "a\/b"`},
		{`@js(name) @js(m)`, `'Ann \u003CA\u003E' JSON.parse('{\u0022x\u0022:1,\u0022y\u0022:2}')`},
		{`@bool(n) @bool(none)`, "true false"},
		{`<input @checked(yes) @selected(false) @disabled(n) @readonly(0) @required(1)>`, "<input checked  disabled  required>"},
		{"<p @class(['a', 'b' => yes, 'c' => !yes])>\n", "<p class=\"a b\">\n"},
		{"<p @class([])>", `<p class="">`},
		{`<p @class("x", name)>`, `<p class="x Ann &lt;A&gt;">`},
		{`<p @style(['color: red', 'top: 0' => n > 5])>`, `<p style="color: red;">`},
		// props
		{"@props(title string = \"Blog\", name string, extra []string)\n{{ title }}|{{ name }}|{{ extra ?? \"nil\" }}", "Blog|Ann &lt;A&gt;|nil"},
		{"@props(['title' => 'Hi', 'n'])\n{{ title }}{{ n }}", "Hi3"},
		{"@props(a, b string = \"x, y\")\n{{ a ?? \"-\" }}{{ b }}", "-x, y"},
		// stacks and once without layouts
		{"@push('s')A @endpush @push('s', 'B') @prepend('s')P @endprepend @prepend('s', '0') @stack('s')|@stack('none', 'def')", "    0P A B|def"},
		{"@hasStack('s') x @else none @endif", " none "},
		{"@once a @endonce @once a @endonce @once('k')b @endonce @once('k')b @endonce", " a   a  b  "},
		{"@foreach(items as i)@once{{ i }}@endonce @endforeach", "a   "},
		{"@section('x', 'inline')@yield('x')|@yield('y', name)", "inline|Ann &lt;A&gt;"},
		{"@section('a')A @show @sectionMissing('b') missing @endif", "A   missing "},
	}
	for _, tt := range tests {
		if got := render(t, tt.src, data); got != tt.want {
			t.Errorf("%q\n got %q\nwant %q", tt.src, got, tt.want)
		}
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		src       string
		is        error
		msg       string
		line, col int
	}{
		{"x\n  @if(a)\n", ErrSyntax, "@if is not closed (missing @endif)", 2, 3},
		{"@endif", ErrSyntax, "unexpected @endif", 1, 1},
		{"@foreach(a as b)@endif", ErrSyntax, "unexpected @endif (@foreach is closed by @endforeach)", 1, 17},
		{"@else", ErrSyntax, "unexpected @else outside its block", 1, 1},
		{"@if(a) @else @else @endif", ErrSyntax, "@else after @else", 1, 14},
		{"@if(a)\n@elseif\n@endif", ErrSyntax, "@elseif needs arguments", 2, 1},
		{"@if", ErrSyntax, "@if needs arguments", 1, 1},
		{"@if(a", ErrSyntax, "the arguments of @if are not closed", 1, 4},
		{"@empty", ErrSyntax, "@empty needs a value", 1, 1},
		{"{{-- x", ErrSyntax, "comment is not closed", 1, 1},
		{"{{  }}", ErrSyntax, "empty echo", 1, 1},
		{"a\n{{ 1 + }}", expr.ErrSyntax, "unexpected end", 2, 7},
		{"{{ x }}\n  {{ a b }}", expr.ErrSyntax, "unexpected name b", 2, 8},
		{"@if(yes)yes@endif", ErrSyntax, "@endif follows a word character", 1, 12},
		{"@if(a) @endif@if(b) x @endif", ErrSyntax, "unexpected @endif", 1, 23},
		{"@verbatim x", ErrSyntax, "@verbatim is not closed", 1, 1},
		{"@php echo 1; @endphp", ErrUnsupported, "@php is not supported in runtime templates: templates cannot run code", 1, 1},
		{"\n @auth x @endauth", ErrUnsupported, "@auth is not supported", 2, 2},
		{"@csrf", ErrUnsupported, "@csrf", 1, 1},
		{"@while(true) @endwhile", ErrUnsupported, "@while", 1, 1},
		{"a <x-alert/>", ErrUnsupported, "component tags", 1, 3},
		{"</x-alert>", ErrUnsupported, "component tags", 1, 1},
		{"@foreach(items)@endforeach", ErrSyntax, "Malformed @foreach statement.", 1, 1},
		{"@foreach(items as 1)@endforeach", ErrSyntax, "\"1\" is not a variable name", 1, 1},
		{"@foreach(items as 1 => v)@endforeach", ErrSyntax, "\"1\" is not a variable name", 1, 1},
		{"@foreach( as v)@endforeach", ErrSyntax, "Malformed", 1, 1},
		{"@foreach(a b as v)@endforeach", expr.ErrSyntax, "unexpected name b", 1, 12},
		{"@forelse(a as v) @empty @empty @endforelse", ErrSyntax, "a second @empty", 1, 25},
		{"@break", ErrSyntax, "@break outside a loop or @switch", 1, 1},
		{"@continue", ErrSyntax, "@continue outside a loop", 1, 1},
		{"@foreach(a as v)@break(2)@endforeach", ErrSyntax, "@break(2) needs 2 enclosing constructs, found 1", 1, 17},
		{"@switch(a) @continue @endswitch", ErrSyntax, "only @case and @default", 1, 12},
		{"@switch(a) @default @default @endswitch", ErrSyntax, "a second @default", 1, 21},
		{"@switch(a, b) @endswitch", ErrSyntax, "@switch takes one value", 1, 1},
		{"@for(i) @endfor", ErrSyntax, "@for takes", 1, 1},
		{"@for(1 := 0; i < 1; i++) @endfor", ErrSyntax, "@for takes", 1, 1},
		{"@for(i := 0; i < 1; j++) @endfor", ErrSyntax, "@for takes", 1, 1},
		{"@for(i := 0; i < 1; j += 1) @endfor", ErrSyntax, "@for takes", 1, 1},
		{"@for(i := 0; i < 1; i *= 2) @endfor", ErrSyntax, "@for takes", 1, 1},
		{"@for(0; i < 1; i++) @endfor", ErrSyntax, "@for takes", 1, 1},
		{"@for(i := range) @endfor", ErrSyntax, "@for takes", 1, 1},
		{"@for(1 := range 3) @endfor", ErrSyntax, "@for takes", 1, 1},
		{"@for(i := 0; i < ; i++) @endfor", expr.ErrSyntax, "unexpected end", 1, 17},
		{"@for(i := ; i < 1; i++) @endfor", expr.ErrSyntax, "unexpected end", 1, 10},
		{"@for(i := 0; i < 1; i += ) @endfor", expr.ErrSyntax, "unexpected end", 1, 25},
		{"@for(i := range +) @endfor", expr.ErrSyntax, "unexpected end", 1, 18},
		{"@json(a, b, c)", ErrSyntax, "@json takes a value and optional flags", 1, 1},
		{"@json()", ErrSyntax, "@json takes", 1, 1},
		{"@bool(a, b)", ErrSyntax, "@bool takes one value", 1, 1},
		{"@checked(a, b)", ErrSyntax, "@checked takes a condition", 1, 1},
		{"@class(['a' => ])", expr.ErrSyntax, "unexpected end", 1, 15},
		{"@class([1 +])", expr.ErrSyntax, "unexpected", 1, 12},
		{"@class(a b)", expr.ErrSyntax, "unexpected name b", 1, 10},
		{"@props(1)", ErrSyntax, "is not a name", 1, 8},
		{"@props(a = )", expr.ErrSyntax, "unexpected end", 1, 11},
		{"@props(['a' => ])", expr.ErrSyntax, "unexpected end", 1, 15},
		{"@props([1])", ErrSyntax, "is not a quoted name", 1, 9},
		{"@props(, a)", ErrSyntax, "@props: an empty prop", 1, 8},
		{"@if(a) @props(a) @endif", ErrSyntax, "@props must not be inside @if", 1, 8},
		{"@extends('a') @extends('b')", ErrSyntax, "a template extends one layout", 1, 15},
		{"@extends()", ErrSyntax, "@extends takes", 1, 1},
		{"@include('a', 1, 2)", ErrSyntax, "@include takes", 1, 1},
		{"@includeWhen('a')", ErrSyntax, "@includeWhen takes", 1, 1},
		{"@includeFirst()", ErrSyntax, "@includeFirst takes", 1, 1},
		{"@each('a', b)", ErrSyntax, "@each takes", 1, 1},
		{"@each('a', b, c)", ErrSyntax, "quoted variable name", 1, 15},
		{"@each('a', b +, 'c')", expr.ErrSyntax, "unexpected", 1, 15},
		{"@section()@endsection", ErrSyntax, "@section takes", 1, 1},
		{"@yield()", ErrSyntax, "@yield takes", 1, 1},
		{"@push('a', 'b', 'c')", ErrSyntax, "@push takes", 1, 1},
		{"@stack()", ErrSyntax, "@stack takes", 1, 1},
		{"@once(1, 2) @endonce", ErrSyntax, "@once takes", 1, 1},
		{"@hasSection('a', 'b') @endif", ErrSyntax, "@hasSection takes a name", 1, 1},
		{"@isset() @endisset", ErrSyntax, "@isset needs a value", 1, 1},
		{"@if(a) @elseif(b +) @endif", expr.ErrSyntax, "unexpected end", 1, 19},
		{"@if(a) @else @if(b) x @endif", ErrSyntax, "@if is not closed", 1, 1},
		{"{{ nope(1) }}", expr.ErrUnknownFunc, "unknown function nope (register it with dynamic.WithFuncs)", 1, 4},
		{"@if(a)\n  {{ x + up(y) }}\n@endif", expr.ErrUnknownFunc, "unknown function up", 2, 10},
		{"@include('a', {b: nope()})", expr.ErrUnknownFunc, "unknown function nope", 1, 19},
		{"@switch(a) @case(b, nope()) @endswitch", expr.ErrUnknownFunc, "unknown function nope", 1, 21},
		{"{{ a.method() }}", expr.ErrSyntax, "method calls are not supported", 1, 6},
		{"@break(x +)", expr.ErrSyntax, "", 0, 0},
	}
	for _, tt := range tests {
		_, err := Parse(tt.src)
		if err == nil {
			t.Errorf("%q: parsed", tt.src)
			continue
		}
		if !errors.Is(err, tt.is) {
			t.Errorf("%q: %v is not %v", tt.src, err, tt.is)
		}
		if !strings.Contains(err.Error(), tt.msg) {
			t.Errorf("%q: error %q lacks %q", tt.src, err, tt.msg)
		}
		var te *Error
		if !errors.As(err, &te) {
			t.Errorf("%q: %T is not *Error", tt.src, err)
			continue
		}
		if tt.line > 0 && (te.Line != tt.line || te.Col != tt.col || te.Template != "template") {
			t.Errorf("%q: at %s:%d:%d, want template:%d:%d (%v)", tt.src, te.Template, te.Line, te.Col, tt.line, tt.col, err)
		}
	}
}

func TestRuntimeErrors(t *testing.T) {
	data := map[string]any{"items": []any{1, 2}, "n": 1, "s": "x"}
	tests := []struct {
		src       string
		is        error
		msg       string
		line, col int
	}{
		{"a\n  {{ missing }}", expr.ErrUndefined, "undefined variable missing", 2, 6},
		{"{{ items[5] }}", expr.ErrIndex, "index 5 with length 2", 1, 9},
		{"@if(missing) @endif", expr.ErrUndefined, "missing", 1, 5},
		{"@if(n) @elseif(missing) @endif @if(false) @elseif(missing) @endif", expr.ErrUndefined, "missing", 1, 51},
		{"@unless(missing) @endunless", expr.ErrUndefined, "", 1, 9},
		{"@isset(items[nope]) @endisset", expr.ErrUndefined, "nope", 1, 14},
		{"@foreach(s as v) @endforeach", expr.ErrType, "cannot range over string", 1, 10},
		{"@foreach(missing as v) @endforeach", expr.ErrUndefined, "", 1, 10},
		{"@foreach(items as v){{ v.x }}@endforeach", expr.ErrType, "cannot read field x of int", 1, 26},
		{"@for(i := missing; i < 1; i++) @endfor", expr.ErrUndefined, "", 1, 11},
		{"@for(i := 0; missing; i++) @endfor", expr.ErrUndefined, "", 1, 14},
		{"@for(i := 0; i < 2; i += missing) @endfor", expr.ErrUndefined, "", 1, 26},
		{"@for(i := [1]; i; i++) @endfor", expr.ErrType, "@for step", 1, 1},
		{"@switch(missing) @endswitch", expr.ErrUndefined, "", 1, 9},
		{"@switch(n) @case(missing) @endswitch", expr.ErrUndefined, "", 1, 18},
		{"@foreach(items as v) @break(missing) @endforeach", expr.ErrUndefined, "", 1, 29},
		{"@json(missing)", expr.ErrUndefined, "", 1, 7},
		{"@json(n, missing)", expr.ErrUndefined, "", 1, 10},
		{"@json(n, 'x')", expr.ErrType, "JSON flags must be an integer", 1, 10},
		{"@bool(missing)", expr.ErrUndefined, "", 1, 7},
		{"@checked(missing)", expr.ErrUndefined, "", 1, 10},
		{"@class([missing])", expr.ErrUndefined, "", 1, 9},
		{"@class(['a' => missing])", expr.ErrUndefined, "", 1, 16},
		{"@class(missing)", expr.ErrUndefined, "", 1, 8},
		{"@props(a = missing)\n", expr.ErrUndefined, "", 1, 12},
		{"@section(missing) @endsection", expr.ErrUndefined, "", 1, 10},
		{"@section('a', missing)", expr.ErrUndefined, "", 1, 15},
		{"@section('a') {{ missing }} @endsection", expr.ErrUndefined, "", 1, 18},
		{"@yield(missing)", expr.ErrUndefined, "", 1, 8},
		{"@yield('a', missing)", expr.ErrUndefined, "", 1, 13},
		{"@push(missing) @endpush", expr.ErrUndefined, "", 1, 7},
		{"@push('a', missing)", expr.ErrUndefined, "", 1, 12},
		{"@push('a') {{ missing }} @endpush", expr.ErrUndefined, "", 1, 15},
		{"@stack(missing)", expr.ErrUndefined, "", 1, 8},
		{"@stack('a', missing)", expr.ErrUndefined, "", 1, 13},
		{"@once(missing) @endonce", expr.ErrUndefined, "", 1, 7},
		{"@hasSection(missing) @endif", expr.ErrUndefined, "", 1, 13},
		{"@include(missing)", expr.ErrUndefined, "", 1, 10},
		{"@include('a', 1)", expr.ErrType, "the data of an include must be a map", 1, 15},
		{"@include('a', missing)", expr.ErrUndefined, "", 1, 15},
		{"@includeWhen(missing, 'a')", expr.ErrUndefined, "", 1, 14},
		{"@includeFirst(missing)", expr.ErrUndefined, "", 1, 15},
		{"@includeFirst(n)", expr.ErrType, "takes a list of template names", 1, 15},
		{"@includeFirst({a: 1})", ErrNotFound, "none of 1", 1, 1},
		{"@includeFirst(null)", ErrNotFound, "none of", 1, 1},
		{"@includeFirst(s + 1)", ErrNotFound, "none of x1", 1, 1},
		{"@include('nope')", ErrNotFound, "no loader", 1, 1},
		{"@each(missing, items, 'v')", expr.ErrUndefined, "", 1, 7},
		{"@each('v', missing, 'v')", expr.ErrUndefined, "", 1, 12},
		{"@each('v', s, 'v')", expr.ErrType, "cannot range", 1, 1},
		{"@each('v', items, 'v')", ErrNotFound, "", 1, 1},
		{"@each('v', [], 'v', missing)", expr.ErrUndefined, "", 1, 21},
		{"@each('v', [], 'v', 'nope')", ErrNotFound, "", 1, 1},
		{"{{ fail() }}", nil, "fail: boom", 1, 4},
		{"{{ renderer }}", nil, "render failed", 1, 4},
	}
	opts := WithFuncs(map[string]any{"fail": func() (any, error) { return nil, errors.New("boom") }})
	data["renderer"] = katana.RendererFunc(func(*katana.Writer) error { return errors.New("render failed") })
	for _, tt := range tests {
		err := renderErr(tt.src, data, opts)
		if tt.is != nil && !errors.Is(err, tt.is) {
			t.Errorf("%q: %v is not %v", tt.src, err, tt.is)
		}
		if !strings.Contains(err.Error(), tt.msg) {
			t.Errorf("%q: error %q lacks %q", tt.src, err, tt.msg)
		}
		var te *Error
		if !errors.As(err, &te) {
			t.Errorf("%q: %T is not *Error: %v", tt.src, err, err)
			continue
		}
		if te.Line != tt.line || te.Col != tt.col {
			t.Errorf("%q: at %d:%d, want %d:%d (%v)", tt.src, te.Line, te.Col, tt.line, tt.col, err)
		}
	}
}

func TestIncludesAndLayouts(t *testing.T) {
	templates := map[string]string{
		"layouts/app": "@props(title string = \"Site\")\n<title>@yield('title', title)</title>\n@stack('head')\n" +
			"@section('nav')\n<nav>main</nav>\n@show\n<main>@yield('content')</main>\n@hasSection('side')<aside>@yield('side')</aside>@endif",
		"page": "@extends('layouts.app', {title: 'Page'})\n@section('title')Page | {{ who }}@endsection\n" +
			"@section('nav')\n@parent\n<a>more</a>\n@endsection\n@push('head')<script></script>@endpush\n" +
			"@section('content')@include('partials.hello', {greeting: 'Hi'})@endsection",
		"partials/hello": "{{ greeting }} {{ who }}{{ isset(loop) ? loop.iteration : '' }}",
		"isolated":       "{{ greeting ?? 'none' }} {{ who ?? 'nobody' }}",
		"item":           "[{{ key }}:{{ item }}]",
		"empty":          "(empty)",
		"self":           "@include('self')",
		"broken":         "@if(",
		"undefined":      "{{ nope }}",
		"sections":       "@section('a')1 @endsection @section('a')2 @append @section('b')x @endsection @section('b')y @overwrite @section('c')c @stop @yield('a')|@yield('b')|@yield('c')",
	}
	opts := []Option{WithTemplates(templates), WithName("root")}
	data := map[string]any{"who": "Ann", "list": []any{"a", "b"}}
	tests := []struct{ src, want string }{
		{"@include('partials.hello', {greeting: 'Hello'})", "Hello Ann"},
		{"@include('partials/hello', {greeting: 'Hello', who: 'Bo'})", "Hello Bo"},
		{"@foreach(list as x)@include('partials.hello', {greeting: x})|@endforeach", "a Ann1|b Ann2|"},
		{"@includeIsolated('isolated', {greeting: 'G'})", "G nobody"},
		{"@includeIf('missing')@includeIf('isolated')", "none Ann"},
		{"@includeWhen(true, 'isolated') @includeWhen(false, 'isolated') @includeUnless(false, 'empty')", "none Ann  (empty)"},
		{"@includeFirst(['missing', 'empty', 'isolated'])@includeFirst('empty')", "(empty)(empty)"},
		{"@each('item', list, 'item')", "[0:a][1:b]"},
		{"@each('item', {x: 1}, 'item')", "[x:1]"},
		{"@each('item', [], 'item', 'empty')", "(empty)"},
		{"@each('item', [], 'item', 'raw|<p>none</p>')", "<p>none</p>"},
		{"@each('item', [], 'item')", ""},
		{"@include('page')", "<title>Page | Ann</title>\n<script></script><nav>main</nav>\n<a>more</a>\n<main>Hi Ann</main>\n"},
		{"@extends('layouts.app')\n@section('side')S @endsection", "<title>Site</title>\n<nav>main</nav>\n<main></main>\n<aside>S </aside>"},
		{"@include('sections')", "     1 2 |y |c "},
	}
	for _, tt := range tests {
		if got := render(t, tt.src, data, opts...); got != tt.want {
			t.Errorf("%q\n got %q\nwant %q", tt.src, got, tt.want)
		}
	}

	errs := []struct {
		src, msg string
		is       error
	}{
		{"@include('missing')", "katana/dynamic: template not found: missing (known: ", ErrNotFound},
		{"@includeFirst(['x', 'y'])", "none of x, y", ErrNotFound},
		{"@include('self')", "self:1:1: includes and layouts nest more than 16 levels", ErrIncludeDepth},
		{"@include('broken')", "broken:1:4: the arguments of @if are not closed", ErrSyntax},
		{"@include('undefined')", "undefined:1:4: undefined variable nope", expr.ErrUndefined},
		{"@extends('missing')", "root:1:1:", ErrNotFound},
	}
	for _, e := range errs {
		err := renderErr(e.src, data, opts...)
		if !errors.Is(err, e.is) || !strings.Contains(err.Error(), e.msg) {
			t.Errorf("%q: %v, want %q (%v)", e.src, err, e.msg, e.is)
		}
	}

	// A loader error that is not "not found" is not swallowed by @includeIf.
	loaderErr := errors.New("db down")
	err := renderErr("@includeIf('x')", nil, WithLoader(func(context.Context, string) (string, error) { return "", loaderErr }))
	if !errors.Is(err, loaderErr) {
		t.Errorf("loader error = %v", err)
	}
	err = renderErr("@includeFirst(['x'])", nil, WithLoader(func(context.Context, string) (string, error) { return "", loaderErr }))
	if !errors.Is(err, loaderErr) {
		t.Errorf("includeFirst loader error = %v", err)
	}
}

// The templates a loader returns are parsed once per Template.
func TestLoaderCache(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	tpl, err := Parse("@include('p')@include('p')", WithLoader(func(_ context.Context, name string) (string, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		return "x", nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if out, err := tpl.ExecuteString(context.Background(), nil); err != nil || out != "xx" {
			t.Fatalf("got %q, %v", out, err)
		}
	}
	if calls != 1 {
		t.Errorf("loader called %d times", calls)
	}
}

func TestLimits(t *testing.T) {
	data := map[string]any{"big": strings.Repeat("x", 100), "items": []any{1, 2, 3, 4, 5}}
	tests := []struct {
		src  string
		opts []Option
		is   error
	}{
		{"{{ big }}", []Option{WithMaxOutput(50)}, ErrOutputLimit},
		{strings.Repeat("y", 60), []Option{WithMaxOutput(50)}, ErrOutputLimit},
		{"@json(big)", []Option{WithMaxOutput(50)}, ErrOutputLimit},
		{"@section('a'){{ big }}@endsection@yield('a')", []Option{WithMaxOutput(50)}, ErrOutputLimit},
		{"@push('a'){{ big }}@endpush@stack('a')", []Option{WithMaxOutput(50)}, ErrOutputLimit},
		{"@foreach(items as i)@foreach(items as j)x @endforeach @endforeach", []Option{WithMaxIterations(20)}, ErrIterationLimit},
		{"@for(i := 0; true; i++)x @endfor", []Option{WithMaxIterations(1000)}, ErrIterationLimit},
		{"@each('v', items, 'v')", []Option{WithMaxIterations(2), WithTemplates(map[string]string{"v": "x"})}, ErrIterationLimit},
		{"@include('a')", []Option{WithMaxIncludeDepth(2), WithTemplates(map[string]string{"a": "@include('b')", "b": "@include('c')", "c": "c"})}, ErrIncludeDepth},
		{strings.Repeat("z", 101), []Option{WithMaxSize(100)}, ErrTooLarge},
		{"@include('big')", []Option{WithMaxSize(100), WithTemplates(map[string]string{"big": strings.Repeat("z", 101)})}, ErrTooLarge},
	}
	for _, tt := range tests {
		err := renderErr(tt.src, data, tt.opts...)
		if !errors.Is(err, tt.is) {
			t.Errorf("%.40q: %v, want %v", tt.src, err, tt.is)
		}
	}
	// Within the limits, and the defaults restored by 0.
	out := render(t, "@include('a')", nil, WithMaxIncludeDepth(3), WithTemplates(map[string]string{"a": "@include('b')", "b": "@include('c')", "c": "c"}))
	if out != "c" {
		t.Errorf("depth 3 = %q", out)
	}
	cfg := newConfig([]Option{WithMaxOutput(0), WithMaxIterations(-1), WithMaxIncludeDepth(0), WithMaxSize(0), nil})
	if cfg.maxOutput != DefaultMaxOutput || cfg.maxIterations != DefaultMaxIterations || cfg.maxDepth != DefaultMaxIncludeDepth || cfg.maxSize != DefaultMaxSize {
		t.Errorf("defaults = %+v", cfg)
	}

	// A cancelled context stops a long loop.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	tpl := MustParse("@for(i := 0; i < 1000; i++)x @endfor")
	if err := tpl.Execute(ctx, &bytes.Buffer{}, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled = %v", err)
	}
}

// Output limits count from what the writer held before.
func TestRenderIntoWriter(t *testing.T) {
	w := katana.NewWriter(context.Background())
	w.Raw(strings.Repeat("p", 100))
	tpl := MustParse("{{ x }}", WithMaxOutput(20))
	if err := tpl.Render(w, map[string]any{"x": "<12345>"}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(w.String(), "&lt;12345&gt;") {
		t.Errorf("got %q", w.String())
	}
	w.Fail(errors.New("earlier"))
	if err := tpl.Render(w, map[string]any{"x": 1}); err == nil {
		t.Error("the writer's error is not returned")
	}
}

func TestFuncs(t *testing.T) {
	type key struct{}
	ctx := context.WithValue(context.Background(), key{}, "from ctx")
	tpl, err := Parse(`{{ greet(name) }}|{{ upper(name) }}|{{ fromCtx() }}|{{ sum(1, 2, 3) }}`,
		WithFuncs(map[string]any{
			"greet": func(s string) string { return "Hello " + s },
			"upper": func(s string) string { return "custom" },
		}),
		WithFuncs(map[string]any{
			"fromCtx": func(ctx context.Context, _ ...any) (any, error) { return ctx.Value(key{}), nil },
			"sum": func(args ...any) any {
				total := 0
				for _, a := range args {
					n, _ := expr.ToInt(a)
					total += n
				}
				return total
			},
		}))
	if err != nil {
		t.Fatal(err)
	}
	out, err := tpl.ExecuteString(ctx, map[string]any{"name": "<Ann>"})
	if err != nil {
		t.Fatal(err)
	}
	if want := "Hello &lt;Ann&gt;|custom|from ctx|6"; out != want {
		t.Errorf("got %q, want %q", out, want)
	}
	if _, err := Parse("x", WithFuncs(map[string]any{"bad": func(int) int { return 0 }})); !errors.Is(err, expr.ErrFuncShape) {
		t.Errorf("bad func = %v", err)
	}
}

func TestAPI(t *testing.T) {
	tpl := MustParse("\uFEFFhi", WithName("greeting"))
	if tpl.Name() != "greeting" {
		t.Errorf("Name = %q", tpl.Name())
	}
	if out, _ := tpl.ExecuteString(context.Background(), nil); out != "hi" {
		t.Errorf("BOM kept: %q", out)
	}
	defer func() {
		if recover() == nil {
			t.Error("MustParse did not panic")
		}
	}()
	MustParse("@if(")
}

func TestExecuteWriteError(t *testing.T) {
	err := MustParse("x").Execute(context.Background(), failWriter{}, nil)
	if err == nil || err.Error() != "write failed" {
		t.Errorf("err = %v", err)
	}
	if _, err := MustParse("{{ x }}").ExecuteString(context.Background(), nil); err == nil {
		t.Error("ExecuteString error")
	}
	if err := RenderString(context.Background(), &bytes.Buffer{}, "@if(", nil); err == nil {
		t.Error("RenderString parse error")
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

// Parallel executions of one Template share nothing mutable.
func TestConcurrentExecute(t *testing.T) {
	tpl, err := Parse(benchTemplate, WithTemplates(map[string]string{"row": "<td>{{ item.name }}</td>"}))
	if err != nil {
		t.Fatal(err)
	}
	want, err := tpl.ExecuteString(context.Background(), benchData(1))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 32)
	for g := range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				got, err := tpl.ExecuteString(context.Background(), benchData(1))
				if err != nil {
					errs <- err
					return
				}
				if got != want {
					errs <- fmt.Errorf("goroutine %d: output differs", g)
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

func TestErrorFormat(t *testing.T) {
	e := &Error{Template: "t", Line: 2, Col: 3, Msg: "bad", Err: ErrSyntax}
	if e.Error() != "t:2:3: bad" || !errors.Is(e, ErrSyntax) {
		t.Errorf("Error = %q", e)
	}
	li := newLineIndex("x", "ab\ncd")
	if err := li.exprError(4, errors.New("plain")); !strings.Contains(err.Error(), "x:2:2: plain") {
		t.Errorf("exprError = %v", err)
	}
	if err := li.exprError(0, e); !errors.Is(err, e) {
		t.Errorf("exprError rewrapped %v", err)
	}
}

func TestScanHelpers(t *testing.T) {
	if findClose(`"x`, 0, "}}") != -1 || matchParen(`("x`, 0) != -1 || matchParen("(a", 0) != -1 {
		t.Error("unclosed literals")
	}
	if skipLiteral("`a\nb`", 0) != 5 || skipLiteral(`"a\"b"`, 0) != 6 {
		t.Error("skipLiteral")
	}
	if directiveName("a::b(", 0) != "a::b" || directiveName("a::", 0) != "a" {
		t.Error("directiveName")
	}
	if findDirective("x@endverbatim @endverbatimx @endverbatim", 0, "endverbatim") != 28 {
		t.Error("findDirective")
	}
	if topIndex(`"=" == x`, "=", '=') != -1 || topIndex("a <= b = c", "=", '=') != 7 || topIndex("(a = b)", "=", 0) != -1 {
		t.Error("topIndex")
	}
	if from, _ := lastTopAs(`"a as b"`); from != -1 {
		t.Error("lastTopAs in a literal")
	}
	if from, to := lastTopAs(`(x as y) as z`); from != 8 || to != 12 {
		t.Errorf("lastTopAs = %d %d", from, to)
	}
	if _, ok := varName("$"); ok {
		t.Error("varName($)")
	}
	if _, ok := varName("a-b"); ok {
		t.Error("varName(a-b)")
	}
	if parts := splitTop(`a, "b,c", [d, e]`, ','); len(parts) != 3 || parts[1].src != `"b,c"` || parts[2].off != 10 {
		t.Errorf("splitTop = %+v", parts)
	}
}

const benchTemplate = `@props(title string = "Products")
<h1>{{ title }}</h1>
<table>
@foreach(items as item)
  <tr class="{{ loop.even ? 'even' : 'odd' }}">@include('row')<td>{{ number_format(item.price, 2) }}</td>@if(item.stock > 0)<td>in stock</td>@else<td>sold out</td>@endif</tr>
@endforeach
</table>
`

func benchData(n int) map[string]any {
	items := make([]any, 0, 20*n)
	for i := range 20 * n {
		items = append(items, map[string]any{"name": fmt.Sprintf("Item <%d>", i), "price": float64(i) * 1.25, "stock": i % 3})
	}
	return map[string]any{"items": items}
}

func BenchmarkExecute(b *testing.B) {
	tpl, err := Parse(benchTemplate, WithTemplates(map[string]string{"row": "<td>{{ item.name }}</td>"}))
	if err != nil {
		b.Fatal(err)
	}
	data := benchData(1)
	ctx := context.Background()
	var buf bytes.Buffer
	b.ReportAllocs()
	for b.Loop() {
		buf.Reset()
		if err := tpl.Execute(ctx, &buf, data); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkExecuteSimple(b *testing.B) {
	tpl := MustParse(`Hello {{ user.name }}, you have {{ count(items) }} new messages.`)
	data := map[string]any{"user": map[string]any{"name": "Ann"}, "items": []any{1, 2, 3}}
	ctx := context.Background()
	var buf bytes.Buffer
	b.ReportAllocs()
	for b.Loop() {
		buf.Reset()
		if err := tpl.Execute(ctx, &buf, data); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkParse(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Parse(benchTemplate); err != nil {
			b.Fatal(err)
		}
	}
}
