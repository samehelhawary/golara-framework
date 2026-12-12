package container

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// Fixtures, mirroring the source test fixtures.

type IContract interface{ Name() string }

type Impl struct{ name string }

func (i *Impl) Name() string { return i.name }

type ImplTwo struct{}

func (*ImplTwo) Name() string { return "two" }

type Dependent struct{ Impl IContract }

type Nested struct{ Inner *Dependent }

type CycleA struct{}
type CycleB struct{}
type CycleC struct{}

func newImpl(name string) Factory[*Impl] {
	return func(Resolver) (*Impl, error) { return &Impl{name: name}, nil }
}

func mustSeal(t *testing.T, c *Container) {
	t.Helper()
	if err := c.Seal(); err != nil {
		t.Fatalf("Seal: %v", err)
	}
}

func expectPanic(t *testing.T, target error, fn func()) {
	t.Helper()
	defer func() {
		t.Helper()
		r := recover()
		if r == nil {
			t.Fatal("expected a panic")
		}
		if target == nil {
			return
		}
		err, ok := r.(error)
		if !ok || !errors.Is(err, target) {
			t.Fatalf("panic = %v, want %v", r, target)
		}
	}()
	fn()
}

func TestKey(t *testing.T) {
	if KeyOf[*Impl]() != KeyOf[*Impl]() {
		t.Error("keys of the same type differ")
	}
	if KeyOf[*Impl]() == KeyOf[Impl]() || KeyOf[IContract]() == KeyOf[*Impl]() {
		t.Error("keys of different types are equal")
	}
	if NamedKey[*Impl]("a") == KeyOf[*Impl]() || NamedKey[*Impl]("a") != NamedKey[*Impl]("a") {
		t.Error("named keys compare wrongly")
	}
	tests := map[string]Key{
		"*container.Impl":     KeyOf[*Impl](),
		"container.IContract": KeyOf[IContract](),
		"string[app.name]":    NamedKey[string]("app.name"),
		"<invalid key>":       {},
	}
	for want, k := range tests {
		if k.String() != want {
			t.Errorf("String() = %q, want %q", k.String(), want)
		}
	}
	if NamedKey[int]("x").Name() != "x" {
		t.Error("Name()")
	}
	if n := testing.AllocsPerRun(100, func() { _ = KeyOf[*Impl]() }); n != 0 {
		t.Errorf("KeyOf allocates %v times", n)
	}
}

func TestSingletonAndTransient(t *testing.T) {
	// Source: ContainerTest::testClosureResolution, testSharedClosureResolution, testContainerSingleton
	c := New()
	builds := 0
	Singleton(c, func(Resolver) (*Impl, error) { builds++; return &Impl{name: "s"}, nil })
	Bind(c, func(Resolver) (*Dependent, error) { return &Dependent{}, nil })

	a, b := MustMake[*Impl](c), MustMake[*Impl](c)
	if a != b || builds != 1 {
		t.Errorf("singleton not shared: same=%v builds=%d", a == b, builds)
	}
	if d1, d2 := MustMake[*Dependent](c), MustMake[*Dependent](c); d1 == d2 {
		t.Error("transient returned the same instance")
	}
	if !Resolved[*Impl](c) || Resolved[*Dependent](c) {
		t.Error("Resolved")
	}
}

func TestInstance(t *testing.T) {
	// Source: ContainerTest::testBindingAnInstanceReturnsTheInstance, testBindingAnInstanceAsShared
	c := New()
	v := &Impl{name: "inst"}
	Instance(c, v)
	if MustMake[*Impl](c) != v {
		t.Error("instance not returned")
	}
	Instance(c, 42)
	if MustMake[int](c) != 42 {
		t.Error("value instance")
	}
}

func TestNotBound(t *testing.T) {
	// Source: ContainerTest::testUnknownEntryThrowsException, testBindingResolutionExceptionMessage,
	// testBindingResolutionExceptionMessageIncludesBuildStack
	c := New()
	_, err := Make[*Impl](c)
	if !errors.Is(err, ErrNotBound) || !strings.Contains(err.Error(), "container.Impl") {
		t.Errorf("err = %v", err)
	}

	Bind(c, func(r Resolver) (*Nested, error) {
		d, err := Make[*Dependent](r)
		return &Nested{Inner: d}, err
	})
	Bind(c, func(r Resolver) (*Dependent, error) {
		i, err := Make[IContract](r)
		return &Dependent{Impl: i}, err
	})
	_, err = Make[*Nested](c)
	if !errors.Is(err, ErrNotBound) {
		t.Fatalf("err = %v", err)
	}
	want := "container.IContract (while building *container.Nested -> *container.Dependent)"
	if !strings.Contains(err.Error(), want) {
		t.Errorf("err = %q, want it to contain %q", err, want)
	}
	expectPanic(t, ErrNotBound, func() { MustMake[*Impl](c) })
}

func TestNestedDependencyResolution(t *testing.T) {
	// Source: ContainerTest::testNestedDependencyResolution, testAbstractToConcreteResolution
	c := New()
	Singleton(c, newImpl("x"))
	Alias[IContract, *Impl](c)
	Bind(c, func(r Resolver) (*Dependent, error) {
		i, err := Make[IContract](r)
		return &Dependent{Impl: i}, err
	})
	Bind(c, func(r Resolver) (*Nested, error) {
		d, err := Make[*Dependent](r)
		return &Nested{Inner: d}, err
	})
	n := MustMake[*Nested](c)
	if n.Inner.Impl.Name() != "x" {
		t.Errorf("got %q", n.Inner.Impl.Name())
	}
}

func TestFactoryErrorIsWrapped(t *testing.T) {
	boom := errors.New("boom")
	c := New()
	Bind(c, func(Resolver) (*Impl, error) { return nil, boom })
	Bind(c, func(r Resolver) (*Dependent, error) {
		i, err := Make[*Impl](r)
		return &Dependent{Impl: i}, err
	})
	_, err := Make[*Dependent](c)
	if !errors.Is(err, boom) {
		t.Fatalf("errors.Is lost the cause: %v", err)
	}
	if !strings.Contains(err.Error(), "building *container.Dependent") || !strings.Contains(err.Error(), "building *container.Impl") {
		t.Errorf("err = %q", err)
	}
}

func TestCycleDetection(t *testing.T) {
	// Source: ContainerTest::testContainerCanCatchCircularDependency
	c := New()
	Singleton(c, func(r Resolver) (*CycleA, error) { _, err := Make[*CycleB](r); return &CycleA{}, err })
	Singleton(c, func(r Resolver) (*CycleB, error) { _, err := Make[*CycleC](r); return &CycleB{}, err })
	Singleton(c, func(r Resolver) (*CycleC, error) { _, err := Make[*CycleA](r); return &CycleC{}, err })

	_, err := Make[*CycleA](c)
	if !errors.Is(err, ErrCycle) {
		t.Fatalf("err = %v", err)
	}
	want := "*container.CycleA -> *container.CycleB -> *container.CycleC -> *container.CycleA"
	if !strings.Contains(err.Error(), want) {
		t.Errorf("err = %q, want path %q", err, want)
	}
	if Resolved[*CycleA](c) {
		t.Error("failed singleton was cached")
	}

	self := New()
	Bind(self, func(r Resolver) (*CycleA, error) { _, err := Make[*CycleA](r); return nil, err })
	if _, err := Make[*CycleA](self); !errors.Is(err, ErrCycle) {
		t.Errorf("self cycle: %v", err)
	}
}

func TestBindingsCanBeOverridden(t *testing.T) {
	// Source: ContainerTest::testBindingsCanBeOverridden
	c := New()
	Bind(c, newImpl("a"))
	Bind(c, newImpl("b"))
	if MustMake[*Impl](c).name != "b" {
		t.Error("override did not win")
	}
	if len(c.Keys()) != 1 {
		t.Errorf("Keys = %v", c.Keys())
	}
}

func TestIfMissing(t *testing.T) {
	// Source: ContainerTest::testBindIfDoesntRegisterIfServiceAlreadyRegistered, testBindIfDoesRegisterIfServiceNotRegisteredYet,
	// testSingletonIfDoesntRegisterIfBindingAlreadyRegistered, testSingletonIfDoesRegisterIfBindingNotRegisteredYet, testScopedIf
	c := New()
	Bind(c, newImpl("first"))
	Bind(c, newImpl("second"), IfMissing())
	Singleton(c, newImpl("third"), IfMissing())
	Scoped(c, newImpl("fourth"), IfMissing())
	Instance(c, &Impl{name: "fifth"}, IfMissing())
	if MustMake[*Impl](c).name != "first" {
		t.Error("IfMissing overrode an existing binding")
	}
	Singleton(c, func(Resolver) (*ImplTwo, error) { return &ImplTwo{}, nil }, IfMissing())
	if !Has[*ImplTwo](c) {
		t.Error("IfMissing did not register a new binding")
	}
}

func TestNamedBindings(t *testing.T) {
	c := New()
	Singleton(c, newImpl("default"))
	Singleton(c, newImpl("redis"), Named("redis"))
	Instance(c, "Golara", Named("app.name"))
	if MustMake[*Impl](c).name != "default" || MustMakeNamed[*Impl](c, "redis").name != "redis" {
		t.Error("named and unnamed bindings mixed up")
	}
	if MustMakeNamed[string](c, "app.name") != "Golara" {
		t.Error("named instance")
	}
	if !HasNamed[*Impl](c, "redis") || HasNamed[*Impl](c, "memcached") {
		t.Error("HasNamed")
	}
	if _, err := MakeNamed[*Impl](c, "memcached"); !errors.Is(err, ErrNotBound) || !strings.Contains(err.Error(), "[memcached]") {
		t.Errorf("err = %v", err)
	}
	expectPanic(t, ErrNotBound, func() { MustMakeNamed[*Impl](c, "nope") })
}

func TestAliases(t *testing.T) {
	// Source: ContainerTest::testAliases, testResolvedResolvesAliasToBindingNameBeforeChecking, testGetAliasRecursive
	c := New()
	Singleton(c, newImpl("aliased"))
	Alias[IContract, *Impl](c)
	Alias[fmt.Stringer, *stringerImpl](c) // target bound later
	Instance(c, &stringerImpl{})

	i := MustMake[IContract](c)
	if i != IContract(MustMake[*Impl](c)) {
		t.Error("alias does not share the singleton")
	}
	if !Resolved[IContract](c) || !Has[IContract](c) {
		t.Error("Resolved/Has through an alias")
	}
	if MustMake[fmt.Stringer](c).String() != "stringer" {
		t.Error("alias registered before its target")
	}
	mustSeal(t, c)
	if MustMake[IContract](c).Name() != "aliased" {
		t.Error("alias after seal")
	}
}

type stringerImpl struct{}

func (*stringerImpl) String() string { return "stringer" }

func TestAliasMisuse(t *testing.T) {
	// Source: ContainerTest::testItThrowsExceptionWhenAbstractIsSameAsAlias,
	// testItThrowsExceptionOnCircularAliasReference, testItThrowsExceptionOnIndirectCircularAliasReference
	c := New()
	expectPanic(t, nil, func() { Alias[*Impl, *Impl](c) })
	expectPanic(t, nil, func() { Alias[fmt.Stringer, *Impl](c) }) // *Impl is not a Stringer

	Alias[IContract, any](c)
	expectPanic(t, nil, func() { Alias[any, IContract](c) })

	// An interface-typed implementation cannot be checked at registration:
	// a mismatch is reported when resolving.
	d := New()
	Instance[any](d, 42)
	Alias[IContract, any](d)
	if _, err := Make[IContract](d); !errors.Is(err, ErrTypeMismatch) {
		t.Errorf("err = %v", err)
	}
}

func TestAliasToMissingTargetFailsSeal(t *testing.T) {
	c := New()
	Alias[IContract, *Impl](c)
	err := c.Seal()
	if !errors.Is(err, ErrNotBound) || !strings.Contains(err.Error(), "target of alias container.IContract") {
		t.Errorf("Seal = %v", err)
	}
}

func TestExtend(t *testing.T) {
	// Source: ContainerExtendTest::testExtendedBindings, testMultipleExtends, testExtendCanBeCalledBeforeBind,
	// testExtendIsLazyInitialized
	c := New()
	calls := 0
	Extend(c, func(_ Resolver, v *Impl) (*Impl, error) { calls++; v.name += " foo"; return v, nil })
	Extend(c, func(_ Resolver, v *Impl) (*Impl, error) { v.name += " bar"; return v, nil })
	Bind(c, newImpl("base"))
	if calls != 0 {
		t.Error("extender ran before resolution")
	}
	if got := MustMake[*Impl](c).name; got != "base foo bar" {
		t.Errorf("got %q", got)
	}
	if MustMake[*Impl](c).name != "base foo bar" || calls != 2 {
		t.Error("transient extenders must run on each build")
	}

	// An extender can replace the value.
	Extend(c, func(_ Resolver, _ *Impl) (*Impl, error) { return &Impl{name: "replaced"}, nil })
	if MustMake[*Impl](c).name != "replaced" {
		t.Error("replacement")
	}
}

func TestExtendInstancesArePreserved(t *testing.T) {
	// Source: ContainerExtendTest::testExtendInstancesArePreserved
	c := New()
	Instance(c, &Impl{name: "inst"})
	Extend(c, func(_ Resolver, v *Impl) (*Impl, error) { v.name += "+1"; return v, nil })
	Extend(c, func(_ Resolver, v *Impl) (*Impl, error) { v.name += "+2"; return v, nil })
	if got := MustMake[*Impl](c).name; got != "inst+1+2" {
		t.Errorf("got %q", got)
	}

	// Extenders registered before Instance apply to it on registration.
	d := New()
	Extend(d, func(_ Resolver, v string) (string, error) { return v + "!", nil })
	Instance(d, "hi")
	if MustMake[string](d) != "hi!" {
		t.Error("pending extender not applied to instance")
	}

	// A resolved singleton is extended immediately; a failure panics.
	e := New()
	Singleton(e, newImpl("s"))
	_ = MustMake[*Impl](e)
	Extend(e, func(_ Resolver, v *Impl) (*Impl, error) { return &Impl{name: v.name + "!"}, nil })
	if MustMake[*Impl](e).name != "s!" {
		t.Error("resolved singleton not extended")
	}
	expectPanic(t, nil, func() {
		Extend(e, func(_ Resolver, v *Impl) (*Impl, error) { return nil, errors.New("nope") })
	})
}

func TestExtendError(t *testing.T) {
	c := New()
	boom := errors.New("boom")
	Bind(c, newImpl("x"))
	Extend(c, func(_ Resolver, v *Impl) (*Impl, error) { return nil, boom })
	if _, err := Make[*Impl](c); !errors.Is(err, boom) || !strings.Contains(err.Error(), "extending") {
		t.Errorf("err = %v", err)
	}
}

func TestForget(t *testing.T) {
	// Source: ContainerTest::testForgetInstanceForgetsInstance, testUnsetRemoveBoundInstances,
	// ContainerExtendTest::testUnsetExtend, ContainerTest::testContainerFlushFlushesAllBindingsAliasesAndResolvedInstances
	c := New()
	builds := 0
	Singleton(c, func(Resolver) (*Impl, error) { builds++; return &Impl{}, nil })
	Extend(c, func(_ Resolver, v *Impl) (*Impl, error) { return v, nil })
	_ = MustMake[*Impl](c)
	ForgetInstance[*Impl](c)
	if Resolved[*Impl](c) {
		t.Error("ForgetInstance kept the instance")
	}
	_ = MustMake[*Impl](c)
	if builds != 2 {
		t.Errorf("builds = %d", builds)
	}

	Instance(c, "x")
	ForgetInstance[string](c)
	ForgetInstance[float64](c) // unbound: no-op
	if Has[string](c) {
		t.Error("ForgetInstance should drop an Instance binding")
	}

	Forget[*Impl](c)
	if Has[*Impl](c) || len(c.extenders[KeyOf[*Impl]()]) != 0 {
		t.Error("Forget")
	}

	Bind(c, newImpl("x"))
	Tag[*Impl](c, "t")
	OnResolved(c, func(Resolver, *Impl) {})
	c.Flush()
	if len(c.Keys()) != 0 || Has[*Impl](c) || len(c.tags) != 0 || len(c.callbacks) != 0 {
		t.Error("Flush")
	}
}

func TestTags(t *testing.T) {
	// Source: ContainerTaggingTest::testContainerTags, testTaggedServicesAreLazyLoaded,
	// testLazyLoadedTaggedServicesCanBeLoopedOverMultipleTimes
	c := New()
	built := 0
	Singleton(c, func(Resolver) (*Impl, error) { built++; return &Impl{name: "one"}, nil })
	Singleton(c, func(Resolver) (*ImplTwo, error) { built++; return &ImplTwo{}, nil })
	Instance(c, "not a contract", Tags("reports"))
	Bind(c, newImpl("named"), Named("n"), Tags("reports"))
	Tag[*Impl](c, "reports", "foo")
	Tag[*ImplTwo](c, "reports")
	Tag[*Impl](c, "reports") // duplicates are ignored

	if built != 0 {
		t.Error("tagging built services")
	}
	got, err := Tagged[IContract](c, "reports")
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, s := range got {
		names = append(names, s.Name())
	}
	if strings.Join(names, ",") != "named,one,two" {
		t.Errorf("tagged = %v", names)
	}
	again, _ := Tagged[IContract](c, "reports")
	if len(again) != 3 || built != 2 {
		t.Errorf("second iteration: %d services, %d builds", len(again), built)
	}
	if foo, _ := Tagged[IContract](c, "foo"); len(foo) != 1 {
		t.Error("foo tag")
	}
	if none, err := Tagged[IContract](c, "missing"); err != nil || len(none) != 0 {
		t.Error("missing tag")
	}

	Bind(c, func(Resolver) (*Dependent, error) { return nil, errors.New("broken") })
	Tag[*Dependent](c, "broken")
	if _, err := Tagged[any](c, "broken"); err == nil {
		t.Error("Tagged should return build errors")
	}

	mustSeal(t, c)
	if sealed, _ := Tagged[IContract](c, "reports"); len(sealed) != 3 {
		t.Error("Tagged after seal")
	}
}

func TestOnResolved(t *testing.T) {
	// Source: ResolvingCallbackTest::testResolvingCallbacksAreCalledForSpecificAbstracts,
	// testResolvingCallbacksAreCalledForType, testResolvingCallbacksAreCalledForInterfaces,
	// testResolvingCallbacksAreCalledOnceForSingletonConcretes, testResolvingCallbacksShouldBeFiredWhenCalledWithAliases,
	// testGlobalResolvingCallbacksAreCalledOnceForImplementation
	c := New()
	var concrete, iface, global int
	OnResolved(c, func(_ Resolver, v *Impl) { concrete++; v.name += "!" })
	OnResolved(c, func(Resolver, IContract) { iface++ })
	var keys []string
	c.OnResolvedAny(func(k Key, _ any) { global++; keys = append(keys, k.String()) })

	Singleton(c, newImpl("s"))
	Alias[IContract, *Impl](c)
	Bind(c, func(Resolver) (*ImplTwo, error) { return &ImplTwo{}, nil })
	Instance(c, "instance")

	_ = MustMake[IContract](c)
	_ = MustMake[*Impl](c)
	if concrete != 1 || iface != 1 || MustMake[*Impl](c).name != "s!" {
		t.Errorf("singleton callbacks: concrete=%d iface=%d", concrete, iface)
	}
	_ = MustMake[*ImplTwo](c)
	_ = MustMake[*ImplTwo](c)
	if iface != 3 {
		t.Errorf("transient builds should each fire: iface=%d", iface)
	}
	_ = MustMake[string](c)
	if global != 3 || keys[0] != "*container.Impl" {
		t.Errorf("global = %d, keys = %v", global, keys)
	}
}

type Photo struct{ Disk IContract }
type Video struct{ Disk IContract }

func TestContextualBinding(t *testing.T) {
	// Source: ContextualBindingTest::testContainerCanInjectDifferentImplementationsDependingOnContext,
	// testContextualBindingDoesntOverrideNonContextualResolution, testContextualBindingWorksForMultipleClasses,
	// testContextuallyBoundInstancesAreNotUnnecessarilyRecreated
	c := New()
	Singleton(c, newImpl("default"))
	Alias[IContract, *Impl](c)
	Singleton(c, func(Resolver) (*ImplTwo, error) { return &ImplTwo{}, nil })
	When[*Photo, IContract](c, func(r Resolver) (IContract, error) { return Make[*ImplTwo](r) })

	Bind(c, func(r Resolver) (*Photo, error) {
		d, err := Make[IContract](For[*Photo](r))
		return &Photo{Disk: d}, err
	})
	Bind(c, func(r Resolver) (*Video, error) {
		d, err := Make[IContract](For[*Video](r))
		return &Video{Disk: d}, err
	})
	mustSeal(t, c)

	if got := MustMake[*Photo](c).Disk.Name(); got != "two" {
		t.Errorf("Photo got %q", got)
	}
	if got := MustMake[*Video](c).Disk.Name(); got != "default" {
		t.Errorf("Video got %q", got)
	}
	if MustMake[IContract](c).Name() != "default" {
		t.Error("contextual binding leaked into normal resolution")
	}
	if MustMake[*Photo](c).Disk != MustMake[*Photo](c).Disk {
		t.Error("contextual factory resolving a singleton should share it")
	}
}

func TestExtendContextualBinding(t *testing.T) {
	// Source: ContainerExtendTest::testExtendContextualBinding
	c := New()
	When[*Photo, string](c, func(Resolver) (string, error) { return "local", nil })
	Extend(c, func(_ Resolver, v string) (string, error) { return v + "+ext", nil })
	Bind(c, func(r Resolver) (*Photo, error) {
		s, err := Make[string](For[*Photo](r))
		return &Photo{Disk: &Impl{name: s}}, err
	})
	if got := MustMake[*Photo](c).Disk.Name(); got != "local+ext" {
		t.Errorf("got %q", got)
	}
}

func TestSealBuildsSingletonsEagerly(t *testing.T) {
	c := New()
	var eager, lazy int
	Singleton(c, func(Resolver) (*Impl, error) { eager++; return &Impl{}, nil })
	Singleton(c, func(Resolver) (*ImplTwo, error) { lazy++; return &ImplTwo{}, nil }, Lazy())
	mustSeal(t, c)
	if eager != 1 || lazy != 0 {
		t.Errorf("eager=%d lazy=%d", eager, lazy)
	}
	if !c.Sealed() || c.Seal() != nil {
		t.Error("Sealed / second Seal")
	}
	_ = MustMake[*ImplTwo](c)
	if lazy != 1 {
		t.Error("lazy singleton not built on first use")
	}
}

func TestSealFailsFast(t *testing.T) {
	c := New()
	boom := errors.New("boom")
	Singleton(c, func(r Resolver) (*Dependent, error) {
		i, err := Make[IContract](r)
		return &Dependent{Impl: i}, err
	})
	Singleton(c, func(Resolver) (*Impl, error) { return nil, boom })
	err := c.Seal()
	if !errors.Is(err, ErrNotBound) || !errors.Is(err, boom) {
		t.Errorf("Seal = %v", err)
	}
}

func TestRegistrationAfterSealPanics(t *testing.T) {
	c := New()
	mustSeal(t, c)
	for name, fn := range map[string]func(){
		"Bind":          func() { Bind(c, newImpl("x")) },
		"Singleton":     func() { Singleton(c, newImpl("x")) },
		"Scoped":        func() { Scoped(c, newImpl("x")) },
		"Instance":      func() { Instance(c, 1) },
		"Alias":         func() { Alias[IContract, *Impl](c) },
		"Extend":        func() { Extend(c, func(_ Resolver, v int) (int, error) { return v, nil }) },
		"When":          func() { When[*Photo, int](c, func(Resolver) (int, error) { return 1, nil }) },
		"OnResolved":    func() { OnResolved(c, func(Resolver, int) {}) },
		"OnResolvedAny": func() { c.OnResolvedAny(func(Key, any) {}) },
		"Tag":           func() { Tag[int](c, "t") },
		"Forget":        func() { Forget[int](c) },
		"ForgetInst":    func() { ForgetInstance[int](c) },
		"Flush":         c.Flush,
	} {
		t.Run(name, func(t *testing.T) { expectPanic(t, ErrSealed, fn) })
	}
}

func TestSingletonBuiltOnceUnderConcurrency(t *testing.T) {
	c := New()
	var builds atomic.Int32
	Singleton(c, func(Resolver) (*Impl, error) { builds.Add(1); return &Impl{}, nil })
	var wg sync.WaitGroup
	results := make([]*Impl, 100)
	for i := range 100 {
		wg.Go(func() { results[i] = MustMake[*Impl](c) })
	}
	wg.Wait()
	if builds.Load() != 1 {
		t.Errorf("builds = %d", builds.Load())
	}
	for _, r := range results {
		if r != results[0] {
			t.Fatal("goroutines got different instances")
		}
	}
}

func TestMakeFuncAndHas(t *testing.T) {
	// Source: ContainerTest::testContainerGetFactory, testBound, testContainerKnowsEntry
	c := New()
	Bind(c, newImpl("f"))
	f := MakeFunc[*Impl](c)
	a, _ := f()
	b, _ := f()
	if a == b || a.name != "f" {
		t.Error("MakeFunc")
	}
	if !Has[*Impl](c) || Has[*ImplTwo](c) || !c.Bound(KeyOf[*Impl]()) {
		t.Error("Has/Bound")
	}
}

func TestContextHelpers(t *testing.T) {
	c := New()
	Instance(c, "root")
	ctx := context.Background()
	if FromContext(ctx) != nil {
		t.Error("empty ctx should have no resolver")
	}
	if _, ok := ScopeFrom(ctx); ok {
		t.Error("ScopeFrom on empty ctx")
	}
	ctx = WithContainer(ctx, c)
	if FromContext(ctx) != Resolver(c) {
		t.Error("FromContext should return the container")
	}
	s := c.NewScope()
	ctx = WithScope(ctx, s)
	if FromContext(ctx) != Resolver(s) {
		t.Error("FromContext should prefer the scope")
	}
	if got, ok := ScopeFrom(ctx); !ok || got != s || got.Container() != c {
		t.Error("ScopeFrom")
	}
	if MustMake[string](FromContext(ctx)) != "root" {
		t.Error("resolving through ctx")
	}
}

func TestKindString(t *testing.T) {
	if kindScoped.String() != "scoped" || kindAlias.String() != "alias" {
		t.Error("kind names")
	}
}

func TestTypeMismatchThroughExtend(t *testing.T) {
	// An extender registered for an interface key receives the value as that
	// interface; a contextual value of another type fails cleanly.
	c := New()
	When[*Photo, any](c, func(Resolver) (any, error) { return 1, nil })
	Extend(c, func(_ Resolver, v any) (any, error) { return v, nil })
	Bind(c, func(r Resolver) (*Photo, error) {
		_, err := Make[any](For[*Photo](r))
		return &Photo{}, err
	})
	if _, err := Make[*Photo](c); err != nil {
		t.Errorf("err = %v", err)
	}
}
