package foundation

import (
	"testing"

	"github.com/samehelhawary/golara-framework/internal/scaffold"
)

// The golara tool writes the make:*-table migrations without booting an
// application, from the scaffold package's copies of these stubs: they
// must be the application's.
func TestTableStubsMatchTheScaffoldCopies(t *testing.T) {
	want := map[string]string{
		"make:cache-table":         cacheTableStub,
		"make:features-table":      featuresTableStub,
		"make:notifications-table": notificationsTableStub,
		"make:queue-batches-table": batchesTableStub,
		"make:queue-failed-table":  failedQueueTableStub,
		"make:queue-table":         queueTableStub,
		"make:session-table":       sessionTableStub,
		"make:workflow-tables":     workflowTablesStub,
	}
	got := scaffold.TableStubs()
	if len(got) != len(want) {
		t.Errorf("scaffold has %d table commands, want %d", len(got), len(want))
	}
	for name, stub := range want {
		if got[name] != stub {
			t.Errorf("%s: the scaffold stub differs from the application's:\n%s", name, got[name])
		}
	}
}
