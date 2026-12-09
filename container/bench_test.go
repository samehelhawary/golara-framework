package container

import "testing"

type benchSvc struct{ n int }

func BenchmarkMakeSingleton(b *testing.B) {
	b.ReportAllocs()
	c := New()
	Singleton(c, func(Resolver) (*benchSvc, error) { return &benchSvc{n: 1}, nil })
	if err := c.Seal(); err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if _, err := Make[*benchSvc](c); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkMakeSingletonUnsealed(b *testing.B) {
	b.ReportAllocs()
	c := New()
	Singleton(c, func(Resolver) (*benchSvc, error) { return &benchSvc{n: 1}, nil })
	for b.Loop() {
		if _, err := Make[*benchSvc](c); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkMakeSingletonViaInterface(b *testing.B) {
	b.ReportAllocs()
	c := New()
	Singleton(c, func(Resolver) (*benchSvc, error) { return &benchSvc{n: 1}, nil })
	Alias[any, *benchSvc](c)
	if err := c.Seal(); err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if _, err := Make[any](c); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkMakeTransient(b *testing.B) {
	b.ReportAllocs()
	c := New()
	Bind(c, func(Resolver) (*benchSvc, error) { return &benchSvc{n: 1}, nil })
	if err := c.Seal(); err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if _, err := Make[*benchSvc](c); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkMakeScoped(b *testing.B) {
	b.ReportAllocs()
	c := New()
	Scoped(c, func(Resolver) (*benchSvc, error) { return &benchSvc{n: 1}, nil })
	if err := c.Seal(); err != nil {
		b.Fatal(err)
	}
	s := c.NewScope()
	defer s.Close()
	if _, err := Make[*benchSvc](s); err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if _, err := Make[*benchSvc](s); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkMakeParallel(b *testing.B) {
	b.ReportAllocs()
	c := New()
	Singleton(c, func(Resolver) (*benchSvc, error) { return &benchSvc{n: 1}, nil })
	if err := c.Seal(); err != nil {
		b.Fatal(err)
	}
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if _, err := Make[*benchSvc](c); err != nil {
				b.Error(err)
				return
			}
		}
	})
}
