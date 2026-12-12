package collide

import (
	"errors"
	stdhttp "net/http"

	"github.com/samehelhawary/golara-framework/container"
)

// Wrap holds a std error and a client.
type Wrap struct {
	Err    error
	Client *stdhttp.Client
}

// NewWrap depends on a std-library type through the container and a
// named sibling.
//
//golara:inject c=named:main
//golara:scoped tags=wraps
func NewWrap(c *stdhttp.Client, r container.Resolver) *Wrap {
	_ = r
	return &Wrap{Err: errors.New("x"), Client: c}
}

// NewClient is named.
//
//golara:singleton name=main iface=Doer
func NewClient() (*stdhttp.Client, error) { return &stdhttp.Client{}, nil }

// Doer does requests.
type Doer interface {
	Do(*stdhttp.Request) (*stdhttp.Response, error)
}

// Err is a struct depending on a transient sibling, built directly.
//
//golara:inject
type Holder struct {
	W   Plain  `inject:""`
	Err errors2 `inject:"config:app.err"`
}

type errors2 = string

// Plain is transient.
type Plain struct{}

// NewPlain is a plain binding.
//
//golara:bind
func NewPlain() Plain { return Plain{} }
