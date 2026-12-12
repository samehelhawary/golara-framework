package example

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/view"
)

const postsPage = `<!DOCTYPE html>
<html>
<head>
<title>News &amp; &lt;Views&gt; | Blog
</title>
<link rel="stylesheet" href="/base.css">
<link rel="stylesheet" href="/posts.css">
</head>
<body>
<nav>main</nav>
<a href="/admin">admin</a>
<main><h1>News &amp; &lt;Views&gt;</h1>
<div class="flash info" data-app="">Saved &lt;ok&gt;</div>
<article id="post-0">First</article>
<article id="post-1">Second &lt;2&gt;</article>
<p>2 posts</p>
</main>
<aside>no sidebar</aside>
<script src="/item.js"></script>
<script src="/posts.js"></script>
<script src="/chart.js"></script>
</body>
</html>
`

var posts = []Post{{1, "First"}, {2, "Second <2>"}}

// A child view extending a layout: sections (with @parent and @show),
// @yield with a default, @hasSection, an include with {…} data and
// defaults, @includeIf of a missing view, @each with a key, stacks
// (@push, @pushOnce from the child and from each item, @prepend inside
// @once, a @stack default) and a fragment.
// Source: BladeExtendsTest, BladeSectionTest, BladeYieldTest, BladeShowTest,
// BladeHasSectionTest, BladeIncludesTest, BladePushTest, BladePrependTest,
// BladeStackTest, BladeFragmentTest, ViewFactoryTest::testSectionExtending (rendered)
func TestLayout(t *testing.T) {
	got := render(t, func(w *katana.Writer) error {
		return PostsIndex(w, PostsIndexData{Title: "News & <Views>", Posts: posts})
	})
	if got != postsPage {
		t.Errorf("got\n%s\nwant\n%s", got, postsPage)
	}
	empty := render(t, func(w *katana.Writer) error { return PostsIndex(w, PostsIndexData{Title: "T"}) })
	if !strings.Contains(empty, "<p>No posts</p><p>0 posts</p>") || strings.Contains(empty, "item.js") {
		t.Errorf("empty list:\n%s", empty)
	}
}

// The layout on its own: the @yield default (its title prop), the @show
// section, @sectionMissing's else branch through a section set from
// outside, and the @stack default.
func TestLayoutAlone(t *testing.T) {
	got := render(t, func(w *katana.Writer) error { return LayoutsApp(w, NewLayoutsAppData()) })
	for _, part := range []string{"<title>Golara</title>", "<nav>main</nav>\n<main></main>", "<aside>no sidebar</aside>", "<!-- no scripts --></body>"} {
		if !strings.Contains(got, part) {
			t.Errorf("layout lacks %q:\n%s", part, got)
		}
	}
	got = render(t, func(w *katana.Writer) error {
		w.SetSection("sidebar", katana.HTML("<ul></ul>"))
		w.SetSection("title", "<T>")
		return LayoutsApp(w, LayoutsAppData{Title: "unused"})
	})
	if !strings.Contains(got, "<aside><ul></ul></aside>") || !strings.Contains(got, "<title>&lt;T&gt;</title>") {
		t.Errorf("sections set outside:\n%s", got)
	}
}

// Rendering only a fragment: the whole view renders, and the collected
// fragment is what c.ViewFragment sends.
// Source: ViewTest::testFragment (runtime side)
func TestCollectFragment(t *testing.T) {
	w := katana.NewWriter(context.Background())
	w.CollectFragments("count")
	if err := PostsIndex(w, PostsIndexData{Title: "T", Posts: posts}); err != nil {
		t.Fatal(err)
	}
	if f, ok := w.Fragment("count"); !ok || f != "<p>2 posts</p>\n" {
		t.Errorf("fragment = %q, %v", f, ok)
	}
}

// Generated views register themselves; rendering by name accepts the
// data struct, a pointer, a map of props (unknown keys ignored, nil
// leaves the default, a wrong type is an error) or nil for the defaults.
// Source: ViewFactoryTest::testMakeCreatesNewViewInstanceWithProperPathAndEngine (by name)
func TestRegisteredViews(t *testing.T) {
	for _, name := range []string{"layouts.app", "posts.index", "posts.item", "partials.flash", "list", "control.flow"} {
		if !view.Exists(name) {
			t.Errorf("%s is not registered", name)
		}
	}
	v, _ := view.Lookup("partials.flash")
	byName := func(data any) (string, error) {
		w := katana.NewWriter(context.Background())
		err := v.Render(w, data)
		return w.String(), err
	}
	cases := []struct {
		data any
		want string
	}{
		{nil, `<div class="flash info" data-app=""></div>`},
		{PartialsFlashData{Message: "m", Level: "warn"}, `<div class="flash warn" data-app="">m</div>`},
		{&PartialsFlashData{Message: "p"}, `<div class="flash " data-app="">p</div>`},
		{map[string]any{"message": "<x>", "level": nil, "other": 1}, `<div class="flash info" data-app="">&lt;x&gt;</div>`},
	}
	for _, c := range cases {
		got, err := byName(c.data)
		if err != nil || strings.TrimSpace(got) != c.want {
			t.Errorf("%#v: %q, %v", c.data, got, err)
		}
	}
	if _, err := byName(map[string]any{"level": 3}); !errors.Is(err, view.ErrDataType) || !strings.Contains(err.Error(), "prop level of view partials.flash is int, want string") {
		t.Errorf("wrong type = %v", err)
	}
	if _, err := byName(map[string]any{"message": 3}); !errors.Is(err, view.ErrDataType) {
		t.Errorf("wrong type = %v", err)
	}
	pv, _ := view.Lookup("posts.index")
	w := katana.NewWriter(context.Background())
	if err := pv.Render(w, map[string]any{"title": "News & <Views>", "posts": posts}); err != nil || w.String() != postsPage {
		t.Errorf("posts.index by name: %v\n%s", err, w.String())
	}
	if _, err := pvRender(pv, map[string]any{"posts": "x"}); !errors.Is(err, view.ErrDataType) {
		t.Errorf("posts wrong type = %v", err)
	}
	if _, err := pvRender(pv, map[string]any{"title": 1}); !errors.Is(err, view.ErrDataType) {
		t.Errorf("title wrong type = %v", err)
	}
	iv, _ := view.Lookup("posts.item")
	if out, err := pvRender(iv, map[string]any{"post": Post{Title: "t"}, "key": 4}); err != nil || strings.TrimSpace(out) != `<article id="post-4">t</article>` {
		t.Errorf("item = %q, %v", out, err)
	}
	for _, bad := range []map[string]any{{"post": 1}, {"key": "x"}} {
		if _, err := pvRender(iv, bad); !errors.Is(err, view.ErrDataType) {
			t.Errorf("item %v = %v", bad, err)
		}
	}
	lv, _ := view.Lookup("layouts.app")
	if _, err := pvRender(lv, map[string]any{"title": 1}); !errors.Is(err, view.ErrDataType) {
		t.Errorf("layout title = %v", err)
	}
	for _, name := range []string{"list", "control.flow"} {
		v, _ := view.Lookup(name)
		if _, err := pvRender(v, map[string]any{"items": 1, "users": 1, "n": "x", "note": 1, "mode": 1, "title": 1}); !errors.Is(err, view.ErrDataType) {
			t.Errorf("%s = %v", name, err)
		}
	}
}

func pvRender(v view.View, data any) (string, error) {
	w := katana.NewWriter(context.Background())
	err := v.Render(w, data)
	return w.String(), err
}

// An error recorded during a render stops it at the next include, each
// or layout call, as an exception did in the source framework.
func TestIncludeErrorStops(t *testing.T) {
	boom := errors.New("boom")
	for _, fn := range []func(w *katana.Writer) error{
		func(w *katana.Writer) error { return PostsIndex(w, PostsIndexData{Posts: posts}) },
		func(w *katana.Writer) error { return PostsIndex(w, PostsIndexData{}) },
	} {
		w := katana.NewWriter(context.Background())
		w.Fail(boom)
		if err := fn(w); !errors.Is(err, boom) {
			t.Errorf("err = %v", err)
		}
	}
}

// shared("key") reads data shared with every view, the request's first.
// Source: ViewFactoryTest::testSharedDataIsMergedProperly (read from a template)
func TestSharedInTemplate(t *testing.T) {
	ctx := view.WithShared(context.Background(), "appName", "Golara <req>")
	w := katana.NewWriter(ctx)
	if err := PartialsFlash(w, PartialsFlashData{Message: "m"}); err != nil {
		t.Fatal(err)
	}
	if got := w.String(); got != "<div class=\"flash \" data-app=\"Golara &lt;req&gt;\">m</div>\n" {
		t.Errorf("got %q", got)
	}
}
