package testing

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/samehelhawary/golara-framework/bridge"
	"github.com/samehelhawary/golara-framework/support/arr"
)

// BridgePage returns the page of a Bridge response: the JSON of a
// Bridge visit, or the page the root view was rendered with on a first
// visit. Props hold JSON values: numbers are json.Number. ok is false
// when the response is no Bridge page.
func (r *Response) BridgePage() (page bridge.Page, ok bool) {
	raw := []byte(nil)
	if r.Header().Get(bridge.HeaderBridge) == "true" {
		raw = r.body
	} else if v, found := r.lastView(); found {
		if m, isMap := v.data.(map[string]any); isMap {
			if s, isString := m["page"].(string); isString {
				raw = []byte(s)
			}
		}
	}
	if raw == nil {
		return page, false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&page); err != nil || page.Component == "" {
		return bridge.Page{}, false
	}
	return page, true
}

// AssertBridge asserts the response is a Bridge page of component, with
// the props given (keys may be dotted paths, such as "auth.user.name");
// the values are compared as JSON, so 2 equals 2.0.
//
//	app.Get("/posts").AssertBridge("Posts/Index", map[string]any{"posts.0.title": "Hello"})
func (r *Response) AssertBridge(component string, props ...map[string]any) *Response {
	r.t.Helper()
	page, ok := r.BridgePage()
	if !ok {
		r.t.Errorf("The response is not a Bridge page.%s", r.statusContext())
		return r
	}
	if page.Component != component {
		r.t.Errorf("Failed asserting that the Bridge component is [%s] (it is [%s]).", component, page.Component)
	}
	for _, want := range props {
		for key, value := range want {
			got, found := arr.Get(page.Props, key)
			if !found {
				r.t.Errorf("The Bridge page has no prop [%s].", key)
				continue
			}
			if !sameJSON(got, value) {
				r.t.Errorf("Failed asserting that the Bridge prop [%s] is %s (it is %s).", key, jsonText(value), jsonText(got))
			}
		}
	}
	return r
}

// AssertBridgeMissing asserts the Bridge page has none of the props
// (dotted paths).
func (r *Response) AssertBridgeMissing(keys ...string) *Response {
	r.t.Helper()
	page, ok := r.BridgePage()
	if !ok {
		r.t.Errorf("The response is not a Bridge page.%s", r.statusContext())
		return r
	}
	for _, key := range keys {
		if _, found := arr.Get(page.Props, key); found {
			r.t.Errorf("The Bridge page has the prop [%s].", key)
		}
	}
	return r
}

// sameJSON compares two values by their JSON forms (encoding/json sorts
// map keys, so equal values encode alike).
func sameJSON(a, b any) bool {
	ja, errA := json.Marshal(asJSON(a))
	jb, errB := json.Marshal(asJSON(b))
	return errA == nil && errB == nil && bytes.Equal(ja, jb)
}

func asJSON(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		return string(b)
	}
	return normalizeNumbers(out)
}

// normalizeNumbers makes 2 and 2.0 equal.
func normalizeNumbers(v any) any {
	switch x := v.(type) {
	case json.Number:
		if f, err := x.Float64(); err == nil {
			return f
		}
	case map[string]any:
		for k, e := range x {
			x[k] = normalizeNumbers(e)
		}
	case []any:
		for i, e := range x {
			x[i] = normalizeNumbers(e)
		}
	}
	return v
}

func jsonText(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}
