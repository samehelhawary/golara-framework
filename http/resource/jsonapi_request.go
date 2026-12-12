package resource

import (
	"strings"
	"sync"

	"github.com/samehelhawary/golara-framework/http"
)

// JSONAPIRequest reads the JSON:API query parameters of a request: the
// sparse fieldsets (fields[type]=a,b) and the included relationships
// (include=a,b.c), the source framework's JsonApiRequest. A JSON:API
// response parses them once per request.
type JSONAPIRequest struct {
	c *http.Ctx

	fieldsOnce sync.Once
	fields     map[string][]string

	includedOnce sync.Once
	includeOrder []string
	included     map[string][]any // relation → its nested paths (nil for none)
}

// NewJSONAPIRequest returns the JSON:API view of c's input. A nil c has
// no fieldsets and no includes.
func NewJSONAPIRequest(c *http.Ctx) *JSONAPIRequest { return &JSONAPIRequest{c: c} }

func (r *JSONAPIRequest) input(key string) any {
	if r.c == nil {
		return nil
	}
	return r.c.Input(key)
}

func (r *JSONAPIRequest) parseFields() {
	r.fields = map[string][]string{}
	m, ok := r.input("fields").(map[string]any)
	if !ok {
		return
	}
	for k, v := range m {
		s, ok := v.(string)
		if !ok || s == "" {
			r.fields[k] = []string{}
			continue
		}
		r.fields[k] = strings.Split(s, ",")
	}
}

// SparseFields returns the fields requested for the resource type key
// (fields[key]=a,b); none when there is no fieldset, an empty one or one
// that is not a string.
func (r *JSONAPIRequest) SparseFields(key string) []string {
	r.fieldsOnce.Do(r.parseFields)
	if f := r.fields[key]; f != nil {
		return f
	}
	return []string{}
}

// HasSparseFieldset reports whether the request gives a fieldset for the
// resource type key, even an empty one.
func (r *JSONAPIRequest) HasSparseFieldset(key string) bool {
	r.fieldsOnce.Do(r.parseFields)
	_, ok := r.fields[key]
	return ok
}

func (r *JSONAPIRequest) parseIncluded() {
	r.included = map[string][]any{}
	s, _ := r.input("include").(string)
	if s == "" {
		return
	}
	for _, item := range strings.Split(s, ",") {
		rel, with, nested := strings.Cut(item, ".")
		if _, seen := r.included[rel]; !seen {
			r.includeOrder = append(r.includeOrder, rel)
		}
		if nested {
			r.included[rel] = append(r.included[rel], with)
		} else {
			r.included[rel] = append(r.included[rel], nil)
		}
	}
}

// SparseIncluded returns, without a key, the relationships the request
// includes (include=a,b.c gives [a b]); with one, the nested paths
// requested under that relationship (b.c and b.d.e under "b" give
// [c d.e]), cut to the maximum relationship depth (see
// SetMaxRelationshipDepth).
func (r *JSONAPIRequest) SparseIncluded(key ...string) []string {
	r.includedOnce.Do(r.parseIncluded)
	if len(key) == 0 {
		return append([]string{}, r.includeOrder...)
	}
	out := []string{}
	keep := max(0, MaxRelationshipDepth()-1)
	for _, v := range r.included[key[0]] {
		s, ok := v.(string)
		if !ok || s == "" {
			continue
		}
		segs := strings.Split(s, ".")
		if len(segs) > keep {
			segs = segs[:keep]
		}
		if p := strings.Join(segs, "."); p != "" {
			out = append(out, p)
		}
	}
	return out
}
