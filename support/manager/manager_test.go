package manager

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
)

type driver struct {
	name   string
	cfg    map[string]any
	closed bool
	err    error
}

func (d *driver) Close() error { d.closed = true; return d.err }

func newSimple(def string) *Manager[*driver] {
	m := New[*driver](func() string { return def })
	m.Extend("foo", func(name string, cfg map[string]any) (*driver, error) { return &driver{name: name, cfg: cfg}, nil })
	m.Extend("bar", func(name string, cfg map[string]any) (*driver, error) { return &driver{name: name}, nil })
	return m
}

func TestDriverIsCached(t *testing.T) {
	m := newSimple("foo")
	a, err := m.Driver()
	if err != nil || a.name != "foo" {
		t.Fatalf("Driver() = %v, %v", a, err)
	}
	b, _ := m.Driver("foo")
	if a != b {
		t.Error("default and named lookups returned different instances")
	}
	c := m.MustDriver("bar")
	if c.name != "bar" || c == a {
		t.Error("bar driver wrong")
	}
	if len(m.Drivers()) != 2 {
		t.Errorf("Drivers() = %d, want 2", len(m.Drivers()))
	}
}

func TestDefaultDriver(t *testing.T) {
	// Source: ManagerTest::testDefaultDriverCannotBeNull
	m := New[*driver](nil)
	if _, err := m.Driver(); !errors.Is(err, ErrNoDefault) {
		t.Errorf("err = %v, want ErrNoDefault", err)
	}
	m2 := newSimple("foo")
	m2.SetDefault("bar")
	if d := m2.MustDriver(); d.name != "bar" || m2.DefaultName() != "bar" {
		t.Errorf("SetDefault not honored: %v", d.name)
	}
}

func TestUnsupportedDriver(t *testing.T) {
	m := newSimple("foo")
	_, err := m.Driver("nope")
	if !errors.Is(err, ErrDriverNotSupported) || err.Error() != "driver not supported: [nope]" {
		t.Errorf("err = %v", err)
	}
	defer func() {
		if recover() == nil {
			t.Error("MustDriver did not panic")
		}
	}()
	m.MustDriver("nope")
}

func TestFactoryErrorIsNotCached(t *testing.T) {
	m := New[*driver](nil)
	var calls int
	boom := errors.New("boom")
	m.Extend("x", func(string, map[string]any) (*driver, error) {
		calls++
		if calls == 1 {
			return nil, boom
		}
		return &driver{name: "x"}, nil
	})
	if _, err := m.Driver("x"); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if d, err := m.Driver("x"); err != nil || d.name != "x" {
		t.Fatalf("retry: %v %v", d, err)
	}
}

func TestInstanceMode(t *testing.T) {
	// Source: MultipleInstanceManagerTest::test_configurable_instances_can_be_resolved
	// and test_unresolvable_instances_throw_errors.
	configs := map[string]map[string]any{
		"foo":                       {"driver": "foo", "foo-option": "option-value"},
		"bar":                       {"driver": "bar", "bar-option": "option-value"},
		"mysql_database-connection": {"driver": "mysql_database-connection", "mysql_database-connection-option": "option-value"},
		"nodriver":                  {},
		"unknown":                   {"driver": "unknown"},
	}
	m := New[*driver](func() string { return "foo" }, WithConfig(func(name string) (string, map[string]any, bool) {
		c, ok := configs[name]
		if !ok {
			return "", nil, false
		}
		d, _ := c["driver"].(string)
		return d, c, true
	}))
	for _, drv := range []string{"foo", "bar", "mysql_database-connection"} {
		m.Extend(drv, func(name string, cfg map[string]any) (*driver, error) { return &driver{name: name, cfg: cfg}, nil })
	}

	foo := m.MustDriver("foo")
	if foo.cfg["foo-option"] != "option-value" {
		t.Errorf("foo cfg = %v", foo.cfg)
	}
	if m.MustDriver("bar").cfg["bar-option"] != "option-value" {
		t.Error("bar cfg wrong")
	}
	my := m.MustDriver("mysql_database-connection")
	if my.cfg["mysql_database-connection-option"] != "option-value" {
		t.Error("mysql cfg wrong")
	}
	if m.MustDriver("foo") != foo || m.MustDriver("mysql_database-connection") != my {
		t.Error("instances not cached")
	}

	tests := []struct {
		name string
		want error
	}{
		{"missing", ErrInstanceNotDefined},
		{"nodriver", ErrDriverNotSupported},
		{"unknown", ErrDriverNotSupported},
	}
	for _, tt := range tests {
		if _, err := m.Driver(tt.name); !errors.Is(err, tt.want) {
			t.Errorf("Driver(%q) err = %v, want %v", tt.name, err, tt.want)
		}
	}
}

func TestForget(t *testing.T) {
	m := newSimple("foo")
	a := m.MustDriver()
	b := m.MustDriver("bar")
	m.Forget()
	if m.MustDriver() == a {
		t.Error("default not forgotten")
	}
	if m.MustDriver("bar") != b {
		t.Error("bar should still be cached")
	}
	m.Forget("bar")
	if m.MustDriver("bar") == b {
		t.Error("bar not forgotten")
	}
}

func TestClose(t *testing.T) {
	m := New[*driver](nil)
	boom := errors.New("boom")
	m.Extend("ok", func(string, map[string]any) (*driver, error) { return &driver{}, nil })
	m.Extend("bad", func(string, map[string]any) (*driver, error) { return &driver{err: boom}, nil })
	ok, bad := m.MustDriver("ok"), m.MustDriver("bad")
	err := m.Close()
	if !ok.closed || !bad.closed {
		t.Error("drivers not closed")
	}
	if !errors.Is(err, boom) {
		t.Errorf("err = %v, want boom", err)
	}
	if len(m.Drivers()) != 0 {
		t.Error("cache not emptied")
	}
	if m.MustDriver("ok") == ok {
		t.Error("driver not rebuilt after Close")
	}
}

func TestCloseSkipsNonClosers(t *testing.T) {
	m := New[string](nil)
	m.Extend("s", func(string, map[string]any) (string, error) { return "v", nil })
	_ = m.MustDriver("s")
	if err := m.Close(); err != nil {
		t.Errorf("Close = %v", err)
	}
}

func TestConcurrentBuildOnce(t *testing.T) {
	m := New[*driver](func() string { return "slow" })
	var calls atomic.Int32
	release := make(chan struct{})
	m.Extend("slow", func(name string, _ map[string]any) (*driver, error) {
		calls.Add(1)
		<-release
		return &driver{name: name}, nil
	})
	var wg sync.WaitGroup
	results := make([]*driver, 100)
	for i := range results {
		wg.Go(func() { results[i] = m.MustDriver() })
	}
	close(release)
	wg.Wait()
	if calls.Load() != 1 {
		t.Errorf("factory called %d times, want 1", calls.Load())
	}
	for _, r := range results {
		if r != results[0] {
			t.Fatal("goroutines got different instances")
		}
	}
}

func BenchmarkDriverCached(b *testing.B) {
	b.ReportAllocs()
	m := newSimple("foo")
	_ = m.MustDriver()
	for b.Loop() {
		_, _ = m.Driver("foo")
	}
}

func BenchmarkDriverDefault(b *testing.B) {
	b.ReportAllocs()
	m := newSimple("foo")
	_ = m.MustDriver()
	for b.Loop() {
		_, _ = m.Driver()
	}
}
