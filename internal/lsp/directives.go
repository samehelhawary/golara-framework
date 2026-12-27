package lsp

import (
	"strings"

	"github.com/samehelhawary/golara-framework/internal/gen/katana/compiler"
)

// about holds a sentence and an example for the directives people use
// most; the others are described from the table (what closes them).
var about = map[string][2]string{
	"if":               {"Renders its body when the Go condition is true; `@elseif` and `@else` add branches.", "@if(len(ideas) > 0) … @else … @endif"},
	"unless":           {"Renders its body when the condition is false.", "@unless(user.Verified) … @endunless"},
	"isset":            {"Renders its body when the value is set: a non-nil pointer, a non-empty string, slice or map.", "@isset(idea.Image) … @endisset"},
	"empty":            {"Renders its body when the value is empty. Inside `@forelse`, starts the part for an empty list.", "@empty(ideas) … @endempty"},
	"switch":           {"Chooses a `@case` by value; `@default` catches the rest, `@break` ends a case.", "@switch(status) @case(\"done\") … @break @default … @endswitch"},
	"foreach":          {"Loops over a slice, array, map or channel; `loop` holds the iteration (`loop.Index`, `loop.First`, `loop.Last`…).", "@foreach(ideas as idea) … @endforeach"},
	"forelse":          {"Loops like `@foreach`; the `@empty` part renders when there is nothing to loop over.", "@forelse(ideas as idea) … @empty … @endforelse"},
	"for":              {"A Go for loop: init; condition; post.", "@for(i := 0; i < 3; i++) … @endfor"},
	"while":            {"Loops while the condition is true.", "@while(n > 0) … @endwhile"},
	"break":            {"Leaves the loop or `@switch` case; takes an optional condition.", "@break(idea.Done)"},
	"continue":         {"Goes on with the next iteration; takes an optional condition.", "@continue(idea.Hidden)"},
	"props":            {"Declares the template's typed props, with optional defaults. Component tags set them as attributes.", "@props(idea *models.Idea, active bool = false)"},
	"aware":            {"Reads props from a parent component.", "@aware(color string = \"gray\")"},
	"data":             {"Makes a struct type of the views package the template's data (a class-based component).", "@data(Alert)"},
	"use":              {"Imports a Go package for the template's expressions.", "@use(\"example.com/app/app/models\")"},
	"extends":          {"Renders the template inside a layout; `@section` fills its `@yield`s.", "@extends(\"layouts.app\")"},
	"section":          {"Fills a section of the layout. With a second argument, a short one on one line.", "@section(\"content\") … @endsection"},
	"yield":            {"Outputs a section, or a default.", "@yield(\"title\", \"Golara\")"},
	"parent":           {"Inside a section, the layout's own content of that section.", "@parent"},
	"show":             {"Ends a section and yields it at once.", "@section(\"sidebar\") … @show"},
	"include":          {"Renders another view in place, with the current data or the data given.", "@include(\"shared.errors\")"},
	"includeIf":        {"Includes a view when it exists.", "@includeIf(\"partials.promo\")"},
	"includeWhen":      {"Includes a view when the condition is true.", "@includeWhen(user.Admin, \"admin.bar\")"},
	"includeUnless":    {"Includes a view when the condition is false.", "@includeUnless(user.Admin, \"guest.bar\")"},
	"includeFirst":     {"Includes the first view of the list that exists.", "@includeFirst([\"custom.nav\", \"nav\"])"},
	"each":             {"Renders a view once per item of a list, or another view when it is empty.", "@each(\"ideas.item\", ideas, \"idea\")"},
	"push":             {"Adds content to a stack the layout outputs with `@stack`.", "@push(\"scripts\") … @endpush"},
	"prepend":          {"Adds content to the front of a stack.", "@prepend(\"scripts\") … @endprepend"},
	"pushOnce":         {"Pushes content to a stack once per render, however often the template runs.", "@pushOnce(\"scripts\") … @endPushOnce"},
	"stack":            {"Outputs a stack.", "@stack(\"scripts\")"},
	"once":             {"Renders its body once per render.", "@once … @endonce"},
	"fragment":         {"Marks part of a view that a response can render alone, for htmx or Turbo.", "@fragment(\"list\") … @endfragment"},
	"verbatim":         {"Leaves its body as written: no echoes or directives.", "@verbatim {{ handled by Vue }} @endverbatim"},
	"go":               {"Runs Go: one statement in parentheses, or a block up to `@endgo`.", "@go(total := len(ideas))"},
	"csrf":             {"Outputs the hidden field with the CSRF token, for a form.", "@csrf"},
	"method":           {"Outputs the hidden `_method` field, so a POST form can send PUT, PATCH or DELETE.", "@method(\"PATCH\")"},
	"error":            {"Renders its body when the field has a validation error; `message` holds the first.", "@error(\"title\") {{ message }} @enderror"},
	"auth":             {"Renders its body for a signed-in user (of the guard given).", "@auth … @endauth"},
	"guest":            {"Renders its body for a guest.", "@guest … @endguest"},
	"can":              {"Renders its body when the user may: a gate or a policy ability.", "@can(\"update\", idea) … @endcan"},
	"cannot":           {"Renders its body when the user may not.", "@cannot(\"delete\", idea) … @endcannot"},
	"canany":           {"Renders its body when the user may do one of the abilities.", "@canany([\"update\", \"delete\"], idea) … @endcanany"},
	"env":              {"Renders its body in the environment, or one of them.", "@env(\"local\") … @endenv"},
	"production":       {"Renders its body in production.", "@production … @endproduction"},
	"session":          {"Renders its body when the session has the key; `value` holds it.", "@session(\"status\") {{ value }} @endsession"},
	"context":          {"Renders its body when the request context has the key; `value` holds it.", "@context(\"tenant\") {{ value }} @endcontext"},
	"lang":             {"Outputs a translation.", "@lang(\"messages.welcome\")"},
	"choice":           {"Outputs the plural form of a translation for a count.", "@choice(\"messages.ideas\", count)"},
	"json":             {"Outputs a value as JSON, safe inside a script tag.", "<script>const ideas = @json(ideas);</script>"},
	"js":               {"Outputs a value as a JavaScript expression.", "x-data=\"{ open: @js(open) }\""},
	"vite":             {"Outputs the script and style tags of Vite entry points: the dev server in development, the built files in production.", "@vite(\"resources/css/app.css\", \"resources/js/app.js\")"},
	"viteReactRefresh": {"Outputs Vite's React refresh preamble in development.", "@viteReactRefresh"},
	"class":            {"Outputs a class attribute: the classes listed, and those whose condition is true.", "<a @class([\"btn\", \"btn-active\" => active])>"},
	"style":            {"Outputs a style attribute: the styles listed, and those whose condition is true.", "<p @style([\"font-weight: bold\", \"color: red\" => failed])>"},
	"checked":          {"Outputs `checked` when the condition is true.", "<input type=\"checkbox\" @checked(idea.Done)>"},
	"selected":         {"Outputs `selected` when the condition is true.", "<option @selected(s == status)>"},
	"disabled":         {"Outputs `disabled` when the condition is true.", "<button @disabled(saving)>"},
	"readonly":         {"Outputs `readonly` when the condition is true.", "<input @readonly(locked)>"},
	"required":         {"Outputs `required` when the condition is true.", "<input @required(strict)>"},
	"inject":           {"Resolves a service of a Go type from the container into a variable.", "@inject(metrics, *services.Metrics)"},
	"dump":             {"Dumps values into the page, for debugging.", "@dump(idea)"},
	"dd":               {"Dumps values and stops rendering, for debugging.", "@dd(idea)"},
}

// directiveDoc returns Markdown about a directive of the table.
func directiveDoc(d compiler.DirectiveInfo) string {
	var b strings.Builder
	b.WriteString("**@" + d.Name + "**")
	switch d.Kind {
	case "block":
		closers := append([]string{d.End}, d.Ends...)
		b.WriteString(" — a block, closed by @" + strings.Join(closers, ", @"))
	case "branch":
		b.WriteString(" — a branch of an open block")
	case "end":
		b.WriteString(" — closes a block")
	}
	switch d.Args {
	case "required":
		b.WriteString("; takes arguments")
	case "optional":
		b.WriteString("; arguments are optional")
	}
	b.WriteString("\n\n")
	if a, ok := about[d.Name]; ok {
		b.WriteString(a[0] + "\n\n```katana\n" + a[1] + "\n```\n")
	}
	if len(d.Branches) > 0 {
		b.WriteString("\nBranches: @" + strings.Join(d.Branches, ", @") + "\n")
	}
	b.WriteString("\n`golara docs katana-directives` lists every directive.")
	return b.String()
}

// directiveTable is compiler.Directives by name.
var directiveTable = func() map[string]compiler.DirectiveInfo {
	m := map[string]compiler.DirectiveInfo{}
	for _, d := range compiler.Directives() {
		m[d.Name] = d
	}
	return m
}()

// lookupDirective finds a directive as the parser does: exactly, else
// ignoring case.
func lookupDirective(name string) (compiler.DirectiveInfo, bool) {
	if d, ok := directiveTable[name]; ok {
		return d, true
	}
	for n, d := range directiveTable {
		if strings.EqualFold(n, name) {
			return d, true
		}
	}
	return compiler.DirectiveInfo{}, false
}
