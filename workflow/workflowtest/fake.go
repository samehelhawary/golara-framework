package workflowtest

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/samehelhawary/golara-framework/workflow"
)

// Started is a start a Fake recorded.
type Started struct {
	ID       string
	Name     string
	Workflow workflow.Workflow
	Key      string // StartOnce's key
}

// FakeManager records starts instead of running them.
type FakeManager struct {
	*workflow.Manager
	mu     sync.Mutex
	starts []Started
	keys   map[string]string
}

// Fake makes a manager that records the starts of workflow.Start and
// workflow.StartOnce the default one until the test ends, and returns
// it. A StartOnce with a key an earlier start holds returns
// StartedExisting.
//
//	f := workflowtest.Fake(t)
//	// ... the code under test starts workflows.
//	workflowtest.AssertStarted(t, f, func(w workflows.Onboard) bool { return w.UserID == 42 })
func Fake(t testing.TB) *FakeManager {
	f := &FakeManager{keys: map[string]string{}}
	f.Manager = workflow.New(workflow.NewMemory(), workflow.InterceptStarts(f.record))
	old := workflow.Default()
	workflow.SetDefault(f.Manager)
	t.Cleanup(func() { workflow.SetDefault(old) })
	return f
}

func (f *FakeManager) record(_ context.Context, req workflow.StartRequest) (workflow.StartResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if req.Key != "" {
		if id, ok := f.keys[req.Key]; ok {
			return workflow.StartResult{ID: id, Outcome: workflow.StartedExisting}, nil
		}
	}
	id := fmt.Sprintf("fake-%d", len(f.starts)+1)
	if req.Key != "" {
		f.keys[req.Key] = id
	}
	f.starts = append(f.starts, Started{ID: id, Name: req.Name, Workflow: req.Workflow, Key: req.Key})
	return workflow.StartResult{ID: id, Outcome: workflow.StartedNew}, nil
}

// Starts returns the recorded starts.
func (f *FakeManager) Starts() []Started {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Started(nil), f.starts...)
}

// Context returns ctx with the fake manager, for code that starts
// workflows with a context's manager.
func (f *FakeManager) Context(ctx context.Context) context.Context {
	return workflow.WithManager(ctx, f.Manager)
}

func matching[W workflow.Workflow](f *FakeManager, pred []func(W) bool) []W {
	var out []W
	for _, s := range f.Starts() {
		w, ok := s.Workflow.(W)
		if !ok {
			continue
		}
		match := true
		for _, p := range pred {
			match = match && p(w)
		}
		if match {
			out = append(out, w)
		}
	}
	return out
}

// AssertStarted checks that a W was started that matches pred.
func AssertStarted[W workflow.Workflow](t testing.TB, f *FakeManager, pred ...func(W) bool) {
	t.Helper()
	if len(matching(f, pred)) == 0 {
		var w W
		t.Errorf("workflowtest: no matching %T was started (starts: %d)", w, len(f.Starts()))
	}
}

// AssertStartedTimes checks that n matching Ws were started.
func AssertStartedTimes[W workflow.Workflow](t testing.TB, f *FakeManager, n int, pred ...func(W) bool) {
	t.Helper()
	if got := len(matching(f, pred)); got != n {
		var w W
		t.Errorf("workflowtest: %T was started %d times, want %d", w, got, n)
	}
}

// AssertNotStarted checks that no matching W was started.
func AssertNotStarted[W workflow.Workflow](t testing.TB, f *FakeManager, pred ...func(W) bool) {
	t.Helper()
	if got := len(matching(f, pred)); got != 0 {
		var w W
		t.Errorf("workflowtest: %T was started %d times, want none", w, got)
	}
}

// AssertNothingStarted checks that no workflow was started.
func AssertNothingStarted(t testing.TB, f *FakeManager) {
	t.Helper()
	if n := len(f.Starts()); n != 0 {
		t.Errorf("workflowtest: %d workflows were started, want none", n)
	}
}
