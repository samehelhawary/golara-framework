package strata

import (
	"testing"

	"github.com/samehelhawary/golara-framework/errors"
)

// The source framework turns ModelNotFoundException into a 404
// HttpException and never reports it.
func TestNotFoundErrorsAreNotReported(t *testing.T) {
	h := errors.NewHandler(nil)
	err := error(&NotFoundError[*testUser]{Model: "User", IDs: []any{1}})
	if h.ShouldReport(err) {
		t.Error("a model-not-found error should not be reported")
	}
	if h.ShouldReport(errors.Errorf("loading: %w", err)) {
		t.Error("a wrapped model-not-found error should not be reported")
	}
}
