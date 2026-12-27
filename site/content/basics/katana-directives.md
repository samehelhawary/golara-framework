# Katana directive reference

Every directive Katana compiles, grouped by what it does. [Views and Katana](views.md) explains how templates work; this page is the list to look things up in. Arguments are Go expressions unless a directive says otherwise, and a directive's name is matched exactly first, then ignoring case.

## Conditionals

### @if

`@if` renders its body when the Go condition is true. `@elseif` and `@else` add branches and `@endif` closes it.

```html
@if(len(ideas) > 1)
    <p>{{ len(ideas) }} ideas</p>
@elseif(len(ideas) == 1)
    <p>One idea</p>
@else
    <p>No ideas yet</p>
@endif
```

### @unless

`@unless` renders its body when the condition is false; `@endunless` closes it.

```html
@unless(user.Verified)
    <p>Please verify your email address.</p>
@endunless
```

### @isset

`@isset` renders its body when the value is set: a pointer that is not nil, a string, slice or map that is not empty. `@endisset` closes it.

```html
@isset(idea.ImagePath)
    <img src="{{ *idea.ImagePath }}" alt="">
@endisset
```

### @empty

`@empty` renders its body when the value is empty (the opposite of `@isset`); `@endempty` closes it. Inside `@forelse`, a bare `@empty` starts the part for an empty list instead.

```html
@empty(ideas)
    <p>Nothing here.</p>
@endempty
```

### @switch

`@switch` chooses a `@case` by value. `@default` catches the rest, `@break` ends a case and `@endswitch` closes it.

```html
@switch(idea.Status)
    @case("done")
        <span>Done</span>
        @break
    @default
        <span>Open</span>
@endswitch
```

## Loops

### @foreach

`@foreach` loops over a slice, an array, a map or a channel and `@endforeach` closes it. `item as key => value` gives the key too. Inside, `loop` holds the iteration: `loop.Index`, `loop.Iteration`, `loop.First`, `loop.Last`, `loop.Count`, `loop.Depth` and `loop.Parent` in nested loops.

```html
@foreach(ideas as idea)
    <li @class(["first" => loop.First])>{{ idea.Title }}</li>
@endforeach
```

### @forelse

`@forelse` loops like `@foreach`; the part after `@empty` renders when there is nothing to loop over, and `@endforelse` closes it.

```html
@forelse(ideas as idea)
    <li>{{ idea.Title }}</li>
@empty
    <li>No ideas yet.</li>
@endforelse
```

### @for

`@for` is a Go for loop, with its init, condition and post statements; `@endfor` closes it.

```html
@for(i := 1; i <= 3; i++)
    <span>{{ i }}</span>
@endfor
```

### @while

`@while` loops while the condition is true; `@endwhile` closes it.

```html
@while(len(queue) > 0)
    <p>{{ queue[0] }}</p>
    @go(queue = queue[1:])
@endwhile
```

### @break and @continue

`@break` leaves the loop (or a `@switch` case) and `@continue` goes on with the next iteration. Both take an optional condition.

```html
@foreach(ideas as idea)
    @continue(idea.Hidden)
    <li>{{ idea.Title }}</li>
    @break(loop.Iteration == 10)
@endforeach
```

## The template's data

### @props

`@props` declares the template's data: typed props, with optional defaults. A view is rendered with them, and a component tag sets them as attributes. It comes before the template's content.

```html
@props(idea *models.Idea, active bool = false)
```

### @use

`@use` imports a Go package for the template's expressions, with an optional name.

```html
@use("example.com/app/app/models")
@use("strings", "str")
```

### @aware

`@aware` reads props a parent component passes down to the components inside it, with a default for when no parent sets them.

```html
@aware(color string = "gray")
```

### @data

`@data` makes a struct type of the views package the template's data: a component written in Go. The struct embeds `katana.Component`, its fields are the component's props, used by their names with a lower-case first letter, and the template has no `@props`.

```go
type Alert struct {
	katana.Component
	Kind string
}
```

```html
@data(Alert)
<div class="alert alert-{{ kind }}">{{ slot }}</div>
```

### @inject

`@inject` resolves a service of a Go type from the application's container into a variable.

```html
@inject(metrics, *services.Metrics)
<p>{{ metrics.Visitors() }} visitors</p>
```

## Layouts

### @extends

`@extends` renders the template inside a layout. The template's `@section`s fill the layout's `@yield`s, and data in braces sets the layout's props.

```html
@extends("layouts.app", {title: idea.Title})
```

### @extendsFirst

`@extendsFirst` extends the first layout of the list that exists.

```html
@extendsFirst(["layouts.custom", "layouts.app"])
```

### @section

`@section` fills a section of the layout, up to `@endsection` (or `@stop`). Given a second argument, it is a short section on one line. Closed by `@show`, it ends and yields the section at once; by `@append`, it adds to the section instead of replacing it; by `@overwrite`, it replaces the section even when it was already filled.

```html
@section("title", "Ideas")

@section("content")
    <h1>Ideas</h1>
@endsection
```

### @yield

`@yield` outputs a section in a layout, or a default when the section is not filled.

```html
<title>@yield("title", "Golara")</title>
```

### @parent

`@parent`, inside a section, outputs the layout's own content of that section.

```html
@section("sidebar")
    @parent
    <p>More links</p>
@endsection
```

### @hasSection and @sectionMissing

`@hasSection` renders its body when a section is filled, `@sectionMissing` when it is not. Both take `@else` and close with `@endif`.

```html
@hasSection("sidebar")
    <aside>@yield("sidebar")</aside>
@endif
```

## Includes

### @include

`@include` renders another view in place. The included view receives the data given in braces, and the props it shares with the template: those with the same name and type.

```html
@include("shared.errors")
@include("ideas.row", {idea: idea})
```

### @includeIf, @includeWhen and @includeUnless

`@includeIf` includes a view when it exists. `@includeWhen` includes it when a condition is true, `@includeUnless` when it is false.

```html
@includeIf("partials.promo")
@includeWhen(user.Admin, "admin.bar")
@includeUnless(user.Admin, "guest.bar")
```

### @includeFirst

`@includeFirst` includes the first view of the list that exists.

```html
@includeFirst(["custom.nav", "nav"])
```

### @includeIsolated

`@includeIsolated` includes a view with only the data given: none of the template's props are passed on.

```html
@includeIsolated("ideas.row", {idea: idea})
```

### @each

`@each` renders a view once per item of a list, under the name given; a fourth argument names the view to render when the list is empty.

```html
@each("ideas.item", ideas, "idea", "ideas.none")
```

## Stacks

### @push and @prepend

`@push` adds content to a stack, `@prepend` to the front of it; `@endpush` and `@endprepend` close them. A layout outputs the stack with `@stack`.

```html
@push("scripts")
    <script src="/chart.js"></script>
@endpush
```

### @pushOnce and @prependOnce

`@pushOnce` and `@prependOnce` add their content once per render, however often the template runs, as in a component used in a loop. `@endPushOnce` and `@endPrependOnce` close them.

```html
@pushOnce("scripts")
    <script src="/datepicker.js"></script>
@endPushOnce
```

### @pushIf

`@pushIf` pushes to a stack when a condition is true: the condition first, the stack last. `@elsePushIf` and `@elsePush` push to a stack in the other cases, and `@endPushIf` closes it.

```html
@pushIf(chart, "scripts")
    <script src="/chart.js"></script>
@elsePush("scripts")
    <script src="/table.js"></script>
@endPushIf
```

### @stack

`@stack` outputs a stack.

```html
@stack("scripts")
```

### @hasStack

`@hasStack` renders its body when a stack has content; it takes `@else` and closes with `@endif`.

```html
@hasStack("scripts")
    @stack("scripts")
@endif
```

### @once

`@once` renders its body once per render, however often the template runs; it takes an optional id. `@endonce` closes it.

```html
@once
    <style>.chart { height: 200px; }</style>
@endonce
```

## Components

Components are used as tags, `<x-alert kind="error">`; see [Views and Katana](views.md). Two directives remain from the older block syntax.

### @component and @slot

`@component` renders a component view named in full, with optional data. Its content is the default slot, and `@slot` blocks fill named slots. `@endslot` and `@endcomponent` close them, and a slot whose value is given on one line needs no `@endslot`.

```html
@component("components.alert", {kind: "error"})
    @slot("title", "Oops")
    Something went wrong.
@endcomponent
```

### @componentFirst

`@componentFirst` renders the first component view of the list that exists; `@endComponentFirst` closes it.

```html
@componentFirst(["components.custom-alert", "components.alert"])
    Something went wrong.
@endComponentFirst
```

## Forms and attributes

### @csrf

`@csrf` outputs the hidden field with the CSRF token, which every form that sends data needs.

```html
<form method="POST" action="{{ route("ideas.store") }}">
    @csrf
</form>
```

### @method

`@method` outputs the hidden `_method` field, so a POST form can send PUT, PATCH or DELETE.

```html
@method("DELETE")
```

### @error

`@error` renders its body when a field has a validation error; `message` holds the first message. An optional second argument names the error bag. `@enderror` closes it.

```html
<input name="title">
@error("title")
    <p class="error">{{ message }}</p>
@enderror
```

### @class and @style

`@class` outputs a class attribute: the classes listed, and those whose condition is true. `@style` does the same with styles.

```html
<a @class(["btn", "btn-active" => active])>Ideas</a>
<p @style(["font-weight: bold", "color: red" => failed])>Status</p>
```

### @checked, @selected, @disabled, @readonly and @required

Each outputs its attribute when the condition is true.

```html
<input type="checkbox" name="done" @checked(idea.Done)>
<option value="{{ s }}" @selected(s == idea.Status)>{{ s }}</option>
<button @disabled(saving)>Save</button>
```

### @bool

`@bool` outputs `true` or `false`, for an attribute or a script: `false` when the value is empty.

```html
<div x-data="{ open: @bool(idea.Open) }"></div>
```

## Authentication and authorization

### @auth and @guest

`@auth` renders its body for a signed-in user and `@guest` for a guest, with an optional guard. `@elseauth` and `@elseguest` check another guard, `@else` covers the rest, and `@endauth` and `@endguest` close them.

```html
@auth
    <a href="{{ route("profile.edit") }}">Profile</a>
@else
    <a href="{{ route("login") }}">Log in</a>
@endauth
```

### @can, @cannot and @canany

`@can` renders its body when the user may: a gate, or a policy ability with the model. `@cannot` renders it when the user may not, and `@canany` when the user may do one of the abilities listed. `@elsecan`, `@elsecannot` and `@elsecanany` add branches, and `@endcan`, `@endcannot` and `@endcanany` close them.

```html
@can("update", idea)
    <a href="{{ route("ideas.edit", idea.ID) }}">Edit</a>
@elsecan("view", idea)
    <span>Read only</span>
@endcan
```

## Environment, session and features

### @env and @production

`@env` renders its body in the environment named, or one of a list; `@production` in production. They take `@else`; `@endenv` and `@endproduction` close them.

```html
@env(["local", "staging"])
    <div class="banner">Test site</div>
@endenv
```

### @session

`@session` renders its body when the session has the key; `value` holds it. `@endsession` closes it.

```html
@session("status")
    <p class="flash">{{ value }}</p>
@endsession
```

### @context

`@context` renders its body when the request's context has the key; `value` holds it. `@endcontext` closes it.

```html
@context("tenant")
    <p>{{ value }}</p>
@endcontext
```

### @feature and @featureany

`@feature` renders its body when a feature flag is active, or, with a second argument, when it has that value. `@featureany` renders it when one of the features listed is active. They take `@else`; `@endfeature` and `@endfeatureany` close them.

```html
@feature("new-editor")
    @include("ideas.editor")
@else
    @include("ideas.textarea")
@endfeature
```

## Translation

### @lang

`@lang` outputs the translation of a key, with optional replacements and a locale. Without arguments, it opens a block whose rendered body is the key, closed by `@endlang`.

```html
<h1>@lang("messages.welcome", ["name" => user.Name])</h1>
```

### @choice

`@choice` outputs the plural form of a translation for a count.

```html
<p>@choice("messages.ideas", len(ideas))</p>
```

## Output

### @json

`@json` outputs a value as JSON that is safe inside a script tag.

```html
<script>const ideas = @json(ideas);</script>
```

### @js

`@js` outputs a value as a JavaScript expression, for an attribute such as Alpine's `x-data`.

```html
<div x-data="{ idea: @js(idea) }"></div>
```

### @vite and @viteReactRefresh

`@vite` outputs the script and style tags of Vite entry points: from the dev server in development, the built files in production. `@viteReactRefresh` outputs Vite's React refresh preamble in development; it comes before `@vite`. See [Assets](assets.md).

```html
@vite("resources/css/app.css", "resources/js/app.js")
```

### @fonts

`@fonts` outputs the preload links and the `@font-face` style of the fonts in the Vite build's fonts manifest, or only of the aliases listed.

```html
@fonts(["Inter"])
```

### @fragment

`@fragment` marks a part of a view that a response can render alone, for htmx or Turbo, with `c.ViewFragment`; `@endfragment` closes it.

```html
@fragment("list")
    <ul>@each("ideas.item", ideas, "idea")</ul>
@endfragment
```

### @verbatim

`@verbatim` leaves its body as written, so a JavaScript framework can use the same braces; `@endverbatim` closes it. A single echo can be left alone with `@{{ … }}` instead.

```html
@verbatim
    <div id="app">{{ message }}</div>
@endverbatim
```

## Go code

### @go

`@go` runs Go: one statement in parentheses, or a block of statements up to `@endgo`. A variable it declares can be used after it.

```html
@go(total := len(ideas))
@go
    done := 0
    for _, i := range ideas {
        if i.Done {
            done++
        }
    }
@endgo
<p>{{ done }} of {{ total }} done</p>
```

### @php and @unset

`@php` and `@unset` are reported as errors: write Go in `@go` instead, and Go variables cannot be unset.

## Debugging

### @dump and @dd

`@dump` dumps values into the page. `@dd` dumps them and stops rendering. They are for debugging; remove them before you commit.

```html
@dump(idea, user)
```
