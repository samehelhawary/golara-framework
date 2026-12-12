package foundation

import (
	"context"
	stderrors "errors"
	"fmt"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/container"
)

// trace records the order of lifecycle events.
type trace struct{ events []string }

func (t *trace) add(e string) { t.events = append(t.events, e) }

func (t *trace) String() string { return strings.Join(t.events, ",") }

type orderedProvider struct {
	name string
	tr   *trace
}

func (p *orderedProvider) Register(context.Context, *App) error {
	p.tr.add("register:" + p.name)
	return nil
}

func (p *orderedProvider) Boot(context.Context, *App) error {
	p.tr.add("boot:" + p.name)
	return nil
}

type providerA struct{ orderedProvider }
type providerB struct{ orderedProvider }

func TestProviderOrderAndCallbacks(t *testing.T) {
	// Source: FoundationApplicationTest::testServiceProvidersAreCorrectlyRegistered,
	// testBootingCallbacks, testBootedCallbacks
	tr := &trace{}
	app := mustCreate(t, newBuilder(t).
		Booting(func(*App) error { tr.add("booting"); return nil }).
		Booted(func(*App) error { tr.add("booted"); return nil }).
		WithProviders(
			&providerA{orderedProvider{"a", tr}},
			&providerB{orderedProvider{"b", tr}},
		))
	want := "register:a,register:b,booting,boot:a,boot:b,booted"
	if tr.String() != want {
		t.Errorf("order = %s, want %s", tr, want)
	}
	if len(app.Providers()) != 2 || !app.ProviderIsLoaded(&providerA{}) {
		t.Error("providers not recorded")
	}

	// Booted after boot runs immediately.
	ran := false
	if err := app.Booted(func(*App) error { ran = true; return nil }); err != nil || !ran {
		t.Error("Booted after boot should run immediately")
	}
	if err := app.Register(context.Background(), &providerA{}); !stderrors.Is(err, ErrBooted) {
		t.Errorf("Register after boot = %v, want ErrBooted", err)
	}
}

func TestProviderRegisteredOncePerType(t *testing.T) {
	// Source: FoundationApplicationTest::testServiceProvidersAreCorrectlyRegistered
	tr := &trace{}
	mustCreate(t, newBuilder(t).WithProviders(
		&providerA{orderedProvider{"first", tr}},
		&providerA{orderedProvider{"second", tr}},
	))
	if tr.String() != "register:first,boot:first" {
		t.Errorf("events = %s", tr)
	}
}

func TestProviderFuncsAreDistinct(t *testing.T) {
	n := 0
	f1 := ProviderFunc(func(context.Context, *App) error { n++; return nil })
	f2 := ProviderFunc(func(context.Context, *App) error { n++; return nil })
	mustCreate(t, newBuilder(t).WithProviders(f1, f2))
	if n != 2 {
		t.Errorf("ran %d provider funcs, want 2", n)
	}
}

// nestedProvider registers another provider from its Register method, and
// adds callbacks from inside a provider.
type nestedProvider struct{ tr *trace }

func (p *nestedProvider) Register(ctx context.Context, app *App) error {
	p.tr.add("register:outer")
	if err := app.Booting(func(*App) error { p.tr.add("booting:outer"); return nil }); err != nil {
		return err
	}
	if err := app.Booted(func(*App) error { p.tr.add("booted:outer"); return nil }); err != nil {
		return err
	}
	return app.Register(ctx, &providerB{orderedProvider{"inner", p.tr}})
}

func TestNestedProviderRegistration(t *testing.T) {
	tr := &trace{}
	mustCreate(t, newBuilder(t).WithProviders(&nestedProvider{tr}))
	want := "register:outer,register:inner,booting:outer,boot:inner,booted:outer"
	if tr.String() != want {
		t.Errorf("order = %s, want %s", tr, want)
	}
}

// singletonProvider registers a singleton that boot resolves.
type singletonProvider struct{ built *int }

func (p *singletonProvider) Register(_ context.Context, app *App) error {
	container.Singleton(app.Container(), func(container.Resolver) (*service, error) {
		*p.built++
		return &service{}, nil
	})
	return nil
}

func (p *singletonProvider) Boot(_ context.Context, app *App) error {
	_, err := container.Make[*service](app.Container())
	return err
}

func TestSingletonsRegisteredByProvider(t *testing.T) {
	// Source: FoundationApplicationTest::testSingletonsAreCreatedWhenServiceProviderIsRegistered
	built := 0
	app := mustCreate(t, newBuilder(t).WithProviders(&singletonProvider{&built}))
	a := container.MustMake[*service](app.Container())
	b := container.MustMake[*service](app.Container())
	if a != b || built != 1 {
		t.Errorf("singleton built %d times, same=%v", built, a == b)
	}
}

// lazyProvider is a DeferredProvider whose singleton is lazy.
type lazyProvider struct {
	built *int
	skip  bool
}

func (p *lazyProvider) Register(_ context.Context, app *App) error {
	if p.skip {
		return nil
	}
	container.Singleton(app.Container(), func(container.Resolver) (*service, error) {
		*p.built++
		return &service{}, nil
	}, container.Lazy())
	return nil
}

func (p *lazyProvider) Provides() []container.Key {
	return []container.Key{container.KeyOf[*service]()}
}

func TestDeferredProviderIsLazy(t *testing.T) {
	// Source: FoundationApplicationTest::testDeferredServicesAreLazilyInitialized,
	// testDeferredServicesMarkedAsBound, testDeferredServicesAreSharedProperly
	built := 0
	app := mustCreate(t, newBuilder(t).WithProviders(&lazyProvider{built: &built}))
	if built != 0 {
		t.Fatalf("lazy service built at boot")
	}
	if !container.Has[*service](app.Container()) {
		t.Error("deferred service should be bound")
	}
	a := container.MustMake[*service](app.Container())
	b := container.MustMake[*service](app.Container())
	if built != 1 || a != b {
		t.Errorf("built=%d shared=%v", built, a == b)
	}
}

type bootFail struct{ err error }

func (p *bootFail) Register(context.Context, *App) error { return nil }
func (p *bootFail) Boot(context.Context, *App) error     { return p.err }

func TestBootErrorNamesProvider(t *testing.T) {
	_, err := newBuilder(t).WithProviders(&bootFail{err: stderrors.New("db down")}).Create()
	if err == nil || !strings.Contains(err.Error(), "*foundation.bootFail") || !strings.Contains(err.Error(), "db down") {
		t.Errorf("err = %v", err)
	}
}

// benchProvider registers two singletons and resolves one in Boot.
type benchProvider struct{ i int }

type benchSvcA struct{ n int }
type benchSvcB struct{ a *benchSvcA }

func (p benchProvider) Register(_ context.Context, app *App) error {
	name := fmt.Sprint(p.i)
	c := app.Container()
	container.Singleton(c, func(container.Resolver) (*benchSvcA, error) {
		return &benchSvcA{n: p.i}, nil
	}, container.Named(name))
	container.Singleton(c, func(r container.Resolver) (*benchSvcB, error) {
		a, err := container.MakeNamed[*benchSvcA](r, name)
		return &benchSvcB{a: a}, err
	}, container.Named(name))
	return nil
}

func (p benchProvider) Boot(_ context.Context, app *App) error {
	_, err := container.MakeNamed[*benchSvcA](app.Container(), fmt.Sprint(p.i))
	return err
}

// providerTypes gives each of the 20 benchmark providers its own type, so
// none is skipped as a duplicate.
type (
	bp0  struct{ benchProvider }
	bp1  struct{ benchProvider }
	bp2  struct{ benchProvider }
	bp3  struct{ benchProvider }
	bp4  struct{ benchProvider }
	bp5  struct{ benchProvider }
	bp6  struct{ benchProvider }
	bp7  struct{ benchProvider }
	bp8  struct{ benchProvider }
	bp9  struct{ benchProvider }
	bp10 struct{ benchProvider }
	bp11 struct{ benchProvider }
	bp12 struct{ benchProvider }
	bp13 struct{ benchProvider }
	bp14 struct{ benchProvider }
	bp15 struct{ benchProvider }
	bp16 struct{ benchProvider }
	bp17 struct{ benchProvider }
	bp18 struct{ benchProvider }
	bp19 struct{ benchProvider }
)

func twentyProviders() []Provider {
	return []Provider{
		bp0{benchProvider{0}}, bp1{benchProvider{1}}, bp2{benchProvider{2}}, bp3{benchProvider{3}},
		bp4{benchProvider{4}}, bp5{benchProvider{5}}, bp6{benchProvider{6}}, bp7{benchProvider{7}},
		bp8{benchProvider{8}}, bp9{benchProvider{9}}, bp10{benchProvider{10}}, bp11{benchProvider{11}},
		bp12{benchProvider{12}}, bp13{benchProvider{13}}, bp14{benchProvider{14}}, bp15{benchProvider{15}},
		bp16{benchProvider{16}}, bp17{benchProvider{17}}, bp18{benchProvider{18}}, bp19{benchProvider{19}},
	}
}

func TestTwentyProvidersBoot(t *testing.T) {
	app := mustCreate(t, newBuilder(t).WithProviders(twentyProviders()...))
	if len(app.Providers()) != 20 {
		t.Fatalf("providers = %d", len(app.Providers()))
	}
	b := container.MustMakeNamed[*benchSvcB](app.Container(), "19")
	if b.a.n != 19 {
		t.Errorf("wrong wiring: %d", b.a.n)
	}
}

// BenchmarkBoot20Providers measures Create with 20 providers that each
// register two singletons and boot. Phase 1 exit criterion: < 5 ms.
func BenchmarkBoot20Providers(b *testing.B) {
	b.ReportAllocs()
	base := b.TempDir()
	providers := twentyProviders()
	for b.Loop() {
		_, err := Configure(UseBasePath(base)).WithEnvLookup(noEnv).WithProviders(providers...).Create()
		if err != nil {
			b.Fatal(err)
		}
	}
}

func TestBootingAfterBootIsRefused(t *testing.T) {
	app := mustCreate(t, newBuilder(t))
	if err := app.Booting(func(*App) error { return nil }); !stderrors.Is(err, ErrBooted) {
		t.Errorf("Booting after boot = %v, want ErrBooted", err)
	}
}

func TestProviderGetsCreateContext(t *testing.T) {
	type key struct{}
	var got any
	_, err := newBuilder(t).WithProviders(ProviderFunc(func(ctx context.Context, _ *App) error {
		got = ctx.Value(key{})
		return nil
	})).CreateContext(context.WithValue(context.Background(), key{}, "v"))
	if err != nil {
		t.Fatal(err)
	}
	if got != "v" {
		t.Errorf("provider ctx value = %v, want the CreateContext value", got)
	}
}
