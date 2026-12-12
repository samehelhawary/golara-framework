package container

import (
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

type closer struct {
	name string
	log  *[]string
	err  error
}

func (c *closer) Close() error {
	*c.log = append(*c.log, c.name)
	return c.err
}

type closerA struct{ closer }
type closerB struct{ closer }

func TestScopedResolution(t *testing.T) {
	// Source: ContainerTest::testScopedClosureResolution, testScopedClosureResets,
	// testScopedConcreteResolutionResets, testScopedDoesNotRegisterDuplicateScopedInstances
	c := New()
	builds := 0
	Scoped(c, func(Resolver) (*Impl, error) { builds++; return &Impl{}, nil })
	mustSeal(t, c)

	if _, err := Make[*Impl](c); !errors.Is(err, ErrNoScope) {
		t.Errorf("root resolution: %v", err)
	}

	s1, s2 := c.NewScope(), c.NewScope()
	a, b := MustMake[*Impl](s1), MustMake[*Impl](s1)
	if a != b {
		t.Error("scoped not shared within a scope")
	}
	if MustMake[*Impl](s2) == a {
		t.Error("scoped shared across scopes")
	}
	if builds != 2 {
		t.Errorf("builds = %d", builds)
	}
}

func TestScopeResolvesSingletonsAndTransients(t *testing.T) {
	c := New()
	Singleton(c, newImpl("single"))
	Bind(c, func(r Resolver) (*Dependent, error) {
		i, err := Make[*Impl](r)
		return &Dependent{Impl: i}, err
	})
	Scoped(c, func(r Resolver) (*Nested, error) {
		d, err := Make[*Dependent](r)
		return &Nested{Inner: d}, err
	})
	mustSeal(t, c)
	s := c.NewScope()
	if MustMake[*Impl](s) != MustMake[*Impl](c) {
		t.Error("scope should return the container singleton")
	}
	if MustMake[*Nested](s).Inner.Impl.Name() != "single" {
		t.Error("scoped dependency chain")
	}
}

func TestTransientInScopeSeesScopedDeps(t *testing.T) {
	c := New()
	Scoped(c, newImpl("req"))
	Bind(c, func(r Resolver) (*Dependent, error) {
		i, err := Make[*Impl](r)
		return &Dependent{Impl: i}, err
	})
	s := c.NewScope()
	d1, d2 := MustMake[*Dependent](s), MustMake[*Dependent](s)
	if d1 == d2 || d1.Impl != d2.Impl {
		t.Error("transient built in a scope should share the scoped dependency")
	}
}

func TestSingletonCannotCaptureScoped(t *testing.T) {
	c := New()
	Scoped(c, newImpl("req"))
	Singleton(c, func(r Resolver) (*Dependent, error) {
		i, err := Make[*Impl](r)
		return &Dependent{Impl: i}, err
	}, Lazy())
	mustSeal(t, c)
	if _, err := Make[*Dependent](c.NewScope()); !errors.Is(err, ErrNoScope) {
		t.Errorf("err = %v", err)
	}
}

func TestScopeClose(t *testing.T) {
	c := New()
	var log []string
	errA := errors.New("a failed")
	errB := errors.New("b failed")
	Scoped(c, func(Resolver) (*closerA, error) { return &closerA{closer{"a", &log, errA}}, nil })
	Scoped(c, func(r Resolver) (*closerB, error) {
		if _, err := Make[*closerA](r); err != nil {
			return nil, err
		}
		return &closerB{closer{"b", &log, errB}}, nil
	})
	Scoped(c, newImpl("not a closer"))
	s := c.NewScope()
	_ = MustMake[*closerB](s) // creates a, then b
	_ = MustMake[*Impl](s)

	err := s.Close()
	if strings.Join(log, ",") != "b,a" {
		t.Errorf("close order = %v, want reverse creation order", log)
	}
	if !errors.Is(err, errA) || !errors.Is(err, errB) {
		t.Errorf("Close = %v, want both errors joined", err)
	}
	if s.Close() != nil || len(log) != 2 {
		t.Error("second Close should do nothing")
	}
	if _, err := Make[*closerA](s); !errors.Is(err, ErrScopeClosed) {
		t.Errorf("resolve after Close: %v", err)
	}
}

func TestScopedBuildError(t *testing.T) {
	c := New()
	boom := errors.New("boom")
	calls := 0
	Scoped(c, func(Resolver) (*Impl, error) {
		calls++
		if calls == 1 {
			return nil, boom
		}
		return &Impl{}, nil
	})
	s := c.NewScope()
	if _, err := Make[*Impl](s); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if _, err := Make[*Impl](s); err != nil {
		t.Errorf("a failed build must not be cached: %v", err)
	}
}

func TestScopeConcurrency(t *testing.T) {
	c := New()
	var builds atomic.Int32
	Scoped(c, func(Resolver) (*Impl, error) { builds.Add(1); return &Impl{}, nil })
	mustSeal(t, c)
	s := c.NewScope()
	var wg sync.WaitGroup
	results := make([]*Impl, 100)
	for i := range 100 {
		wg.Go(func() { results[i] = MustMake[*Impl](s) })
	}
	wg.Wait()
	if builds.Load() != 1 {
		t.Errorf("builds = %d", builds.Load())
	}
	for _, r := range results {
		if r != results[0] {
			t.Fatal("different instances in one scope")
		}
	}
}
