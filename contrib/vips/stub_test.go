//go:build !vips

package vips

import (
	"errors"
	"testing"

	"github.com/samehelhawary/golara-framework/image"
)

func TestNotBuilt(t *testing.T) {
	if _, err := New(Options{}); !errors.Is(err, ErrNotBuilt) {
		t.Errorf("New err = %v", err)
	}
	if err := Register(image.NewManager(image.Options{}), Options{}); !errors.Is(err, ErrNotBuilt) {
		t.Errorf("Register err = %v", err)
	}
}
