// Package dynamic renders Katana templates from a string at run time:
// templates an application stores in its database or lets users edit
// (CMS snippets, e-mail templates), which golara gen views cannot
// compile ahead of time.
//
//	t, err := dynamic.Parse(`Hello {{ user.name }}! @if(count(items) > 0)You have {{ count(items) }} items.@endif`)
//	if err != nil {
//		return err // name:line:col: message
//	}
//	err = t.Execute(ctx, w, map[string]any{"user": map[string]any{"name": "Ann"}, "items": []any{1, 2}})
//
// The syntax is the subset of compiled Katana that does not need Go:
// echoes ({{ }}, {!! !!}, {{-- --}}, @{{ … }}, @verbatim), conditionals
// (@if, @unless, @isset, @empty, @switch), loops (@foreach and @forelse
// with the loop variable, simple @for, @while, @break, @continue),
// @json, @js, @class, @style, @bool, @checked and its kind, @props with
// defaults, includes and layouts (@include and its variants, @each,
// @extends, @section, @yield, @parent, @push, @prepend, @pushOnce,
// @prependOnce, @pushIf, @stack, @once, @fragment) and components
// (<x-alert type="error" :message="msg">…</x-alert>, <x-slot:title>,
// @aware, @component and @slot) over the templates a [Loader] provides
// and the Go components [WithComponents] registers. Expressions are
// those of package katana/expr, with the methods of a component's
// attribute bag and slots; output is escaped exactly as compiled views
// escape it, and a template that compiles renders the same bytes both
// ways. Directives of compiled Katana that need Go, the request or the
// application (@php, @go, @auth, @csrf…) are parse errors
// ([ErrUnsupported]); an @ followed by an unknown name is text, as in
// compiled templates.
//
// Data is a map of plain values (see package katana/expr): convert
// structs with katana.ToData, or implement katana.RuntimeValue. A
// template reaches nothing but its data and the functions the
// application passes with [WithFuncs]: it cannot read files, the
// environment or configuration unless such a function does. Limits on
// output size, loop iterations, include and component depth and source
// size ([WithMaxOutput] and the like) bound what a template can cost.
package dynamic
