package gate

import (
	"context"
)

// PolicyHandler answers the abilities of a policy. `golara gen policies`
// writes it for every policy type, a switch over the abilities instead
// of the source framework's method lookup by name:
//
//	func (p PostPolicy) GateCall(ctx context.Context, user any, ability string, args []any) (gate.Response, error) {
//		switch ability {
//		case "update":
//			…
//			return gate.When(p.Update(ctx, u, post)), nil
//		}
//		return gate.Response{}, nil
//	}
//
// A policy method's ability is its name with a lower-case first letter,
// and also the dashed form ("forceDelete" and "force-delete").
type PolicyHandler interface {
	// GateHas reports whether the policy has a method for ability. When
	// it does not, the check falls back to the ability defined on the
	// gate.
	GateHas(ability string) bool
	// GateBefore runs the policy's Before method, if any, before every
	// method; a decided response is the result.
	GateBefore(ctx context.Context, user any, ability string, args []any) (Response, error)
	// GateCall runs the method for ability. It returns the zero Response
	// for a guest unless the method allows guests.
	GateCall(ctx context.Context, user any, ability string, args []any) (Response, error)
}

// Policy registers p as the policy for checks whose first argument is an
// M (or Type[M]()), the source's Gate::policy. M may be an interface:
// policies of concrete types are tried first, then those of interfaces,
// in the order they were registered. Registering M again replaces its
// policy.
func Policy[M any](g *Gate, p PolicyHandler) *Gate {
	name := typeName[M]()
	e := policyEntry{
		name:    name,
		iface:   any(*new(M)) == nil,
		handler: p,
		match: func(v any) bool {
			switch t := v.(type) {
			case M, typeOf[M]:
				return true
			case typeEntry:
				return t.name == name
			}
			return false
		},
	}
	g.reg.mu.Lock()
	defer g.reg.mu.Unlock()
	for i := range g.reg.policies {
		if g.reg.policies[i].name == e.name {
			g.reg.policies[i] = e
			return g
		}
	}
	g.reg.policies = append(g.reg.policies, e)
	return g
}

// PolicyFor returns the policy for v, an instance of a type with a
// policy or a Type value.
func (g *Gate) PolicyFor(v any) (PolicyHandler, bool) {
	if v == nil {
		return nil, false
	}
	g.reg.mu.RLock()
	defer g.reg.mu.RUnlock()
	for _, iface := range []bool{false, true} {
		for _, e := range g.reg.policies {
			if e.iface == iface && e.match(v) {
				return e.handler, true
			}
		}
	}
	return nil, false
}

// Policies returns the names of the types with a policy, in registration
// order ("models.Post", "*models.Post" both read "models.Post").
func (g *Gate) Policies() []string {
	g.reg.mu.RLock()
	defer g.reg.mu.RUnlock()
	names := make([]string, len(g.reg.policies))
	for i, e := range g.reg.policies {
		names[i] = e.name
	}
	return names
}

// typeByName returns the Type value of the type with a policy named
// name, for the "can" middleware's can:create,models.Post.
func (g *Gate) typeByName(name string) (any, bool) {
	g.reg.mu.RLock()
	defer g.reg.mu.RUnlock()
	for _, e := range g.reg.policies {
		if e.name == name {
			return typeEntry{name}, true
		}
	}
	return nil, false
}

// typeEntry is a Type value found by name: it matches the policy of that
// name only.
type typeEntry struct{ name string }

func (t typeEntry) gateType() string { return t.name }

// Arg returns args[i] as an A: the zero A for a nil argument, false when
// it is missing or of another type. Generated policy code uses it.
func Arg[A any](args []any, i int) (A, bool) {
	var zero A
	if i >= len(args) {
		return zero, false
	}
	if args[i] == nil {
		return zero, true
	}
	a, ok := args[i].(A)
	return a, ok
}

// AsUser returns user as a U: the zero U for a guest, false when user is
// of another type. A user that wraps a model (a Strata model that does
// not implement auth.Authenticatable itself is wrapped by its user
// provider) is also matched by its model, so policies take the user model
// as the source framework's do. Generated policy code uses it.
func AsUser[U any](user any) (U, bool) {
	if user == nil {
		var zero U
		return zero, true
	}
	if u, ok := user.(U); ok {
		return u, true
	}
	if w, ok := user.(interface{ AuthModel() any }); ok {
		u, ok := w.AuthModel().(U)
		return u, ok
	}
	var zero U
	return zero, false
}

// Func adapts a typed ability callback that takes no arguments:
//
//	g.Define("view-dashboard", gate.Func(func(ctx context.Context, u *User) gate.Response {
//		return gate.When(u.IsAdmin)
//	}))
//
// A user of another type does not decide. A guest gets the zero U, when
// the ability allows guests.
func Func[U any](fn func(ctx context.Context, u U) Response) Callback {
	return func(ctx context.Context, user any, _ []any) (Response, error) {
		u, ok := AsUser[U](user)
		if !ok {
			return Response{}, nil
		}
		return fn(ctx, u), nil
	}
}

// Func1 adapts a typed callback taking the check's first argument. A
// missing argument or one of another type does not decide.
func Func1[U, A any](fn func(ctx context.Context, u U, a A) Response) Callback {
	return func(ctx context.Context, user any, args []any) (Response, error) {
		u, ok := AsUser[U](user)
		if !ok {
			return Response{}, nil
		}
		a, ok := Arg[A](args, 0)
		if !ok {
			return Response{}, nil
		}
		return fn(ctx, u, a), nil
	}
}

// Func2 adapts a typed callback taking the check's first two arguments.
func Func2[U, A, B any](fn func(ctx context.Context, u U, a A, b B) Response) Callback {
	return func(ctx context.Context, user any, args []any) (Response, error) {
		u, ok := AsUser[U](user)
		if !ok {
			return Response{}, nil
		}
		a, okA := Arg[A](args, 0)
		b, okB := Arg[B](args, 1)
		if !okA || !okB {
			return Response{}, nil
		}
		return fn(ctx, u, a, b), nil
	}
}
