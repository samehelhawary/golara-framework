package feature

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"sync"
)

// Store keeps the features' values by name and scope (see ScopeKey), as
// JSON.
type Store interface {
	// Get returns the value stored for the feature and scope.
	Get(ctx context.Context, name, scope string) (json.RawMessage, bool, error)
	// Add stores value unless the feature and scope have one, and
	// returns the one stored: when two requests resolve a feature at
	// once, both use the value of the first.
	Add(ctx context.Context, name, scope string, value json.RawMessage) (json.RawMessage, error)
	// Set stores value for the feature and scope.
	Set(ctx context.Context, name, scope string, value json.RawMessage) error
	// SetForAllScopes replaces the value of every scope that has one.
	SetForAllScopes(ctx context.Context, name string, value json.RawMessage) error
	// Delete removes the value of the feature and scope.
	Delete(ctx context.Context, name, scope string) error
	// Purge removes every value of the features, or of all features when
	// names is empty.
	Purge(ctx context.Context, names ...string) error
	// Stored returns the names of the features with stored values, in
	// order.
	Stored(ctx context.Context) ([]string, error)
}

// Memory is a Store in the process's memory: the "array" store. Values
// last until the process exits and are not shared with other processes;
// use it in tests, or for features every process resolves the same way.
type Memory struct {
	mu     sync.RWMutex
	values map[string]map[string]json.RawMessage
}

// NewMemory returns an empty memory store.
func NewMemory() *Memory { return &Memory{values: map[string]map[string]json.RawMessage{}} }

var _ Store = (*Memory)(nil)

// Get implements Store.
func (s *Memory) Get(_ context.Context, name, scope string) (json.RawMessage, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.values[name][scope]
	return v, ok, nil
}

// Add implements Store.
func (s *Memory) Add(_ context.Context, name, scope string, value json.RawMessage) (json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v, ok := s.values[name][scope]; ok {
		return v, nil
	}
	s.set(name, scope, value)
	return value, nil
}

// Set implements Store.
func (s *Memory) Set(_ context.Context, name, scope string, value json.RawMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.set(name, scope, value)
	return nil
}

func (s *Memory) set(name, scope string, value json.RawMessage) {
	if s.values[name] == nil {
		s.values[name] = map[string]json.RawMessage{}
	}
	s.values[name][scope] = bytes.Clone(value)
}

// SetForAllScopes implements Store.
func (s *Memory) SetForAllScopes(_ context.Context, name string, value json.RawMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for scope := range s.values[name] {
		s.values[name][scope] = bytes.Clone(value)
	}
	return nil
}

// Delete implements Store.
func (s *Memory) Delete(_ context.Context, name, scope string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.values[name], scope)
	if len(s.values[name]) == 0 {
		delete(s.values, name)
	}
	return nil
}

// Purge implements Store.
func (s *Memory) Purge(_ context.Context, names ...string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(names) == 0 {
		clear(s.values)
	}
	for _, n := range names {
		delete(s.values, n)
	}
	return nil
}

// Stored implements Store.
func (s *Memory) Stored(context.Context) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	names := make([]string, 0, len(s.values))
	for n := range s.values {
		names = append(names, n)
	}
	slices.Sort(names)
	return names, nil
}
