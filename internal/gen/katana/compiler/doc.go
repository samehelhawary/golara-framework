// Package compiler turns Katana templates (*.katana.html, the source
// framework's Blade syntax with Go expressions) into Go code; golara gen
// views runs it over resources/views.
//
// [Parse] reads one template into an AST ([Template]); [Compile] turns it
// into the Go source of one view; [Generate] compiles every template
// under a directory and [WriteFiles] writes the results next to them,
// one zz_<name>.katana.go file per template, removing stale ones.
//
// The syntax follows the source framework: {{ expr }} echoes escaped,
// {!! expr !!} raw, {{-- … --}} is a comment, @{{ … }} and @@name stay
// literal, and @name(args) directives drive control flow. A directive is
// recognised only after a non-word character and only when its name is
// known, so text such as e-mail addresses passes through. The source
// framework has the same rule, and prints "yes@else no" as it stands;
// here a branch or closer of the open block glued to a word is a compile
// error instead, unless it reads as an e-mail address (joe@else.com). Every
// expression is Go and is checked with go/parser at generation time;
// type errors surface from go build. As in the source framework's
// rendered output, a newline right after a directive is dropped (PHP
// swallowed it after ?>), while echoes and @verbatim keep theirs.
//
// Component tags call the views under components/: <x-alert> renders
// components/alert.katana.html (or components/alert/index, or
// components/alert/alert). Attributes named like the component's @props
// (user-id sets userId) set them; the others go into its attribute bag.
// Static values are template text, bound ones (:title="post.Title",
// :$title) Go; the tag's body is the default slot and <x-slot:name> a
// named one, filling the prop of that name. @data(T) makes a struct type
// of the views package a template's data (class-based components);
// <x-dynamic-component> finds its component at run time.
//
// Helper directives read the request and the application through the
// katana runtime: @csrf, @method, @error, @auth/@guest, @can, @env,
// @session, @context, @lang/@choice, @json/@js, @inject and @vite. A
// function of the views package marked //katana:directive name or
// //katana:if name becomes a custom directive (the source framework's
// Blade::directive and Blade::if).
//
// Directives live in a table ([Spec]); each slice of the port adds
// entries.
package compiler
