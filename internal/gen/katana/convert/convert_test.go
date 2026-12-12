package convert

import (
	"strings"
	"testing"
)

func TestConvert(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{`{{ $user->name }}`, `{{ user.Name }}`},
		{`{{ $user->first_name . ' ' . $user->last_name }}`, `{{ user.FirstName + " " + user.LastName }}`},
		{`{!! $post->body() !!}`, `{!! post.Body() !!}`},
		{`{{ $a === null ? 'x' : $b->id }}`, `{{ a == nil ? "x" : b.ID }}`},
		{`@if(count($items) > 0 and !empty($q))`, `@if(len(items) > 0 && !katana.Empty(q))`},
		{`@isset($x) @endisset`, `@isset(x) @endisset`},
		{`@foreach($users as $key => $user)`, `@foreach(users as key => user)`},
		{`@for($i = 0; $i < 10; $i++)`, `@for(i = 0; i < 10; i++)`},
		{`@include('partials.nav', ['active' => $page])`, `@include("partials.nav", ["active" => page])`},
		{`<span @class(['p-4', 'bold' => $active])></span>`, `<span @class(["p-4", "bold" => active])></span>`},
		{`@props(['kind' => 'info', 'count' => 3, 'ok' => true, 'ratio' => 1.5, 'user_id' => null, 'message'])`, `@props(kind string = "info", count int = 3, ok bool = true, ratio float64 = 1.5, userId any = nil, message any)`},
		{`<x-alert :message="$msg->text" type="error" :$title class="{{ $cls }}"/>`, `<x-alert :message="msg.Text" type="error" :$title class="{{ cls }}"/>`},
		{`@php $x = 1; @endphp`, `@go x = 1; @endgo`},
		{`@php($x = 2)`, `@go(x = 2)`},
		{`{{-- {{ $kept }} --}} @{{ $kept }} @@if`, `{{-- {{ $kept }} --}} @{{ $kept }} @@if`},
		{"@verbatim {{ $kept }} @endverbatim", "@verbatim {{ $kept }} @endverbatim"},
		{`email@example.com costs $5.00`, `email@example.com costs $5.00`},
		{`{{ 1.5 }} {{ $xs... }}`, `{{ 1.5 }} {{ xs... }}`},
		{`{{ 'It\'s' }}`, `{{ "It's" }}`},
		{`<a href="{{ $p->previousPageUrl() }}">{!! __('pagination.previous') !!}</a>{!! trans('a', ['n' => 1]) !!}{!! $raw !!}`, `<a href="{{ p.PreviousPageURL() }}">@lang("pagination.previous")</a>@lang("a", ["n" => 1]){!! raw !!}`},
		{`{{ $user->user_id }} {{ $u->HTMLBody }}`, `{{ user.UserID }} {{ u.HTMLBody }}`},
		{`@csrf @method('PUT') @lang('a.b', ['n' => $n])`, `@csrf @method("PUT") @lang("a.b", ["n" => n])`},
	} {
		got, _ := Convert(c.in)
		if got != c.want {
			t.Errorf("Convert(%q)\n got %q\nwant %q", c.in, got, c.want)
		}
	}
}

// The source framework's view helpers compile as they are.
func TestConvertHelpersNeedNoReview(t *testing.T) {
	got, notes := Convert(`<a href="{{ route('posts.show', $post->id) }}">{{ __('Show') }}</a> {{ old('title', $post->title) }}`)
	if want := `<a href="{{ route("posts.show", post.ID) }}">{{ __("Show") }}</a> {{ old("title", post.Title) }}`; got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if len(notes) != 0 {
		t.Errorf("notes %v", notes)
	}
}

func TestConvertNotes(t *testing.T) {
	for _, c := range []struct{ in, note string }{
		{"a\n{{ Str::upper($x) }}", "line 2: static access"},
		{`{{ $u?->name }}`, "nullsafe"},
		{`{{ "Hi $name" }}`, "interpolation"},
		{`{{ $a ?? 'b' }}`, "null coalescing"},
		{`{{ auth()->user()->name }}`, "auth() helper"},
		{`{{ request()->path() }}`, "request() helper"},
		{`@if(in_array($a, [1, 2]))`, "PHP array literal"},
		{`{{ fn($x) => $x }}`, "closure"},
		{`{{ match($a) { 1 => 'x' } }}`, "match expression"},
		{`{{ new Foo() }}`, "new"},
		{`@props(['a'])`, "prop a has no default"},
		{`@props(['a' => $b])`, "prop a: give it a Go type"},
		{`@php $a = 1; @endphp`, "@php block"},
		{`@props(['type' => 'x'])`, "prop type is a Go keyword"},
		{`@php($a = 1)`, "@php(…)"},
		{`<?php echo 1; ?>`, "raw PHP tag"},
	} {
		_, notes := Convert(c.in)
		var all []string
		for _, n := range notes {
			all = append(all, n.String())
		}
		if !strings.Contains(strings.Join(all, "\n"), c.note) {
			t.Errorf("Convert(%q) notes %q, want %q", c.in, all, c.note)
		}
	}
}

// Unterminated constructs are copied as they are.
func TestConvertUnterminated(t *testing.T) {
	for _, in := range []string{"{{ $a", "{{-- a", "@verbatim a", "@if($a", "@php $a", "<x-a :b=\"$c", "@", "@props($x)", "{{ 'a"} {
		got, _ := Convert(in)
		if in == "@props($x)" {
			if got != "@props(x)" {
				t.Errorf("Convert(%q) = %q", in, got)
			}
			continue
		}
		if len(got) == 0 {
			t.Errorf("Convert(%q) = %q", in, got)
		}
	}
	if got, _ := Convert("{!! __('a' !!}"); got != `{!! __("a" !!}` {
		t.Errorf("unclosed __( = %q", got)
	}
}
