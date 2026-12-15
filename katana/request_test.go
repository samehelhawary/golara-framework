package katana

import (
	"context"
	"errors"
	"testing"

	"github.com/samehelhawary/golara-framework/container"
)

type bag map[string][]string

func (b bag) Has(k string) bool { return len(b[k]) > 0 }
func (b bag) First(k string) string {
	if len(b[k]) == 0 {
		return ""
	}
	return b[k][0]
}

type fakeRequest struct {
	token   string
	session map[string]any
	old     map[string]any
	bags    map[string]bag
}

func (r fakeRequest) CSRFToken() string { return r.token }
func (r fakeRequest) LookupSession(k string) (any, bool) {
	v, ok := r.session[k]
	return v, ok
}
func (r fakeRequest) LookupOld(k string) (any, bool) {
	v, ok := r.old[k]
	return v, ok
}
func (r fakeRequest) ErrorBag(name string) MessageBag {
	if b, ok := r.bags[name]; ok {
		return b
	}
	return nil
}

func TestRequestHelpers(t *testing.T) {
	bare := NewWriter(context.Background())
	if RequestOf(bare) != nil || CSRFToken(bare) != "" {
		t.Fatal("a bare writer has a request")
	}
	CSRFField(bare)
	eq(t, bare.String(), `<input type="hidden" name="_token" value="" autocomplete="off">`)
	if _, ok := ErrorMessage(bare, "email"); ok {
		t.Error("error without a request")
	}
	if _, ok := Session(bare, "status"); ok {
		t.Error("session without a request")
	}
	eq(t, Old(bare, "name", "def"), any("def"))
	eq(t, Old(bare, "name"), nil)

	r := fakeRequest{
		token:   `a"b`,
		session: map[string]any{"status": "Saved", "nil": nil},
		old:     map[string]any{"name": "Taylor"},
		bags:    map[string]bag{"default": {"email": {"Bad email.", "x"}}, "login": {"name": {"Taken."}}},
	}
	w := NewWriter(WithRequest(context.Background(), r))
	CSRFField(w)
	MethodField(w, "patch")
	eq(t, w.String(), `<input type="hidden" name="_token" value="a&quot;b" autocomplete="off"><input type="hidden" name="_method" value="PATCH">`)

	// Source: BladeErrorTest::testErrorsAreCompiled (runtime)
	msg, ok := ErrorMessage(w, "email")
	eq(t, msg, "Bad email.")
	eq(t, ok, true)
	// Source: BladeErrorTest::testErrorsWithBagsAreCompiled (runtime)
	msg, ok = ErrorMessage(w, "name", "login")
	eq(t, msg+"|"+map[bool]string{true: "t", false: "f"}[ok], "Taken.|t")
	if _, ok := ErrorMessage(w, "name"); ok {
		t.Error("name in the default bag")
	}
	if _, ok := ErrorMessage(w, "x", "missing"); ok {
		t.Error("a missing bag has errors")
	}
	_, ok = ErrorMessage(w, "email", "")
	eq(t, ok, true)

	// Source: BladeSessionTest::testSessionsAreCompiled (runtime)
	v, ok := Session(w, "status")
	eq(t, v, any("Saved"))
	eq(t, ok, true)
	if _, ok := Session(w, "nil"); ok {
		t.Error("a nil session value is present")
	}
	if _, ok := Session(w, "none"); ok {
		t.Error("a missing session value is present")
	}
	eq(t, Old(w, "name"), any("Taylor"))
	eq(t, Old(w, "missing", 1), any(1))
}

type fakeAuth struct {
	guards    map[string]bool
	abilities map[string]bool
}

func (a fakeAuth) Check(_ context.Context, g string) bool { return a.guards[g] }
func (a fakeAuth) Allows(_ context.Context, ab string, args ...any) bool {
	return a.abilities[ab] && (len(args) == 0 || args[0] != "deny")
}

// Source: BladeIfAuthStatementsTest::testIfStatementsAreCompiled (runtime)
// Source: BladeCanStatementsTest::testCanStatementsAreCompiled (runtime)
// Source: BladeCananyStatementsTest::testCananyStatementsAreCompiled (runtime)
func TestAuth(t *testing.T) {
	t.Cleanup(func() { defaultAuth.Store(nil) })
	w := NewWriter(context.Background())
	if Authenticated(w) || Authenticated(w, "web") || Can(w, "x") || CanAny(w, []string{"x"}) {
		t.Fatal("allowed without an Auth")
	}
	SetAuth(fakeAuth{guards: map[string]bool{"": true}})
	eq(t, Authenticated(w), true)
	eq(t, Authenticated(w, "api"), false)
	ctxAuth := fakeAuth{guards: map[string]bool{"admin": true}, abilities: map[string]bool{"edit": true}}
	w = NewWriter(WithAuth(context.Background(), ctxAuth))
	eq(t, Authenticated(w), false)
	eq(t, Authenticated(w, "web", "admin"), true)
	eq(t, Can(w, "edit"), true)
	eq(t, Can(w, "edit", "deny"), false)
	eq(t, Can(w, "delete"), false)
	eq(t, CanAny(w, []string{"delete", "edit"}), true)
	eq(t, CanAny(w, []string{"delete"}), false)
}

// Source: BladeEnvironmentStatementsTest::testEnvStatementsAreCompiled (runtime)
// Source: BladeEnvironmentStatementsTest::testProductionStatementsAreCompiled (runtime)
func TestEnvironment(t *testing.T) {
	t.Cleanup(func() { SetEnvironment(nil) })
	w := NewWriter(context.Background())
	t.Setenv("APP_ENV", "")
	eq(t, Environment(w), "production")
	t.Setenv("APP_ENV", "staging")
	eq(t, Env(w, "local", "staging"), true)
	SetEnvironment(func(context.Context) string { return "local" })
	eq(t, Env(w, "local"), true)
	eq(t, Env(w, "production"), false)
	SetEnvironment(nil)
	eq(t, Environment(w), "staging")
}

type service struct{ name string }

// Source: BladeInjectTest::testDependenciesAreCompiled (runtime)
func TestInject(t *testing.T) {
	t.Cleanup(func() { SetResolver(nil) })
	w := NewWriter(context.Background())
	if _, err := Inject[*service](w); !errors.Is(err, ErrNoResolver) {
		t.Fatalf("err = %v", err)
	}
	SetResolver(func(context.Context) container.Resolver { return nil })
	if _, err := Inject[*service](w); !errors.Is(err, ErrNoResolver) {
		t.Fatalf("err = %v", err)
	}
	c := container.New()
	container.Singleton(c, func(container.Resolver) (*service, error) { return &service{"metrics"}, nil })
	SetResolver(func(context.Context) container.Resolver { return c })
	s, err := Inject[*service](w)
	if err != nil || s.name != "metrics" {
		t.Fatalf("Inject = %v, %v", s, err)
	}
	if _, err := Inject[int](w); err == nil {
		t.Error("an unbound type resolves")
	}
}

type fakeFeatures map[string]any

func (f fakeFeatures) Value(_ context.Context, name string) (any, error) {
	if name == "broken" {
		return nil, errors.New("down")
	}
	v, ok := f[name]
	if !ok {
		return false, nil
	}
	return v, nil
}

func TestFeature(t *testing.T) {
	prev := defaultFeatures.Load()
	t.Cleanup(func() { defaultFeatures.Store(prev) })
	w := NewWriter(context.Background())

	defaultFeatures.Store(nil)
	if Feature(w, "on") {
		t.Error("a feature was active without a manager")
	}
	SetFeatures(fakeFeatures{"on": true, "off": false, "color": "blue", "limit": 10.0})
	for _, c := range []struct {
		got, want bool
		what      string
	}{
		{Feature(w, "on"), true, "on"},
		{Feature(w, "off"), false, "off"},
		{Feature(w, "missing"), false, "missing"},
		{Feature(w, "broken"), false, "an error"},
		{Feature(w, "color"), true, "a variant is active"},
		{Feature(w, "color", "blue"), true, "the variant"},
		{Feature(w, "color", "green"), false, "another variant"},
		{Feature(w, "limit", 10), true, "an int against a JSON number"},
		{Feature(w, "limit", 11), false, "another number"},
		{FeatureAny(w, []string{"off", "on"}), true, "any"},
		{FeatureAny(w, []string{"off", "missing"}), false, "none"},
	} {
		if c.got != c.want {
			t.Errorf("%s: got %v", c.what, c.got)
		}
	}
}
