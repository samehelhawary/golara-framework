package gate

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/events"
)

// Callback decides an ability. user is the current user, nil for a guest
// (a callback is called for guests only when defined with AllowGuests);
// args are the arguments of the check. Returning an *AuthorizationError
// denies with its response, as a thrown AuthorizationException does in
// the source framework; any other error fails the check.
type Callback func(ctx context.Context, user any, args []any) (Response, error)

// BeforeFunc runs before every check. A decided response is the result
// of the check; the zero Response lets the check go on.
type BeforeFunc func(ctx context.Context, user any, ability string, args []any) (Response, error)

// AfterFunc runs after every check with its result. Its response is used
// only when the check is still undecided.
type AfterFunc func(ctx context.Context, user any, ability string, result Response, args []any) (Response, error)

// UserResolver returns the current user, nil for a guest.
type UserResolver func(ctx context.Context) (any, error)

// Option configures a definition or an on-demand check.
type Option func(*options)

type options struct {
	guests  bool
	message string
	code    string
}

// AllowGuests makes a callback, hook or condition run for guests (with a
// nil user). The source framework reads this from a nullable user type
// or a null default; without it guests are skipped.
func AllowGuests() Option { return func(o *options) { o.guests = true } }

// Message sets the message of the response AllowIf and DenyIf build from
// a boolean condition.
func Message(message string) Option { return func(o *options) { o.message = message } }

// Code sets the code of the response AllowIf and DenyIf build from a
// boolean condition.
func Code(code string) Option { return func(o *options) { o.code = code } }

func buildOptions(opts []Option) options {
	var o options
	for _, fn := range opts {
		fn(&o)
	}
	return o
}

type ability struct {
	fn     Callback
	guests bool
}

type hook[F any] struct {
	fn     F
	guests bool
}

type policyEntry struct {
	name    string // the type's name, "models.Post"
	match   func(v any) bool
	iface   bool
	handler PolicyHandler
}

// registry holds the definitions a gate and its ForUser copies share.
type registry struct {
	mu        sync.RWMutex
	abilities map[string]ability
	policies  []policyEntry
	before    []hook[BeforeFunc]
	after     []hook[AfterFunc]
	resolve   UserResolver
	report    func(ctx context.Context, err error)
	events    *events.Dispatcher
}

// Gate authorizes abilities, the port of the source framework's
// Access\Gate. Define abilities and register policies at boot; checks are
// safe for concurrent use.
type Gate struct {
	reg    *registry
	fixed  bool // ForUser: user is the user of every check
	user   any
	denial *Response
}

// New returns a gate with no abilities whose users are all guests until
// ResolveUsersUsing installs a resolver.
func New() *Gate {
	return &Gate{reg: &registry{abilities: map[string]ability{}}}
}

// ResolveUsersUsing sets how the gate finds the current user. The
// application points it at the authentication guard.
func (g *Gate) ResolveUsersUsing(fn UserResolver) *Gate {
	g.reg.mu.Lock()
	g.reg.resolve = fn
	g.reg.mu.Unlock()
	return g
}

// ReportErrorsUsing sets where the boolean checks (Allows, Check, Any…)
// send errors other than authorization errors, which they can only
// report as a denial.
func (g *Gate) ReportErrorsUsing(fn func(ctx context.Context, err error)) *Gate {
	g.reg.mu.Lock()
	g.reg.report = fn
	g.reg.mu.Unlock()
	return g
}

// UseEvents sets the dispatcher Evaluated is sent to; without one
// the dispatcher in the context, else the default one, is used.
func (g *Gate) UseEvents(d *events.Dispatcher) *Gate {
	g.reg.mu.Lock()
	g.reg.events = d
	g.reg.mu.Unlock()
	return g
}

// Define defines an ability. A later definition replaces an earlier one.
func (g *Gate) Define(name string, fn Callback, opts ...Option) *Gate {
	o := buildOptions(opts)
	g.reg.mu.Lock()
	g.reg.abilities[name] = ability{fn: fn, guests: o.guests}
	g.reg.mu.Unlock()
	return g
}

// DefineMethod defines an ability answered by a method of a policy (the
// source's "Class@method" callback): the policy's before hook runs
// first, with the ability's name.
func (g *Gate) DefineMethod(name string, p PolicyHandler, method string) *Gate {
	return g.Define(name, func(ctx context.Context, user any, args []any) (Response, error) {
		r, err := p.GateBefore(ctx, user, name, args)
		if err != nil || r.decided {
			return r, err
		}
		return p.GateCall(ctx, user, method, args)
	}, AllowGuests()) // the policy method decides whether guests may call it
}

// DefaultResourceAbilities returns the abilities Resource defines when
// given none, ability to policy method. It is a new map on every call.
func DefaultResourceAbilities() map[string]string { return maps.Clone(defaultResourceAbilities) }

var defaultResourceAbilities = map[string]string{
	"viewAny": "viewAny",
	"view":    "view",
	"create":  "create",
	"update":  "update",
	"delete":  "delete",
}

// Resource defines name.<ability> for every ability, answered by the
// policy method it maps to (DefaultResourceAbilities when nil).
func (g *Gate) Resource(name string, p PolicyHandler, abilities map[string]string) *Gate {
	if len(abilities) == 0 {
		abilities = defaultResourceAbilities
	}
	for _, a := range slices.Sorted(mapKeys(abilities)) {
		g.DefineMethod(name+"."+a, p, abilities[a])
	}
	return g
}

func mapKeys(m map[string]string) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// Has reports whether every ability is defined; true for none.
func (g *Gate) Has(abilities ...string) bool {
	g.reg.mu.RLock()
	defer g.reg.mu.RUnlock()
	for _, a := range abilities {
		if _, ok := g.reg.abilities[a]; !ok {
			return false
		}
	}
	return true
}

// Abilities returns the names of the defined abilities, sorted.
func (g *Gate) Abilities() []string {
	g.reg.mu.RLock()
	defer g.reg.mu.RUnlock()
	names := make([]string, 0, len(g.reg.abilities))
	for n := range g.reg.abilities {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

// Before registers a hook run before every check.
func (g *Gate) Before(fn BeforeFunc, opts ...Option) *Gate {
	o := buildOptions(opts)
	g.reg.mu.Lock()
	g.reg.before = append(g.reg.before, hook[BeforeFunc]{fn, o.guests})
	g.reg.mu.Unlock()
	return g
}

// After registers a hook run after every check.
func (g *Gate) After(fn AfterFunc, opts ...Option) *Gate {
	o := buildOptions(opts)
	g.reg.mu.Lock()
	g.reg.after = append(g.reg.after, hook[AfterFunc]{fn, o.guests})
	g.reg.mu.Unlock()
	return g
}

// DefaultDenialResponse sets the response of a check that ends
// undecided or with a plain false (Deny() by default).
func (g *Gate) DefaultDenialResponse(r Response) *Gate {
	g.denial = &r
	return g
}

// ForUser returns a gate that checks abilities for user (nil for a
// guest). It shares the definitions of g and keeps its default denial
// response.
func (g *Gate) ForUser(user any) *Gate {
	return &Gate{reg: g.reg, fixed: true, user: user, denial: g.denial}
}

// User returns the user checks run for, nil for a guest.
func (g *Gate) User(ctx context.Context) (any, error) {
	if g.fixed {
		return g.user, nil
	}
	g.reg.mu.RLock()
	resolve := g.reg.resolve
	g.reg.mu.RUnlock()
	if resolve == nil {
		return nil, nil
	}
	return resolve(ctx)
}

// Allows reports whether the current user has ability for args. An
// error other than an authorization error is reported and denies.
func (g *Gate) Allows(ctx context.Context, ability string, args ...any) bool {
	r, err := g.Inspect(ctx, ability, args...)
	if err != nil {
		g.reportError(ctx, err)
		return false
	}
	return r.Allowed()
}

// Denies reports whether the current user lacks ability for args.
func (g *Gate) Denies(ctx context.Context, ability string, args ...any) bool {
	return !g.Allows(ctx, ability, args...)
}

// Check reports whether the current user has every one of abilities.
func (g *Gate) Check(ctx context.Context, abilities []string, args ...any) bool {
	for _, a := range abilities {
		if !g.Allows(ctx, a, args...) {
			return false
		}
	}
	return true
}

// Any reports whether the current user has any of abilities.
func (g *Gate) Any(ctx context.Context, abilities []string, args ...any) bool {
	return slices.ContainsFunc(abilities, func(a string) bool { return g.Allows(ctx, a, args...) })
}

// None reports whether the current user has none of abilities.
func (g *Gate) None(ctx context.Context, abilities []string, args ...any) bool {
	return !g.Any(ctx, abilities, args...)
}

// Authorize returns an *AuthorizationError when the current user lacks
// ability for args.
func (g *Gate) Authorize(ctx context.Context, ability string, args ...any) error {
	r, err := g.Inspect(ctx, ability, args...)
	if err != nil {
		return err
	}
	return r.Authorize()
}

// Inspect returns the decided response for ability: an undecided or
// plain false result becomes the default denial response. The error is
// only ever one other than an authorization error.
func (g *Gate) Inspect(ctx context.Context, ability string, args ...any) (Response, error) {
	r, err := g.Raw(ctx, ability, args...)
	if err != nil {
		if ae, ok := errors.AsType[*AuthorizationError](err); ok {
			return ae.toResponse(), nil
		}
		return Response{}, err
	}
	return g.decide(r), nil
}

func (g *Gate) decide(r Response) Response {
	switch {
	case r.decided && !r.plain:
		return r
	case r.Allowed():
		return Allow()
	case g.denial != nil:
		return *g.denial
	default:
		return Deny()
	}
}

// Raw runs the check and returns its result as the callbacks gave it,
// the zero Response when nothing decided.
func (g *Gate) Raw(ctx context.Context, ability string, args ...any) (Response, error) {
	user, err := g.User(ctx)
	if err != nil {
		return Response{}, err
	}
	g.reg.mu.RLock()
	before, after := g.reg.before, g.reg.after
	g.reg.mu.RUnlock()

	var r Response
	for _, h := range before {
		if user == nil && !h.guests {
			continue
		}
		if r, err = h.fn(ctx, user, ability, args); err != nil {
			return Response{}, err
		}
		if r.decided {
			break
		}
	}
	if !r.decided {
		if r, err = g.callAuth(ctx, user, ability, args); err != nil {
			return Response{}, err
		}
	}
	for _, h := range after {
		if user == nil && !h.guests {
			continue
		}
		ar, err := h.fn(ctx, user, ability, r, args)
		if err != nil {
			return Response{}, err
		}
		if !r.decided {
			r = ar
		}
	}
	return r, g.dispatchEvaluated(ctx, user, ability, args, r)
}

func (g *Gate) callAuth(ctx context.Context, user any, name string, args []any) (Response, error) {
	if len(args) > 0 {
		if p, ok := g.PolicyFor(args[0]); ok && p.GateHas(name) {
			r, err := p.GateBefore(ctx, user, name, args)
			if err != nil || r.decided {
				return r, err
			}
			margs := args
			if _, isType := args[0].(typeMarker); isType {
				// The type tells which policy; the method does not get it.
				margs = args[1:]
			}
			return p.GateCall(ctx, user, name, margs)
		}
	}
	g.reg.mu.RLock()
	a, ok := g.reg.abilities[name]
	g.reg.mu.RUnlock()
	if !ok || (user == nil && !a.guests) {
		return Response{}, nil
	}
	return a.fn(ctx, user, args)
}

func (g *Gate) dispatchEvaluated(ctx context.Context, user any, ability string, args []any, r Response) error {
	g.reg.mu.RLock()
	d := g.reg.events
	g.reg.mu.RUnlock()
	if d == nil {
		d = events.From(ctx)
	}
	if !events.Listening[Evaluated](d) {
		return nil
	}
	return events.DispatchTo(ctx, d, Evaluated{User: user, Ability: ability, Result: r, Arguments: args})
}

func (g *Gate) reportError(ctx context.Context, err error) {
	g.reg.mu.RLock()
	report := g.reg.report
	g.reg.mu.RUnlock()
	if report != nil {
		report(ctx, err)
	}
}

// AllowIf authorizes on demand: it returns an *AuthorizationError unless
// cond holds. cond is a bool, a Response, a Callback, or a
// func(ctx, user) bool or func(ctx, user) Response called with the
// current user (for guests only with AllowGuests; a guest otherwise
// fails). Message and Code shape the response built from a boolean.
func (g *Gate) AllowIf(ctx context.Context, cond any, opts ...Option) (Response, error) {
	return g.onDemand(ctx, cond, true, opts)
}

// DenyIf is AllowIf reversed: it fails when cond holds.
func (g *Gate) DenyIf(ctx context.Context, cond any, opts ...Option) (Response, error) {
	return g.onDemand(ctx, cond, false, opts)
}

func (g *Gate) onDemand(ctx context.Context, cond any, allowWhen bool, opts []Option) (Response, error) {
	o := buildOptions(opts)
	fromBool := func(b bool) Response {
		return Response{decided: true, allowed: b == allowWhen, message: o.message, code: o.code}
	}
	var r Response
	switch c := cond.(type) {
	case bool:
		r = fromBool(c)
	case Response:
		r = c
	case Callback, func(context.Context, any) bool, func(context.Context, any) Response:
		user, err := g.User(ctx)
		if err != nil {
			return Response{}, err
		}
		if user == nil && !o.guests {
			r = Response{decided: true, message: o.message, code: o.code}
			break
		}
		switch fn := c.(type) {
		case Callback:
			cr, err := fn(ctx, user, nil)
			if err != nil {
				return Response{}, err
			}
			if cr.decided && !cr.plain {
				r = cr
			} else {
				r = fromBool(cr.Allowed())
			}
		case func(context.Context, any) bool:
			r = fromBool(fn(ctx, user))
		case func(context.Context, any) Response:
			r = fn(ctx, user)
		}
	default:
		return Response{}, fmt.Errorf("gate: unsupported condition type %T", cond)
	}
	if err := r.Authorize(); err != nil {
		return r, err
	}
	return r, nil
}

// typeMarker is implemented by Type values.
type typeMarker interface{ gateType() string }

type typeOf[M any] struct{}

func (typeOf[M]) gateType() string { return typeName[M]() }

// Type returns a value standing for the type M in a check that has no
// M at hand, the source's Post::class:
//
//	g.Allows(ctx, "create", gate.Type[*models.Post]())
//
// The policy for M answers, and its method is called without it.
func Type[M any]() any { return typeOf[M]{} }

func typeName[M any]() string {
	// Boot-time only: this runs when a policy is registered.
	return strings.TrimLeft(fmt.Sprintf("%T", (*M)(nil)), "*")
}
