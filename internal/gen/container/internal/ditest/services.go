// Package ditest holds services annotated for golara gen di. Its
// wire_gen.go is generated from them, and its tests run that wiring
// against a real application.
package ditest

import (
	"context"
	"log/slog"
	"strconv"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/filesystem"
	"github.com/samehelhawary/golara-framework/http"
)

// Clock counts how many times it was built.
type Clock struct{ N int }

var clocks int

// NewClock is a singleton.
//
//golara:singleton
func NewClock() *Clock {
	clocks++
	return &Clock{N: clocks}
}

// Sender sends messages.
type Sender interface{ Send(msg string) string }

// Mailer sends through its From address.
type Mailer struct {
	From  string
	Clock *Clock
}

// Send implements Sender.
func (m *Mailer) Send(msg string) string { return m.From + ": " + msg }

// NewMailer takes its from address from the configuration.
//
//golara:inject from=config:mail.from
//golara:singleton iface=Sender
func NewMailer(from string, clock *Clock) (*Mailer, error) {
	return &Mailer{From: from, Clock: clock}, nil
}

// Counter is a plain binding: a new one for every resolution.
type Counter struct{ ID int }

var counters int

// NewCounter is transient.
//
//golara:inject
func NewCounter() Counter {
	counters++
	return Counter{ID: counters}
}

// Report depends on a transient sibling, resolved through the container.
type Report struct {
	Counter Counter
	R       container.Resolver
}

// NewReport takes the resolver building it.
//
//golara:scoped
func NewReport(c Counter, r container.Resolver) *Report { return &Report{Counter: c, R: r} }

// Plugin is a tagged service.
type Plugin struct{ Name string }

// NewAlpha is tagged and named.
//
//golara:singleton name=alpha tags=plugins
func NewAlpha() *Plugin { return &Plugin{Name: "alpha"} }

// NewBeta is tagged.
//
//golara:singleton name=beta tags=plugins
func NewBeta() *Plugin { return &Plugin{Name: "beta"} }

// Debugger only exists in local environments.
type Debugger struct{}

// NewDebugger is registered only for env local.
//
//golara:bind env=local
func NewDebugger() *Debugger { return &Debugger{} }

// Dashboard is filled through its inject tags.
//
//golara:inject
type Dashboard struct {
	Sender  Sender       `inject:""`
	Alpha   *Plugin      `inject:"named:alpha"`
	Plugins []*Plugin    `inject:"tagged:plugins"`
	Name    string       `inject:"config:app.name"`
	Debug   bool         `inject:"config:app.debug"`
	Log     *slog.Logger `inject:"log"`
	Skipped string
}

// Storage takes the framework's managed services.
//
//golara:singleton
type Storage struct {
	Cache cache.LockStore     `inject:"cache"`
	Disk  *filesystem.Adapter `inject:"disk:local"`
}

// PostController is a controller with an injected handler.
type PostController struct{ Prefix string }

// Show gets the route parameter, the user and a service per request.
//
//golara:inject id=route:id user=user
func (h *PostController) Show(ctx context.Context, c *http.Ctx, id int64, user *auth.GenericUser, s Sender) error {
	_ = ctx
	return c.String(200, h.Prefix+s.Send(strconv.FormatInt(id, 10)+" for "+user.AuthIdentifier().(string)))
}
