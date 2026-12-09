package container_test

import (
	"context"
	"fmt"

	"github.com/samehelhawary/golara-framework/container"
)

type Greeter interface{ Greet() string }

type english struct{}

func (english) Greet() string { return "Hello" }

type french struct{}

func (french) Greet() string { return "Bonjour" }

type Welcome struct{ g Greeter }

type RequestID struct{ ID int }

func Example() {
	c := container.New()
	container.Singleton(c, func(container.Resolver) (english, error) { return english{}, nil })
	container.Alias[Greeter, english](c)
	container.Bind(c, func(r container.Resolver) (*Welcome, error) {
		g, err := container.Make[Greeter](r)
		return &Welcome{g: g}, err
	})
	if err := c.Seal(); err != nil {
		panic(err)
	}
	fmt.Println(container.MustMake[*Welcome](c).g.Greet())
	// Output: Hello
}

func ExampleWhen() {
	c := container.New()
	container.Instance[Greeter](c, english{})
	container.When[*Welcome, Greeter](c, func(container.Resolver) (Greeter, error) { return french{}, nil })
	container.Bind(c, func(r container.Resolver) (*Welcome, error) {
		g, err := container.Make[Greeter](container.For[*Welcome](r))
		return &Welcome{g: g}, err
	})
	fmt.Println(container.MustMake[*Welcome](c).g.Greet())
	fmt.Println(container.MustMake[Greeter](c).Greet())
	// Output:
	// Bonjour
	// Hello
}

func ExampleScope() {
	c := container.New()
	next := 0
	container.Scoped(c, func(container.Resolver) (*RequestID, error) {
		next++
		return &RequestID{ID: next}, nil
	})
	_ = c.Seal()

	for range 2 {
		scope := c.NewScope()
		ctx := container.WithScope(context.Background(), scope)
		r := container.FromContext(ctx)
		a := container.MustMake[*RequestID](r)
		b := container.MustMake[*RequestID](r)
		fmt.Println(a.ID, a == b)
		_ = scope.Close()
	}
	// Output:
	// 1 true
	// 2 true
}
