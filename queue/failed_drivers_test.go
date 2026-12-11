package queue

import (
	"context"
	"testing"
)

func TestExtendFailed(t *testing.T) {
	// Source: QueueServiceProvider::registerFailedJobServices picks the
	// store by queue.failed.driver; Golara drivers register here.
	var got FailedConfig
	ExtendFailed("test-failed", func(_ context.Context, cfg FailedConfig) (FailedJobProvider, error) {
		got = cfg
		return NullFailedJobProvider{}, nil
	})
	t.Cleanup(func() { failedDrivers.Delete("test-failed") })
	p, err := NewFailedJobProvider(FailedConfig{
		Driver: "test-failed", Application: "app", Options: map[string]any{"table": "t"},
	}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := p.(NullFailedJobProvider); !ok || got.Application != "app" || got.Options["table"] != "t" {
		t.Fatalf("provider = %T, cfg = %+v", p, got)
	}
}
