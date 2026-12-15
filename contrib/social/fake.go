package social

import (
	"maps"

	"github.com/samehelhawary/golara-framework/support"
)

// Fake makes the default manager sign in with the given accounts until
// the test ends, without calling any service: Redirect sends the user
// straight to the callback, and Callback returns the account whose Provider
// is the route's service (the Provider field picks the service; "github"
// when empty). The faked services count as enabled. It installs a
// manager when there is none. It is process-wide: not for parallel
// tests.
func Fake(t support.TB, users ...*User) *Manager {
	t.Helper()
	m := Default()
	if m == nil {
		m = New(Config{})
		prev := SetDefault(m)
		t.Cleanup(func() { SetDefault(prev) })
	}
	m.mu.Lock()
	prev := maps.Clone(m.fakes)
	if m.fakes == nil {
		m.fakes = map[string]*User{}
	}
	for _, u := range users {
		name := u.Provider
		if name == "" {
			name = "github"
		}
		m.fakes[name] = u
	}
	m.mu.Unlock()
	t.Cleanup(func() {
		m.mu.Lock()
		m.fakes = prev
		m.mu.Unlock()
	})
	return m
}
