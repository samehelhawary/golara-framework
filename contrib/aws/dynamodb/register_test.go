package dynamodb

import (
	"context"
	"testing"

	"github.com/samehelhawary/golara-framework/bus"
	"github.com/samehelhawary/golara-framework/queue"
)

func TestRegisterDrivers(t *testing.T) {
	// Source: QueueServiceProvider::dynamoFailedJobProvider and
	// BusServiceProvider::registerBatchServices select dynamodb by name.
	RegisterFailedJobs()
	RegisterBatches()
	cfg := map[string]any{"key": "x", "secret": "y", "region": "us-east-1", "endpoint": "http://127.0.0.1:1", "table": "t"}
	p, err := queue.NewFailedJobProvider(queue.FailedConfig{Driver: "dynamodb", Application: "app", Options: cfg}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := p.(*FailedJobProvider); !ok {
		t.Fatalf("failed provider = %T", p)
	}
	f, ok := bus.BatchDriver("dynamodb")
	if !ok {
		t.Fatal("batch driver not registered")
	}
	r, err := f(context.Background(), bus.BatchConfig{Driver: "dynamodb", Application: "app", Options: cfg})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := r.(*BatchRepository); !ok {
		t.Fatalf("batch repository = %T", r)
	}
}
