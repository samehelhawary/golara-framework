package routing_test

import (
	"path/filepath"
	"runtime"
	"testing"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

type definitionCtrl struct{}

func (definitionCtrl) Index(*http.Ctx) error { return nil }
func (definitionCtrl) Show(*http.Ctx) error  { return nil }

func TestRouteDefinition(t *testing.T) {
	r := routing.New()
	_, file, line, _ := runtime.Caller(0)
	get := r.Get("/a", func(*http.Ctx) error { return nil }) // line+1
	var grouped *routing.Route
	r.Group(func(r *routing.Router) {
		grouped = r.Post("/b", func(*http.Ctx) error { return nil }) // line+4
	})
	r.Resource("ideas", definitionCtrl{}) // line+6
	if f, l := get.Definition(); filepath.Base(f) != filepath.Base(file) || l != line+1 {
		t.Errorf("Get: %s:%d, want line %d", f, l, line+1)
	}
	if _, l := grouped.Definition(); l != line+4 {
		t.Errorf("in a group: line %d, want %d", l, line+4)
	}
	n := 0
	for _, rt := range r.Routes() {
		if rt.Name() == "ideas.index" || rt.Name() == "ideas.show" {
			n++
			if _, l := rt.Definition(); l != line+6 {
				t.Errorf("%s: line %d, want %d", rt.Name(), l, line+6)
			}
		}
	}
	if n != 2 {
		t.Errorf("resource routes found: %d", n)
	}
}
