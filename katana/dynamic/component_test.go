package dynamic

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/katana/expr"
)

// componentTemplates are the component templates of the tests.
var componentTemplates = map[string]string{
	"components.alert": `@props(['type' => 'info', 'message'])
<div {{ $attributes->merge(['class' => 'alert alert-' + type, 'role' => 'alert']) }}>{{ message }}@if(!$slot->isEmpty()) {{ $slot }}@endif</div>`,
	"components.icon":             `<i {{ attributes.merge({class: "icon"}) }}></i>`,
	"components.forms.input":      `@props(name string, value string = "", size int = 20)<input name="{{ name }}" value="{{ value }}" size="{{ size }}" {{ attributes }}>`,
	"components.button.index":     `<button {{ attributes.Merge("type", "button") }}>{{ slot }}</button>`,
	"components.nav.nav":          `<nav>{{ slot }}</nav>`,
	"components.card":             `@props(title katana.Slot, footer katana.HTML)<section>@if(title.isNotEmpty())<h2 {{ title.attributes }}>{{ title }}</h2>@endif{{ slot }}@if(!empty(footer))<footer>{{ footer }}</footer>@endif{{ slots["aside"] }}{{ extra ?? "" }}</section>`,
	"components.panel":            `<div>@isset(header){{ header }}|@endisset{{ slot }}</div>`,
	"components.list":             `@props(color = "gray")<ul class="{{ color }}">{{ slot }}</ul>`,
	"components.list.item":        `@aware(color string = "black")<li class="{{ color }}">{{ slot }}</li>`,
	"components.flag":             `@props(on bool, n int, ratio float64, label katana.HTML)[{{ on ? "on" : "off" }} {{ n + 1 }} {{ ratio }} {{ label }}]`,
	"components.loop":             `<x-loop />`,
	"components.big":              `{{ slot }}{{ slot }}{{ slot }}`,
	"components.bag":              `{{ attributes.only("a", "b") }}|{{ attributes.except(["a"]) }}|{{ attributes.get("a") }}|{{ attributes["b"] }}|{{ attributes.has("a") }}|@foreach(attributes as k => v){{ k }}={{ v }};@endforeach`,
	"components.css":              `<p {{ attributes.class({"p-4": true, "hidden": false}).style(["color: red"]) }}></p>`,
	"components.prepend":          `<a {{ attributes.merge({"data-action": attributes.prepends("toggle")}) }}></a>`,
	"mail::components.button":     `<b>{{ slot }}</b>`,
	"layouts.page":                `<x-alert type="x">from a layout</x-alert>`,
	"partials.inside":             `<em>{{ who }}</em>`,
	"components.legacy":           `@props(title string = "T")<h1>{{ title }}</h1>{{ slot }}|{{ subtitle ?? "" }}`,
	"components.strict":           `@props(count int)n={{ count }}`,
	"components.withinclude":      `<div>@include("partials.inside", {who: "inner"})</div>`,
	"components.forward":          `<x-icon {{ attributes.merge({id: "f"}) }} />`,
	"components.forwardattr":      `<x-forms.input :attributes="attributes" />`,
	"components.dashed.thing-one": `dashed {{ slot }}`,
}

func TestComponents(t *testing.T) {
	opts := []Option{WithTemplates(componentTemplates)}
	data := map[string]any{"msg": "Hi <b>", "n": 2, "on": true, "who": "Ann", "items": []any{"a", "b"}, "hide": false,
		"name": "icon", "bag": katana.AttributesOf("id", "x", "class", "c"), "slotName": "aside"}
	tests := []struct{ name, src, want string }{
		{"anonymous", `<x-alert type="error" :message="msg" class="mb-4">Body {{ who }}</x-alert>`,
			`<div class="alert alert-error mb-4" role="alert">Hi &lt;b&gt; Body Ann</div>`},
		{"default prop", `<x-alert message="m" />`, `<div class="alert alert-info" role="alert">m</div>`},
		{"self-closing and flag", `<x-icon name="x" disabled />`, `<i class="icon" name="x" disabled="disabled"></i>`},
		{"newline after a tag", "<x-icon />\nnext", `<i class="icon"></i>next`},
		{"dotted name", `<x-forms.input name="email" :value="who" class="w" />`, `<input name="email" value="Ann" size="20" class="w">`},
		{"colon name", `<x-forms:input name="a" />`, `<input name="a" value="" size="20" >`},
		{"kebab prop", `<x-forms.input name="a" size="5" />`, `<input name="a" value="" size="5" >`},
		{"index template", `<x-button>Go</x-button>`, `<button type="button">Go</button>`},
		{"last segment template", `<x-nav>x</x-nav>`, `<nav>x</nav>`},
		{"kebab tag name", `<x-dashed.thing-one>a</x-dashed.thing-one>`, `dashed a`},
		{"bound attribute", `<x-icon :data-n="n * 2" :title="msg" />`, `<i class="icon" data-n="4" title="Hi &lt;b&gt;"></i>`},
		{"short bound attribute", `<x-icon :$n />`, `<i class="icon" n="2"></i>`},
		{"escaped binding", `<x-icon ::class="open ? 'a' : 'b'" />`, `<i class="icon" :class="open ? 'a' : 'b'"></i>`},
		{"static value with echoes", `<x-icon title="Hi {{ msg }} {!! msg !!} @{{ x }}" />`, `<i class="icon" title="Hi Hi &lt;b&gt; Hi <b> {{ x }}"></i>`},
		{"unquoted value", `<x-icon title=plain />`, `<i class="icon" title="plain"></i>`},
		{"class merge", `<x-icon class="big" />`, `<i class="icon big"></i>`},
		{"class directive", `<x-icon @class(["a", "b" => on, "c" => !on]) @style(["color: red"]) />`, `<i class="icon a b" style="color: red;"></i>`},
		{"named slots", `<x-card><x-slot:title class="t">T</x-slot> body <x-slot name="footer">F</x-slot><x-slot:aside>A</x-slot></x-card>`,
			`<section><h2 class="t">T</h2>body<footer>F</footer>A</section>`},
		{"empty named slot", `<x-card>b</x-card>`, `<section>b</section>`},
		{"slot as variable", `<x-panel><x-slot:header>H</x-slot>b</x-panel>`, `<div>H|b</div>`},
		{"bound slot name", `<x-card><x-slot :name="slotName">S</x-slot></x-card>`, `<section>S</section>`},
		{"default slot tag", `<x-panel>ignored<x-slot>D</x-slot></x-panel>`, `<div>D</div>`},
		{"kebab slot name", `<x-panel><x-slot:my-header>M</x-slot>{{ "x" }}</x-panel>`, `<div>x</div>`},
		{"aware", `<x-list color="red"><x-list.item>a</x-list.item></x-list><x-list.item>b</x-list.item>`,
			`<ul class="red"><li class="red">a</li></ul><li class="black">b</li>`},
		{"typed props", `<x-flag on n="4" :ratio="1" label="<b>x</b>" />`, `[on 5 1 <b>x</b>]`},
		{"typed zero values", `<x-flag />`, `[off 1 0 ]`},
		{"forwarded bag", `<x-forward class="c" />`, `<i class="icon c" id="f"></i>`},
		{"forwarded bag takes props", `<x-forwardattr name="n" value="v" data-x="1" />`, `<input name="n" value="v" size="20" data-x="1">`},
		{"forward a variable", `<x-icon :attributes="bag" />`, `<i class="icon c" id="x"></i>`},
		{"forward a map", `<x-icon :attributes="{'id': 'm'}" />`, `<i class="icon" id="m"></i>`},
		{"bag methods", `<x-bag a="1" b="2" c="3" />`, `a="1" b="2"|b="2" c="3"|1|2|true|a=1;b=2;c=3;`},
		{"class and style methods", `<x-css class="x" />`, `<p style="color: red;" class="p-4 x"></p>`},
		{"prepends", `<x-prepend data-action="click" />`, `<a data-action="toggle click"></a>`},
		{"nested components", `<x-card><x-slot:title><x-icon /></x-slot><x-button>b</x-button></x-card>`,
			`<section><h2 ><i class="icon"></i></h2><button type="button">b</button></section>`},
		{"component in a loop", `@foreach(items as it)<x-button :value="it">{{ it }}</x-button>@endforeach`,
			`<button type="button" value="a">a</button><button type="button" value="b">b</button>`},
		{"component in an include", `@include("layouts.page")`, `<div class="alert alert-x" role="alert"> from a layout</div>`},
		{"include in a component", `<x-withinclude />`, `<div><em>inner</em></div>`},
		{"dynamic component", `<x-dynamic-component :component="name" class="d" />`, `<i class="icon d"></i>`},
		{"dynamic component literal", `<x-dynamic-component component="forms.input" name="q" />`, `<input name="q" value="" size="20" >`},
		{"namespaced component", `<x-mail::button>Go</x-mail::button>`, `<b>Go</b>`},
		{"legacy component", "@component('components.legacy', {title: 'Hi', subtitle: 'S'})\nbody\n@slot('subtitle')\nignored\n@endslot\n@endcomponent", `<h1>Hi</h1>body|S`},
		{"legacy slot", "@component('components.card')\n@slot('title', '<i>')\n@slot('aside')\nA\n@endslot\nB\n@endcomponent", `<section><h2 >&lt;i&gt;</h2>BA</section>`},
		{"legacy component first", "@componentFirst(['components.nope', 'components.nav.nav'])x @endComponentFirst", `<nav>x</nav>`},
		{"blank body", "<x-alert message=\"m\">\n  {{-- c --}}\n</x-alert>", `<div class="alert alert-info" role="alert">m</div>`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := render(t, tt.src, data, opts...); got != tt.want {
				t.Errorf("%s\n got %q\nwant %q", tt.src, got, tt.want)
			}
		})
	}
}

// The example of the documentation.
func TestComponentDocExample(t *testing.T) {
	got := render(t, "<x-alert kind=\"error\" :message=\"msg\" class=\"mb-4\">Check the form.</x-alert>\n<x-forms.input name=\"email\" :value=\"email\" required />",
		map[string]any{"msg": "Bad", "email": "a@b"},
		WithTemplates(map[string]string{
			"components.alert":       "@props(kind string = \"info\", message string)\n<div {{ attributes.Merge(\"class\", \"alert alert-\" + kind) }}>{{ message }} {{ slot }}</div>",
			"components.forms.input": "@props(name string, value string = \"\")\n<input name=\"{{ name }}\" value=\"{{ value }}\" {{ attributes.merge({class: \"input\"}) }}>",
		}))
	want := "<div class=\"alert alert-error mb-4\">Bad Check the form.</div><input name=\"email\" value=\"a@b\" class=\"input\" required=\"required\">"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestGoComponents(t *testing.T) {
	var seen katana.Component
	badge := ComponentFunc(func(w *katana.Writer, c katana.Component) error {
		seen = c
		w.Raw(`<span `)
		katana.Escape(w, c.Attributes.Merge("class", "badge"))
		w.Raw(`>`)
		katana.Escape(w, c.Slot)
		katana.Escape(w, c.Slots["icon"])
		w.Raw(`</span>`)
		return nil
	})
	boom := ComponentFunc(func(*katana.Writer, katana.Component) error { return errors.New("boom") })
	opts := []Option{WithComponents(map[string]Component{"ui/badge": badge}), WithComponents(map[string]Component{"boom": boom}),
		WithTemplates(map[string]string{"components.ui.badge": "template"})}
	got := render(t, `<x-ui.badge kind="new" :n="1">New <x-slot:icon>*</x-slot></x-ui.badge>`, nil, opts...)
	if want := `<span class="badge" kind="new" n="1">New*</span>`; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if seen.Attributes.Integer("n") != 1 || seen.Slot.String() != "New" {
		t.Errorf("component data %+v", seen)
	}
	err := renderErr("\n<x-boom />", nil, opts...)
	var te *Error
	if !errors.As(err, &te) || te.Line != 2 || te.Col != 1 || !strings.Contains(err.Error(), "component boom: boom") {
		t.Errorf("error %v", err)
	}
}

func TestComponentErrors(t *testing.T) {
	opts := []Option{WithTemplates(componentTemplates)}
	tests := []struct {
		name, src string
		is        error
		msg       string
		line, col int
	}{
		{"unknown component", "a\n  <x-nope />", ErrNotFound, "unknown component <x-nope> (no template components.nope, components.nope.index, components.nope.nope)", 2, 3},
		{"bad prop", `<x-strict count="many" />`, expr.ErrType, "prop count of component components.strict is int: bind a value with :count", 1, 11},
		{"bad bound prop", `<x-strict :count="'x'" />`, expr.ErrType, "prop count of component components.strict is int: the value is a string", 1, 11},
		{"bad forwarded prop", `<x-forwardattr :size="'big'" />`, expr.ErrType, "attribute size of component components.forms.input is a string, want int", 1, 1},
		{"prop set twice", `<x-strict count="1" :count="2" />`, ErrSyntax, "prop count is set twice", 1, 21},
		{"slot into a typed prop", `<x-strict><x-slot:count>1</x-slot></x-strict>`, expr.ErrType, "slot count: prop count of components.strict is int", 1, 11},
		{"forward not a bag", `<x-icon :attributes="1" />`, expr.ErrType, "the forwarded attributes must be an attribute bag or a map", 1, 22},
		{"recursive component", `<x-loop />`, ErrIncludeDepth, "nest more than 16 levels", 1, 1},
		{"undefined in an attribute", `<x-icon :a="nope" />`, expr.ErrUndefined, "undefined variable nope", 1, 13},
		{"dynamic name not found", `<x-dynamic-component :component="'zz'" />`, ErrNotFound, "unknown component <x-zz>", 1, 1},
		{"error in a component", `<x-alert :message="1" type="{{ 1 + nil }}" />`, expr.ErrType, "cannot apply +", 1, 34},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkErr(t, renderErr(tt.src, map[string]any{}, opts...), tt.is, tt.msg, tt.line, tt.col)
		})
	}
	// @componentFirst without any of the templates.
	checkErr(t, renderErr("\n@componentFirst(['a', 'b']) x @endComponentFirst", nil, opts...), ErrNotFound, "none of a, b", 2, 1)
	checkErr(t, renderErr("@componentFirst(1) x @endComponentFirst", nil, opts...), expr.ErrType, "@componentFirst takes a list of template names", 1, 17)
	// Without a loader.
	checkErr(t, renderErr(`<x-alert />`, nil), ErrNotFound, "pass dynamic.WithTemplates, dynamic.WithLoader or dynamic.WithComponents", 1, 1)
	// A loader failing otherwise.
	failing := WithLoader(func(context.Context, string) (string, error) { return "", errors.New("db down") })
	checkErr(t, renderErr(`<x-alert />`, nil, failing), nil, "db down", 1, 1)
	// A component template that does not parse.
	broken := WithTemplates(map[string]string{"components.bad": "{{ 1 + }}"})
	checkErr(t, renderErr(`<x-bad />`, nil, broken), expr.ErrSyntax, "components.bad:1:", 0, 0)
}

func TestComponentParseErrors(t *testing.T) {
	tests := []struct {
		src       string
		msg       string
		line, col int
	}{
		{"<x-alert>", "<x-alert> is not closed (missing </x-alert>)", 1, 1},
		{"<x-a></x-b>", "unexpected </x-b> (<x-a> is closed by </x-a>)", 1, 6},
		{"</x-a>", "unexpected </x-a>", 1, 1},
		{"<x-a>@if(x)</x-a>@endif", "unexpected </x-a> (@if is closed by @endif)", 1, 12},
		{"<x-a>@endif</x-a>", "unexpected @endif (<x-a> is closed by </x-a>)", 1, 6},
		{"<x-a>@props(a)</x-a>", "@props must not be inside <x-a>", 1, 6},
		{"<x-a b", "the tag <x-a is not closed", 1, 1},
		{"<x-a b=\"c>", "the value of b is not closed", 1, 8},
		{"<x-a b= >", "expected a value after b=", 1, 8},
		{"<x-a :b=\"\">", "the bound attribute :b needs an expression", 1, 10},
		{"<x-a :b=\"1 +\" />", "unexpected end", 1, 13},
		{"<x-a{{ x }}>", "expected a space before the attribute", 1, 5},
		{"<x-a {{ x }}>", "a component tag can only echo its attributes", 1, 6},
		{"<x-a {{ attributes }} {{ attributes }}>", "a component tag forwards one attribute bag", 1, 1},
		{"<x-a ! />", "unexpected \"!\" in the tag <x-a>", 1, 6},
		{"<x-a :$ />", "expected a variable name after :$", 1, 6},
		{"<x-a @class([1 +]) />", "unexpected", 1, 17},
		{"<x-a @class([1) />", "expected , or", 1, 15},
		{"<x-a @class([1 />", "the arguments of @class are not closed", 1, 12},
		{"<x-a b=\"{{ }}\" />", "empty echo {{ }}", 1, 9},
		{"<x-::a />", "invalid component name <x-::a>", 1, 1},
		{"<x-a></x-a b>", "unexpected text in the closing tag </x-a>", 1, 12},
		{"<x-a></x-a", "the closing tag </x-a> is not closed", 1, 6},
		{"<x-slot:t>x</x-slot>", "<x-slot:t> outside a component tag", 1, 1},
		{"<x-a><x-slot:-t>x</x-slot></x-a>", "invalid slot name \"-t\"", 1, 9},
		{"<x-a><x-slot name=\"{{ x }}\">x</x-slot></x-a>", "a slot's name attribute must be a name", 1, 6},
		{"<x-dynamic-component class=\"a\" />", "<x-dynamic-component> needs the component's name", 1, 1},
		{"<x-dynamic-component component=\"{{ a }}\" />", "bind a component name that is not literal", 1, 33},
		{"@slot('a') x @endslot", "@slot outside a component", 1, 1},
		{"@component() x @endcomponent", "@component takes a view name and optional data", 1, 1},
		{"@foreach(a as b)<x-a>@break</x-a>@endforeach", "@break outside a loop or @switch", 1, 22},
		{"@aware(, a)", "@aware: an empty parameter", 1, 8},
		{"@aware(1 string)", "@aware: \"1\" is not a name", 1, 8},
		{"@pushIf(a) x @endPushIf", "@pushIf takes a condition and a stack name", 1, 1},
		{"@pushIf(a, 's') x @elsePush('s') y @elsePush('t') z @endPushIf", "@elsePush after @elsePush", 1, 36},
		{"@pushOnce() x @endPushOnce", "@pushOnce takes a stack name and an optional id", 1, 1},
		{"@fragment('a', 'b') x @endfragment", "@fragment takes a fragment name", 1, 1},
		{"@while(a +) x @endwhile", "unexpected end", 1, 11},
	}
	for _, tt := range tests {
		_, err := Parse(tt.src)
		checkErr(t, err, nil, tt.msg, tt.line, tt.col)
	}
}

// checkErr checks an *Error's message, position and cause (is may be
// nil; a line of 0 skips the position).
func checkErr(t *testing.T, err error, is error, msg string, line, col int) {
	t.Helper()
	if err == nil {
		t.Errorf("no error, want %q", msg)
		return
	}
	if is != nil && !errors.Is(err, is) {
		t.Errorf("%v: does not wrap %v", err, is)
	}
	if !strings.Contains(err.Error(), msg) {
		t.Errorf("error %q lacks %q", err, msg)
	}
	var te *Error
	if !errors.As(err, &te) {
		t.Errorf("%v: not an *Error", err)
		return
	}
	if line > 0 && (te.Line != line || te.Col != col) {
		t.Errorf("%q: at %d:%d, want %d:%d", err, te.Line, te.Col, line, col)
	}
}

func TestComponentLimits(t *testing.T) {
	opts := []Option{WithTemplates(componentTemplates)}
	// A slot echoed three times counts three times.
	src := `<x-big>` + strings.Repeat("x", 40) + `</x-big>`
	if got := render(t, src, nil, append(opts, WithMaxOutput(120))...); len(got) != 120 {
		t.Errorf("output %d bytes", len(got))
	}
	checkErr(t, renderErr(src, nil, append(opts, WithMaxOutput(100))...), ErrOutputLimit, "the output exceeds 100 bytes", 0, 0)
	// The content of a slot counts while it renders.
	checkErr(t, renderErr(`<x-icon>`+strings.Repeat("y", 50)+`</x-icon>`, nil, append(opts, WithMaxOutput(10))...), ErrOutputLimit, "exceeds 10 bytes", 1, 9)
	// Components count toward the include depth.
	checkErr(t, renderErr(`<x-withinclude />`, nil, append(opts, WithMaxIncludeDepth(1))...), ErrIncludeDepth, "nest more than 1 levels", 1, 6)
	if got := render(t, `<x-withinclude />`, nil, append(opts, WithMaxIncludeDepth(2))...); got != `<div><em>inner</em></div>` {
		t.Errorf("got %q", got)
	}
}

func TestDirectivesOfStacks(t *testing.T) {
	tests := []struct{ src, want string }{
		{"@pushOnce('s')a @endPushOnce @pushOnce('s')b @endPushOnce @stack('s')", "  a b "},
		{"@foreach([1, 2] as i)@pushOnce('s', 'k')<{{ i }}>@endPushOnce\n@endforeach @stack('s')", " <1>"},
		{"@push('s')x @endpush @prependOnce('s')p @endPrependOnce @prependOnce('s')q @endPrependOnce @stack('s')", "   q p x "},
		{"@pushIf(n > 1, 's')big @elsePushIf(n == 1, 't')one @elsePush('u')none @endPushIf[@stack('s')|@stack('t')|@stack('u')]", "[big ||]"},
		{"@pushIf(n > 5, 's')big @elsePushIf(n == 2, 't')two @endPushIf[@stack('s')|@stack('t')]", "[|two ]"},
		{"@pushIf(false, 's')a @elsePush('s')b @endPushIf @stack('s')", " b "},
		{"@pushIf(false, 's')a @endPushIf[@stack('s')]", "[]"},
		{"a @fragment('f')b @endfragment c", "a b  c"},
		{"@while(n > 0)w @break @endwhile.", "w ."},
		{"@while(false)w @endwhile.", "."},
		{"@foreach([1, 2] as i)@while(true){{ i }}@continue(2) @endwhile @endforeach", "12"},
	}
	for _, tt := range tests {
		if got := render(t, tt.src, map[string]any{"n": 2}); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.src, got, tt.want)
		}
	}
	// @while is bounded by the iteration limit.
	checkErr(t, renderErr("\n@while(true)x @endwhile", nil, WithMaxIterations(50)), ErrIterationLimit, "the loops exceed 50 iterations", 2, 1)
	checkErr(t, renderErr("@while(nope)x @endwhile", nil), expr.ErrUndefined, "undefined variable nope", 1, 8)
	checkErr(t, renderErr("@pushIf(nope, 's')x @endPushIf", nil), expr.ErrUndefined, "undefined variable nope", 1, 9)
}

func TestExecuteFragment(t *testing.T) {
	tpl := MustParse("<html>@fragment('a')<p>{{ x }}</p>\n@endfragment @fragment('b')B\n@endfragment</html>")
	var b bytes.Buffer
	if err := tpl.ExecuteFragment(context.Background(), &b, map[string]any{"x": 1}, "b", "a"); err != nil {
		t.Fatal(err)
	}
	if b.String() != "B\n<p>1</p>\n" {
		t.Errorf("got %q", b.String())
	}
	b.Reset()
	if err := tpl.ExecuteFragment(context.Background(), &b, map[string]any{"x": 1}, "c"); !errors.Is(err, ErrFragmentNotFound) || b.Len() != 0 {
		t.Errorf("missing fragment: %v %q", err, b.String())
	}
	if err := tpl.ExecuteFragment(context.Background(), &b, nil); !errors.Is(err, ErrFragmentNotFound) {
		t.Errorf("no names: %v", err)
	}
	if err := tpl.ExecuteFragment(context.Background(), &b, nil, "a"); !errors.Is(err, expr.ErrUndefined) {
		t.Errorf("render error: %v", err)
	}
	if err := tpl.ExecuteFragment(context.Background(), failWriter{}, map[string]any{"x": 1}, "a"); err == nil {
		t.Error("write error ignored")
	}
}

func BenchmarkComponents(b *testing.B) {
	tpl := MustParse(`@foreach(items as it)<x-card class="c">
<x-slot:title class="t">{{ it.name }}</x-slot>
<x-alert type="warn" :message="it.name" class="mb-2">Body {{ loop.iteration }}</x-alert>
<x-forms.input name="q" :value="it.name" required />
<x-list color="red"><x-list.item>a</x-list.item><x-list.item>b</x-list.item></x-list>
</x-card>@endforeach`, WithTemplates(componentTemplates))
	data := benchData(1)
	ctx := context.Background()
	if _, err := tpl.ExecuteString(ctx, data); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := tpl.ExecuteString(ctx, data); err != nil {
			b.Fatal(err)
		}
	}
}
