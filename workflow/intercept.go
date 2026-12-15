package workflow

import (
	"context"
	"encoding/json"
	"fmt"
)

// StepInterceptor may answer a step's try instead of its function: it
// returns the try's result (or error) and true, or false to run the
// function. workflowtest's MockStep uses it.
type StepInterceptor func(ctx context.Context, step StepInfo) (result any, err error, handled bool)

// InterceptSteps sets a StepInterceptor, for tests.
func InterceptSteps(fn StepInterceptor) Option { return func(m *Manager) { m.intercept = fn } }

// StartRequest is a start that a StartInterceptor receives.
type StartRequest struct {
	Name     string
	Workflow Workflow
	Key      string // StartOnce's key
}

// StartInterceptor handles starts instead of the manager, for fakes that
// record them (workflowtest.Fake).
type StartInterceptor func(ctx context.Context, req StartRequest) (StartResult, error)

// InterceptStarts sets a StartInterceptor, for tests.
func InterceptStarts(fn StartInterceptor) Option { return func(m *Manager) { m.starts = fn } }

// intercepted wraps a step's function with the manager's interceptor.
func (r *Run) intercepted(fn func(ctx context.Context) (json.RawMessage, error)) func(ctx context.Context) (json.RawMessage, error) {
	if r.m.intercept == nil {
		return fn
	}
	return func(ctx context.Context) (json.RawMessage, error) {
		info, _ := CurrentStep(ctx)
		v, err, ok := r.m.intercept(ctx, info)
		if !ok {
			return fn(ctx)
		}
		if err != nil {
			return nil, err
		}
		b, merr := json.Marshal(v)
		if merr != nil {
			return nil, Fatal(fmt.Errorf("encoding the mocked result: %w", merr))
		}
		return b, nil
	}
}
