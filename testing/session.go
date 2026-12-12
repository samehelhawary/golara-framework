package testing

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	stdhttp "net/http"
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/internal/sessionkit"
	"github.com/samehelhawary/golara-framework/session"
	"github.com/samehelhawary/golara-framework/support/arr"
)

// WithSession stores data in the test's session at once, as the source
// framework's withSession does: it writes the session through the app's
// session driver and gives the client its cookie, so the next request
// that starts a session sees the data. With the cookie driver, which has
// no server-side store, the data is put into the next request that starts
// a session instead. Calls merge.
func (a *App) WithSession(data map[string]any) *App {
	a.t.Helper()
	if a.writeSession(func(s *session.Store) { s.PutMany(data) }) {
		return a
	}
	if a.client.sessionSeed == nil {
		a.client.sessionSeed = map[string]any{}
	}
	maps.Copy(a.client.sessionSeed, data)
	return a
}

// Session is an alias of WithSession.
func (a *App) Session(data map[string]any) *App { return a.WithSession(data) }

// FlushSession empties the test's session (at the next request that
// starts one, with the cookie driver).
func (a *App) FlushSession() *App {
	a.t.Helper()
	a.client.sessionSeed = nil
	if a.writeSession((*session.Store).Flush) {
		return a
	}
	a.client.sessionFlush = true
	return a
}

// writeSession loads the client's session (a new one when it has none)
// from the app's session driver, applies fn, saves it and keeps its
// cookie. It reports false for the cookie driver or without sessions.
func (a *App) writeSession(fn func(s *session.Store)) bool {
	a.t.Helper()
	m := a.Sessions()
	if m == nil || m.UsingCookieSessions() {
		return false
	}
	name := m.Config().Cookie
	enc := a.encrypter()
	id := ""
	if c, ok := a.client.jar[name]; ok {
		id = c.Value
		if v, ok := decryptCookie(enc, name, c.Value); ok {
			id = v
		}
	}
	ctx := a.Context()
	st, err := m.NewStore(id)
	if err == nil {
		err = st.Start(ctx)
	}
	if err == nil {
		fn(st)
		err = st.Save(ctx)
	}
	if err != nil {
		a.t.Fatalf("testing: write the session: %v", err)
		return true
	}
	value := st.ID()
	if enc != nil {
		value = encryptCookie(enc, name, value)
	}
	a.client.jar[name] = &stdhttp.Cookie{Name: name, Value: value, Path: "/"}
	a.client.lastSession = snapshotSession(st)
	return true
}

// SessionData returns the session as it was saved after the last request
// that started one; nil before any.
func (a *App) SessionData() map[string]any { return maps.Clone(a.client.lastSession) }

// sessionHooks adds the session hooks of one request to ctx.
func (a *App) sessionHooks(ctx context.Context, r *Response) context.Context {
	h := &sessionkit.Hooks{
		Flush: a.client.sessionFlush,
		Seed:  maps.Clone(a.client.sessionSeed),
		Saved: func(s *session.Store) { r.session = snapshotSession(s) },
	}
	return sessionkit.WithHooks(ctx, h)
}

// afterSession clears what the request applied and keeps its session.
func (a *App) afterSession(ctx context.Context, r *Response) {
	if h := sessionkit.HooksFrom(ctx); h != nil && h.Started {
		a.client.sessionSeed = nil
		a.client.sessionFlush = false
	}
	if r.session != nil {
		a.client.lastSession = r.session
	}
}

// snapshotSession copies the saved session through JSON, the form every
// session driver stores, so values compare as they will read back.
func snapshotSession(s *session.Store) map[string]any {
	b, err := json.Marshal(s.All())
	if err != nil {
		return map[string]any{}
	}
	v, err := NewJSONString(b).Decoded()
	if err != nil {
		return map[string]any{}
	}
	m, _ := v.(map[string]any)
	if m == nil {
		m = map[string]any{}
	}
	return m
}

// sessionValues returns the session after the request; an empty one when
// the request did not start a session.
func (r *Response) sessionValues() map[string]any {
	if r.session == nil {
		return map[string]any{}
	}
	return r.session
}

// SessionData returns the session as it was saved after the request; nil
// when the request did not start one.
func (r *Response) SessionData() map[string]any { return maps.Clone(r.session) }

func (r *Response) sessionGet(key string) (any, bool) {
	v, ok := arr.Get(r.sessionValues(), key)
	return v, ok && v != nil
}

// AssertSessionHas asserts the session has key, equal to value when
// given, or satisfying it when value is a func(v any) bool.
func (r *Response) AssertSessionHas(key string, value ...any) *Response {
	r.t.Helper()
	got, ok := r.sessionGet(key)
	if len(value) == 0 {
		if !ok {
			r.t.Errorf("Session is missing expected key [%s].", key)
		}
		return r
	}
	if fn, isFn := value[0].(func(v any) bool); isFn {
		if !fn(got) {
			r.t.Errorf("Failed asserting that the session value [%s] passes the check.", key)
		}
		return r
	}
	if !sameValue(got, value[0]) {
		r.t.Errorf("Failed asserting that the session value [%s] %v equals %v.", key, show(got), show(value[0]))
	}
	return r
}

// AssertSessionHasAll asserts the session has each key with its value (a
// func(v any) bool is a check). A nil value only asserts the key exists.
func (r *Response) AssertSessionHasAll(bindings map[string]any) *Response {
	r.t.Helper()
	for _, k := range sortedAnyKeys(bindings) {
		if bindings[k] == nil {
			r.AssertSessionHas(k)
			continue
		}
		r.AssertSessionHas(k, bindings[k])
	}
	return r
}

// AssertSessionHasKeys asserts the session has every key.
func (r *Response) AssertSessionHasKeys(keys ...string) *Response {
	r.t.Helper()
	for _, k := range keys {
		r.AssertSessionHas(k)
	}
	return r
}

// AssertSessionMissing asserts the session does not have key, or that
// its value differs from value (fails a func(v any) bool check) when
// given.
func (r *Response) AssertSessionMissing(key string, value ...any) *Response {
	r.t.Helper()
	got, ok := r.sessionGet(key)
	if len(value) == 0 {
		if ok {
			r.t.Errorf("Session has unexpected key [%s].", key)
		}
		return r
	}
	if fn, isFn := value[0].(func(v any) bool); isFn {
		if fn(got) {
			r.t.Errorf("Failed asserting that the session value [%s] fails the check.", key)
		}
		return r
	}
	if sameValue(got, value[0]) {
		r.t.Errorf("Failed asserting that the session value [%s] %v is not equal to %v.", key, show(got), show(value[0]))
	}
	return r
}

// AssertSessionMissingKeys asserts the session has none of the keys.
func (r *Response) AssertSessionMissingKeys(keys ...string) *Response {
	r.t.Helper()
	for _, k := range keys {
		r.AssertSessionMissing(k)
	}
	return r
}

func (r *Response) oldInput(key string) (any, bool) {
	old, ok := r.sessionValues()["_old_input"].(map[string]any)
	if !ok {
		return nil, false
	}
	v, ok := arr.Get(old, key)
	return v, ok && v != nil
}

// AssertSessionHasInput asserts the flashed old input has key, equal to
// value (or satisfying a func(v any) bool) when given.
func (r *Response) AssertSessionHasInput(key string, value ...any) *Response {
	r.t.Helper()
	got, ok := r.oldInput(key)
	if len(value) == 0 {
		if !ok {
			r.t.Errorf("Session is missing expected key [%s].", key)
		}
		return r
	}
	if fn, isFn := value[0].(func(v any) bool); isFn {
		if !fn(got) {
			r.t.Errorf("Failed asserting that the old input [%s] passes the check.", key)
		}
		return r
	}
	if !sameValue(got, value[0]) {
		r.t.Errorf("Failed asserting that the old input [%s] %v equals %v.", key, show(got), show(value[0]))
	}
	return r
}

// AssertSessionMissingInput asserts the flashed old input has none of
// the keys.
func (r *Response) AssertSessionMissingInput(keys ...string) *Response {
	r.t.Helper()
	for _, k := range keys {
		if _, ok := r.oldInput(k); ok {
			r.t.Errorf("Session has unexpected key [%s].", k)
		}
	}
	return r
}

// errorBags reads the "errors" key the validation redirect flashes: error
// bag name → field → messages.
func (r *Response) errorBags() (map[string]map[string][]string, bool) {
	raw, ok := r.sessionGet("errors")
	if !ok {
		return nil, false
	}
	m, _ := raw.(map[string]any)
	out := make(map[string]map[string][]string, len(m))
	for name, b := range m {
		fields, _ := b.(map[string]any)
		bag := make(map[string][]string, len(fields))
		for field, msgs := range fields {
			list, _ := msgs.([]any)
			for _, x := range list {
				bag[field] = append(bag[field], fmt.Sprint(x))
			}
		}
		out[name] = bag
	}
	return out, true
}

func bagName(bag []string) string {
	if len(bag) > 0 && bag[0] != "" {
		return bag[0]
	}
	return "default"
}

// AssertSessionHasErrors asserts the session has validation errors for
// the keys: a string, []string, or a map of key to the message (or
// messages) the key must have. bag is the error bag, "default" unless
// given.
func (r *Response) AssertSessionHasErrors(keys any, bag ...string) *Response {
	r.t.Helper()
	r.AssertSessionHas("errors")
	bags, _ := r.errorBags()
	errs := bags[bagName(bag)]
	want := errorExpectations(keys)
	for _, k := range sortedErrKeys(want) {
		msgs, has := errs[k]
		if want[k] == nil {
			if !has {
				r.t.Errorf("Session missing error: %s", k)
			}
			continue
		}
		for _, m := range want[k] {
			if !slices.Contains(msgs, m) {
				r.t.Errorf("Failed asserting that %s contains %q.", show(msgs), m)
			}
		}
	}
	return r
}

// AssertSessionHasErrorsIn is AssertSessionHasErrors for a named bag.
func (r *Response) AssertSessionHasErrorsIn(bag string, keys any) *Response {
	r.t.Helper()
	return r.AssertSessionHasErrors(keys, bag)
}

// AssertSessionDoesntHaveErrors asserts the session has no validation
// errors for the keys (or, with a key → message map, not those
// messages). With no keys it is AssertSessionHasNoErrors.
func (r *Response) AssertSessionDoesntHaveErrors(keys any, bag ...string) *Response {
	r.t.Helper()
	want := errorExpectations(keys)
	if keys == nil || len(want) == 0 {
		return r.AssertSessionHasNoErrors()
	}
	bags, ok := r.errorBags()
	if !ok {
		return r
	}
	errs := bags[bagName(bag)]
	for _, k := range sortedErrKeys(want) {
		msgs, has := errs[k]
		if want[k] == nil {
			if has {
				r.t.Errorf("Session has unexpected error: %s", k)
			}
			continue
		}
		for _, m := range want[k] {
			if slices.Contains(msgs, m) {
				r.t.Errorf("Failed asserting that %s does not contain %q.", show(msgs), m)
			}
		}
	}
	return r
}

// AssertSessionHasNoErrors asserts the session has no validation errors.
func (r *Response) AssertSessionHasNoErrors() *Response {
	r.t.Helper()
	bags, ok := r.errorBags()
	if !ok {
		return r
	}
	all := map[string][]string{}
	for name, bag := range bags {
		for _, k := range sortedErrKeys(bag) {
			all[name] = append(all[name], bag[k]...)
		}
	}
	r.t.Errorf("Session has unexpected errors: \n\n%s", prettyErrors(all))
	return r
}

// hasJSONContentType reports whether the response is JSON.
func (r *Response) hasJSONContentType() bool {
	return strings.Contains(r.Header().Get("Content-Type"), "json")
}

// AssertValid asserts the response has no validation errors for the keys,
// or none at all when keys is nil: in the JSON body under "errors" for a
// JSON response, otherwise in the session's error bag (bag, "default"
// unless given).
func (r *Response) AssertValid(keys any, bag ...string) *Response {
	r.t.Helper()
	if r.hasJSONContentType() {
		return r.AssertJSONMissingValidationErrors(keys)
	}
	bags, _ := r.errorBags()
	errs := bags[bagName(bag)]
	if len(errs) == 0 {
		return r
	}
	want := errorExpectations(keys)
	if keys == nil || len(want) == 0 {
		r.t.Errorf("Response has unexpected validation errors: \n\n%s", prettyErrors(errs))
		return r
	}
	for _, k := range sortedErrKeys(want) {
		if _, has := errs[k]; has {
			r.t.Errorf("Found unexpected validation error for key: '%s'", k)
		}
	}
	return r
}

func sessionErrorMessage(errs map[string][]string) string {
	if len(errs) == 0 {
		return "Response does not have validation errors in the session."
	}
	return "Response has the following validation errors in the session:\n\n" + prettyErrors(errs) + "\n"
}

// AssertInvalid asserts the response has validation errors for the keys
// (a string, []string, or key → message(s) each must contain): in the
// JSON body for a JSON response, otherwise in the session's error bag.
func (r *Response) AssertInvalid(errs any, bag ...string) *Response {
	r.t.Helper()
	if r.hasJSONContentType() {
		return r.AssertJSONValidationErrors(errs)
	}
	r.AssertSessionHas("errors")
	bags, _ := r.errorBags()
	got := bags[bagName(bag)]
	msg := sessionErrorMessage(got)
	want := errorExpectations(errs)
	for _, k := range sortedErrKeys(want) {
		msgs, has := got[k]
		if !has {
			r.t.Errorf("Failed to find a validation error in session for key: '%s'\n\n%s", k, msg)
			continue
		}
		for _, m := range want[k] {
			if !slices.ContainsFunc(msgs, func(s string) bool { return strings.Contains(s, m) }) {
				r.t.Errorf("Failed to find a validation error for key and message: '%s' => '%s'\n\n%s", k, m, msg)
			}
		}
	}
	return r
}

// AssertOnlyInvalid is AssertInvalid that also fails on errors for keys
// not listed.
func (r *Response) AssertOnlyInvalid(errs any, bag ...string) *Response {
	r.t.Helper()
	if r.hasJSONContentType() {
		return r.AssertOnlyJSONValidationErrors(errs)
	}
	r.AssertSessionHas("errors")
	bags, _ := r.errorBags()
	got := bags[bagName(bag)]
	want := errorExpectations(errs)
	var unexpected []string
	for _, k := range sortedErrKeys(got) {
		if _, ok := want[k]; !ok {
			unexpected = append(unexpected, "'"+k+"'")
		}
	}
	if len(unexpected) > 0 {
		r.t.Errorf("Response has unexpected validation errors: %s", strings.Join(unexpected, ", "))
	}
	return r
}

// AssertRedirectBackWithErrors asserts a redirect back with validation
// errors for the keys in the session.
func (r *Response) AssertRedirectBackWithErrors(keys any, bag ...string) *Response {
	r.t.Helper()
	r.AssertRedirectBack()
	return r.AssertSessionHasErrors(keys, bag...)
}

// AssertRedirectBackWithoutErrors asserts a redirect back with no
// validation errors in the session.
func (r *Response) AssertRedirectBackWithoutErrors() *Response {
	r.t.Helper()
	r.AssertRedirectBack()
	return r.AssertSessionHasNoErrors()
}

func show(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}
