package workflow

import (
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"
)

// Workflow is a durable workflow: its fields are the input, encoded as
// JSON when a run starts, and Handle is its code, replayed from the top
// each time the run advances. Everything Handle does that is not plain
// computation on its fields and on the results of earlier calls goes
// through the run: Step, Do, Sleep, Now.
type Workflow interface {
	Handle(run *Run) error
}

// Options are a workflow's settings, which WorkflowOptions returns.
type Options struct {
	// Connection and Queue are where the run's advances are queued; the
	// manager's defaults when empty.
	Connection string
	Queue      string
	// Tries, Backoff and Timeout are the default policy of the
	// workflow's steps (3 tries, 10s then 1m, no timeout).
	Tries   int
	Backoff []time.Duration
	Timeout time.Duration
}

// Configurable is a workflow with options.
type Configurable interface {
	WorkflowOptions() Options
}

type definition struct {
	name   string
	decode func(input json.RawMessage) (Workflow, error)
}

var registry = struct {
	sync.RWMutex
	byName map[string]*definition
	byKey  map[any]*definition
}{byName: map[string]*definition{}, byKey: map[any]*definition{}}

// keyOf identifies a workflow type without reflection.
func keyOf[W any]() any { return (*W)(nil) }

// Register makes W a workflow under name, the name stored with its runs:
// it must not change while runs are in flight. It is usually called in an
// init function, as make:workflow writes it. Registering a name twice
// panics.
func Register[W Workflow](name string) {
	if name == "" {
		panic("workflow: Register with an empty name")
	}
	def := &definition{name: name, decode: func(input json.RawMessage) (Workflow, error) {
		var w W
		if len(input) > 0 {
			if err := json.Unmarshal(input, &w); err != nil {
				return nil, fmt.Errorf("workflow: decoding the input of %s: %w", name, err)
			}
		}
		return w, nil
	}}
	registry.Lock()
	defer registry.Unlock()
	if _, ok := registry.byName[name]; ok {
		panic("workflow: " + name + " is registered twice")
	}
	registry.byName[name] = def
	registry.byKey[keyOf[W]()] = def
}

// Unregister removes the workflow name, for tests.
func Unregister(name string) {
	registry.Lock()
	defer registry.Unlock()
	if _, ok := registry.byName[name]; !ok {
		return
	}
	delete(registry.byName, name)
	for k, d := range registry.byKey {
		if d.name == name {
			delete(registry.byKey, k)
		}
	}
}

// NameFor returns the name W is registered under.
func NameFor[W Workflow]() (string, error) {
	registry.RLock()
	defer registry.RUnlock()
	d, ok := registry.byKey[keyOf[W]()]
	if !ok {
		var w W
		return "", fmt.Errorf("%w: %T; call workflow.Register", ErrNotRegistered, w)
	}
	return d.name, nil
}

// Names returns the registered workflows' names, sorted.
func Names() []string {
	registry.RLock()
	defer registry.RUnlock()
	names := make([]string, 0, len(registry.byName))
	for n := range registry.byName {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

func lookup(name string) (*definition, bool) {
	registry.RLock()
	defer registry.RUnlock()
	d, ok := registry.byName[name]
	return d, ok
}

func optionsOf(w Workflow) Options {
	if c, ok := w.(Configurable); ok {
		return c.WorkflowOptions()
	}
	return Options{}
}
