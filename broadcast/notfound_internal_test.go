package broadcast

import (
	"fmt"
	"testing"

	"github.com/samehelhawary/golara-framework/routing"
)

// A channel parameter bound through the router's model binding reports a
// missing model with routing.ErrModelNotFound: that denies access (403),
// like ErrNotFound, instead of answering 404.
func TestModelNotFoundDeniesAccess(t *testing.T) {
	if !isNotFound(fmt.Errorf("no order 999: %w", routing.ErrModelNotFound)) {
		t.Error("routing.ErrModelNotFound is not treated as not found")
	}
	if isNotFound(fmt.Errorf("database down")) {
		t.Error("another error is treated as not found")
	}
}
