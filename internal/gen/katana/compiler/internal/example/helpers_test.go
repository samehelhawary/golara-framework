package example

import (
	"context"
	"testing"

	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/ctxdata"
	"github.com/samehelhawary/golara-framework/katana"
)

type fakeRequest struct {
	session map[string]any
	old     map[string]any
	bags    map[string]fakeBag
}

func (r fakeRequest) CSRFToken() string { return "tok&1" }
func (r fakeRequest) LookupSession(k string) (any, bool) {
	v, ok := r.session[k]
	return v, ok
}
func (r fakeRequest) LookupOld(k string) (any, bool) {
	v, ok := r.old[k]
	return v, ok
}
func (r fakeRequest) ErrorBag(name string) katana.MessageBag {
	if b, ok := r.bags[name]; ok {
		return b
	}
	return nil
}

type fakeBag map[string]string

func (b fakeBag) Has(k string) bool     { return b[k] != "" }
func (b fakeBag) First(k string) string { return b[k] }

type fakeAuth struct {
	guards    map[string]bool
	abilities map[string]bool
}

func (a fakeAuth) Check(_ context.Context, guard string) bool { return a.guards[guard] }
func (a fakeAuth) Allows(_ context.Context, ability string, _ ...any) bool {
	return a.abilities[ability]
}

const helpersPage = `<form method="POST"><input type="hidden" name="_token" value="tok&amp;1" autocomplete="off"> <input type="hidden" name="_method" value="PUT"><input name="email" value="ann@&lt;x&gt;">
<p class="error">Bad &lt;email&gt;</p><p>no login error</p><input type="checkbox" checked> <option >x</option>
</form>
<p>Hello, Ann</p>
<a>edit</a><b>any</b><i>dev</i><div class="status">Saved &lt;ok&gt;</div><!-- t-1 --><script>var items = ["a","b` + "\\u003C\\/c\\u003E" + `"]; var user = 'Ann';</script>
<p>greeting / apples</p>
$12.50 <b>chat</b>`

// Helper directives rendered against a request (CSRF token, flashed
// input, error bags, session), an Auth, the environment, a container
// for @inject and ctxdata, plus custom directives of the package.
// Source: BladeHelpersTest, BladeErrorTest, BladeIfAuthStatementsTest,
// BladeCanStatementsTest, BladeEnvironmentStatementsTest, BladeSessionTest,
// BladeContextTest, BladeInjectTest, BladeJsonTest, BladeJsTest,
// BladeLangTest, BladeCustomTest (rendered output)
func TestHelpers(t *testing.T) {
	c := container.New()
	container.Instance(c, &Greeter{Greeting: "Hello"})
	katana.UseResolver(func(context.Context) container.Resolver { return c })
	katana.UseEnvironment(func(context.Context) string { return "testing" })
	t.Cleanup(func() { katana.UseResolver(nil); katana.UseEnvironment(nil) })

	ctx := katana.WithRequest(context.Background(), fakeRequest{
		session: map[string]any{"status": "Saved <ok>", "beta.chat": true},
		old:     map[string]any{"email": "ann@<x>"},
		bags:    map[string]fakeBag{"default": {"email": "Bad <email>"}},
	})
	ctx = katana.WithAuth(ctx, fakeAuth{guards: map[string]bool{"": true}, abilities: map[string]bool{"edit": true, "delete": true}})
	ctx = ctxdata.Add(ctx, "trace", "t-1")
	w := katana.NewWriter(ctx)
	if err := PagesHelpers(w, PagesHelpersData{User: "Ann", Terms: true, Items: []string{"a", "b</c>"}}); err != nil {
		t.Fatal(err)
	}
	if got := w.String(); got != helpersPage {
		t.Errorf("got\n%s\nwant\n%s", got, helpersPage)
	}

	// Without a request, auth or resolver: no token, nobody signed in,
	// and @inject fails the render.
	katana.UseResolver(nil)
	w = katana.NewWriter(context.Background())
	if err := PagesHelpers(w, PagesHelpersData{}); err == nil {
		t.Error("@inject without a container succeeded")
	}
}
