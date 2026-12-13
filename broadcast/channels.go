package broadcast

import (
	"context"
	stderrors "errors"
	"regexp"
	"strings"
	"sync"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

// ErrAccessDenied is returned when a channel authorization fails: a 403,
// the source framework's AccessDeniedHttpException.
var ErrAccessDenied = errors.HTTP(403)

// ErrNotFound is what a Binder returns (or wraps) when no model matches a
// channel parameter; the authorization is then denied.
var ErrNotFound = stderrors.New("broadcast: no model matches the channel parameter")

// ChannelHandler authorizes a user for a channel: the source framework's
// channel class with its join method. It returns:
//
//   - false: access denied (403);
//   - nil (or another empty value: "", 0, an empty map or slice): no
//     decision, the next matching channel is tried, and without one the
//     access is denied;
//   - true: access granted;
//   - any other value: access granted, and for presence channels the
//     value is the user's info shared with the channel members.
type ChannelHandler interface {
	Join(ctx context.Context, user any, params Params) (any, error)
}

// ChannelFunc adapts a function to ChannelHandler: the source framework's
// channel callback.
type ChannelFunc func(ctx context.Context, user any, params Params) (any, error)

// Join calls f.
func (f ChannelFunc) Join(ctx context.Context, user any, params Params) (any, error) {
	return f(ctx, user, params)
}

// For adapts a callback taking the user as U, the type of the
// application's user model; a user of another type (or no user) is
// passed as U's zero value.
//
//	m.Channel("orders.{order}", broadcast.For(func(ctx context.Context, u *models.User, p broadcast.Params) (any, error) {
//		o, _ := broadcast.Param[*models.Order](p, "order")
//		return o != nil && o.UserID == u.ID, nil
//	}))
func For[U any](fn func(ctx context.Context, user U, params Params) (any, error)) ChannelFunc {
	return func(ctx context.Context, user any, params Params) (any, error) {
		u, _ := user.(U)
		return fn(ctx, u, params)
	}
}

// ChannelOption configures a channel registration.
type ChannelOption func(*ChannelOptions)

// ChannelOptions are a channel's options, the source framework's channel
// options array.
type ChannelOptions struct {
	// Guards are the guards the user is looked up with, in order; empty
	// means the default guard.
	Guards []string
}

// Guards sets the guards the channel's user is authenticated with, tried
// in order (the source framework's "guards" option).
func Guards(names ...string) ChannelOption {
	return func(o *ChannelOptions) { o.Guards = append(o.Guards, names...) }
}

// Params are the parameters of a channel pattern ("orders.{order}"):
// their raw values and, when a Binder resolves them, the bound models.
type Params struct {
	names  []string
	values []string
	bound  []any
}

// Len returns the number of parameters.
func (p Params) Len() int { return len(p.names) }

// Names returns the parameter names in pattern order.
func (p Params) Names() []string { return append([]string(nil), p.names...) }

func (p Params) index(name string) int {
	for i, n := range p.names {
		if n == name {
			return i
		}
	}
	return -1
}

// String returns the raw value of a parameter, or "".
func (p Params) String(name string) string {
	if i := p.index(name); i >= 0 {
		return p.values[i]
	}
	return ""
}

// Value returns a parameter's bound model, or its raw string when it is
// not bound; nil when there is no such parameter.
func (p Params) Value(name string) any {
	i := p.index(name)
	if i < 0 {
		return nil
	}
	if p.bound[i] != nil {
		return p.bound[i]
	}
	return p.values[i]
}

// Values returns the parameters' values in pattern order (bound models or
// raw strings), the arguments the source framework passes to the
// callback after the user.
func (p Params) Values() []any {
	out := make([]any, len(p.names))
	for i := range p.names {
		out[i] = p.Value(p.names[i])
	}
	return out
}

// Param returns a parameter's value as T: the bound model, or the raw
// string when T is string.
func Param[T any](p Params, name string) (T, bool) {
	v, ok := p.Value(name).(T)
	return v, ok
}

// Binder resolves channel parameters to models: the router's explicit
// bindings (routing.Router implements it), the source framework's
// BindingRegistrar. bound is false when no binding exists for the
// parameter.
type Binder interface {
	ResolveBinding(c *http.Ctx, param, value string) (v any, bound bool, err error)
}

// UserResolver returns the user of a request on a guard ("" for the
// default guard), or nil for a guest: the source framework's
// $request->user($guard).
type UserResolver func(c *http.Ctx, guard string) (any, error)

// authUser is the default UserResolver: the auth package's guards. It
// returns nil when the auth package is not set up.
func authUser(c *http.Ctx, guard string) (any, error) {
	if auth.Default() == nil {
		return nil, nil
	}
	var g []string
	if guard != "" {
		g = []string{guard}
	}
	u, err := auth.User(c, g...)
	if err != nil || u == nil {
		return nil, err
	}
	return u, nil
}

// Identifier is a user with its own identifier for presence
// channels (the source framework's getAuthIdentifierForBroadcasting).
type Identifier interface {
	AuthIdentifierForBroadcasting() any
}

// IdentifierOf returns the user's identifier for presence channels:
// AuthIdentifierForBroadcasting, else the auth identifier, else nil.
func IdentifierOf(user any) any {
	switch u := user.(type) {
	case Identifier:
		return u.AuthIdentifierForBroadcasting()
	case interface{ AuthIdentifier() any }:
		return u.AuthIdentifier()
	}
	return nil
}

// channelEntry is a registered channel.
type channelEntry struct {
	pattern string
	match   *regexp.Regexp // the source's channelNameMatchesPattern
	keys    *regexp.Regexp // the source's extractChannelKeys
	names   []string
	handler ChannelHandler
	options ChannelOptions
}

var paramRe = regexp.MustCompile(`\{(.*?)\}`)

// compilePattern builds the two expressions the source framework uses:
// the anchored match (dots escaped) and the key extraction (a prefix
// match with named groups).
func compilePattern(pattern string) (match, keys *regexp.Regexp, names []string) {
	var mb, kb strings.Builder
	mb.WriteString("^")
	kb.WriteString("^")
	last := 0
	for _, loc := range paramRe.FindAllStringSubmatchIndex(pattern, -1) {
		lit := regexp.QuoteMeta(pattern[last:loc[0]])
		mb.WriteString(lit)
		kb.WriteString(lit)
		name := pattern[loc[2]:loc[3]]
		names = append(names, name)
		mb.WriteString(`([^.]+)`)
		kb.WriteString(`([^.]+)`)
		last = loc[1]
	}
	lit := regexp.QuoteMeta(pattern[last:])
	mb.WriteString(lit)
	kb.WriteString(lit)
	mb.WriteString("$")
	return regexp.MustCompile(mb.String()), regexp.MustCompile(kb.String()), names
}

// Channels holds the channel authorization callbacks (routes/channels.php)
// and authorizes requests against them: the channel half of the source
// framework's Broadcaster base class, shared by every connection.
type Channels struct {
	mu       sync.RWMutex
	entries  []*channelEntry
	binder   Binder
	users    UserResolver
	userAuth func(c *http.Ctx) (map[string]any, error)
}

// NewChannels returns an empty registry that finds users with AuthUser.
func NewChannels() *Channels { return &Channels{users: authUser} }

// SetBinder sets the binder for channel parameters.
func (r *Channels) SetBinder(b Binder) {
	r.mu.Lock()
	r.binder = b
	r.mu.Unlock()
}

// ResolveUsersUsing sets how a request's user is found (AuthUser by
// default).
func (r *Channels) ResolveUsersUsing(fn UserResolver) {
	r.mu.Lock()
	r.users = fn
	r.mu.Unlock()
}

// Channel registers the authorization callback of a channel pattern:
// "orders.{order}" matches "orders.42" (normalized: without the
// "private-" or "presence-" prefix) and passes the parameter "order".
func (r *Channels) Channel(pattern string, fn func(ctx context.Context, user any, params Params) (any, error), opts ...ChannelOption) *Channels {
	return r.Handle(pattern, ChannelFunc(fn), opts...)
}

// Handle registers a channel handler (the source framework's channel
// class) for a pattern.
func (r *Channels) Handle(pattern string, h ChannelHandler, opts ...ChannelOption) *Channels {
	e := &channelEntry{pattern: pattern, handler: h}
	e.match, e.keys, e.names = compilePattern(pattern)
	for _, o := range opts {
		o(&e.options)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	// As with the source's array keyed by pattern, registering a pattern
	// again replaces it in place.
	for i, old := range r.entries {
		if old.pattern == pattern {
			r.entries[i] = e
			return r
		}
	}
	r.entries = append(r.entries, e)
	return r
}

// Patterns returns the registered patterns in order.
func (r *Channels) Patterns() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, len(r.entries))
	for i, e := range r.entries {
		out[i] = e.pattern
	}
	return out
}

// matchesPattern reports whether a channel name matches a pattern.
func matchesPattern(channel, pattern string) bool {
	m, _, _ := compilePattern(pattern)
	return m.MatchString(channel)
}

func (r *Channels) snapshot() ([]*channelEntry, Binder, UserResolver) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.entries, r.binder, r.users
}

// Options returns the options of the first pattern the channel matches.
func (r *Channels) Options(channel string) ChannelOptions {
	entries, _, _ := r.snapshot()
	for _, e := range entries {
		if e.match.MatchString(channel) {
			return e.options
		}
	}
	return ChannelOptions{}
}

// User returns the request's user for a (normalized) channel: with the
// channel's guards in order when it has some, else the default guard
// (the source framework's retrieveUser).
func (r *Channels) User(c *http.Ctx, channel string) (any, error) {
	_, _, users := r.snapshot()
	if users == nil {
		return nil, nil
	}
	guards := r.Options(channel).Guards
	if len(guards) == 0 {
		return users(c, "")
	}
	for _, g := range guards {
		u, err := users(c, g)
		if err != nil {
			return nil, err
		}
		if u != nil {
			return u, nil
		}
	}
	return nil, nil
}

// Params extracts and binds the parameters of a channel for a pattern.
func (r *Channels) params(c *http.Ctx, e *channelEntry, channel string, binder Binder) (Params, error) {
	p := Params{names: e.names, values: make([]string, len(e.names)), bound: make([]any, len(e.names))}
	if m := e.keys.FindStringSubmatch(channel); m != nil {
		copy(p.values, m[1:])
	}
	if binder == nil {
		return p, nil
	}
	for i, name := range e.names {
		v, ok, err := binder.ResolveBinding(c, name, p.values[i])
		if err != nil {
			if isNotFound(err) {
				return p, ErrAccessDenied
			}
			return p, err
		}
		if ok {
			p.bound[i] = v
		}
	}
	return p, nil
}

func isNotFound(err error) bool {
	if stderrors.Is(err, ErrNotFound) || stderrors.Is(err, routing.ErrModelNotFound) {
		return true
	}
	var he *errors.HTTPError
	return stderrors.As(err, &he) && he.Status == 404
}

// Verify authorizes the request's user for a (normalized) channel, the
// source framework's verifyUserCanAccessChannel: the matching callbacks
// run in registration order; the first granting one's result goes to
// respond, whose value is the auth response. It returns ErrAccessDenied
// when a callback refuses or none decides.
func (r *Channels) Verify(c *http.Ctx, channel string, respond func(result any) (any, error)) (any, error) {
	entries, binder, _ := r.snapshot()
	for _, e := range entries {
		if !e.match.MatchString(channel) {
			continue
		}
		p, err := r.params(c, e, channel, binder)
		if err != nil {
			return nil, err
		}
		user, err := r.User(c, channel)
		if err != nil {
			return nil, err
		}
		result, err := e.handler.Join(c, user, p)
		if err != nil {
			return nil, err
		}
		if b, ok := result.(bool); ok && !b {
			return nil, ErrAccessDenied
		}
		if truthy(result) {
			return respond(result)
		}
	}
	return nil, ErrAccessDenied
}

// Truthy reports whether a value is true by the source framework's (PHP)
// rules: false, nil, zero numbers, "", "0" and empty slices and maps are
// not. Drivers use it on channel callback results.
func Truthy(v any) bool { return truthy(v) }

// truthy is PHP's truthiness for a callback result.
func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != "" && x != "0"
	case int:
		return x != 0
	case int64:
		return x != 0
	case float64:
		return x != 0
	case map[string]any:
		return len(x) > 0
	case []any:
		return len(x) > 0
	case []string:
		return len(x) > 0
	case []int:
		return len(x) > 0
	}
	return true
}

// ResolveAuthenticatedUserUsing sets the callback that returns the user
// data of the connection's user for the user-authentication endpoint
// (/broadcasting/user-auth): the source framework's
// resolveAuthenticatedUserUsing. A nil result denies the request.
func (r *Channels) ResolveAuthenticatedUserUsing(fn func(c *http.Ctx) (map[string]any, error)) {
	r.mu.Lock()
	r.userAuth = fn
	r.mu.Unlock()
}

// AuthenticatedUser returns the user data for the user-authentication
// endpoint, or nil (the source framework's resolveAuthenticatedUser).
func (r *Channels) AuthenticatedUser(c *http.Ctx) (map[string]any, error) {
	r.mu.RLock()
	fn := r.userAuth
	r.mu.RUnlock()
	if fn == nil {
		return nil, nil
	}
	return fn(c)
}
