package http

import (
	"testing"

	"github.com/samehelhawary/golara-framework/internal/httpkit"
	"github.com/samehelhawary/golara-framework/katana"
)

type viewBags map[string]katana.MessageBag

func (v viewBags) MessageBag(name string) katana.MessageBag { return v[name] }

type oneBag struct{}

func (oneBag) Has(string) bool       { return true }
func (oneBag) First(k string) string { return "bad " + k }

func TestCtxRequestWithoutSession(t *testing.T) {
	c, _ := newCtx(t, req("GET", "/", nil))
	if c.CSRFToken() != "" {
		t.Error("token without a session")
	}
	if _, ok := c.LookupSession("x"); ok {
		t.Error("session value without a session")
	}
	if _, ok := c.LookupOld("x"); ok {
		t.Error("old input without a session")
	}
	if c.ErrorBag("default") != nil {
		t.Error("error bag without sharing")
	}
	c.Set(httpkit.ViewErrorsKey{}, viewBags{"default": oneBag{}})
	if b := c.ErrorBag("default"); b == nil || b.First("email") != "bad email" {
		t.Errorf("bag = %v", b)
	}
}
