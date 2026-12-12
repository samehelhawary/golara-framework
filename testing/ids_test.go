package testing

import (
	stdtesting "testing"

	"github.com/samehelhawary/golara-framework/support/str"
)

func TestFreezeIDsAreScopedToTheApp(t *stdtesting.T) {
	t.Parallel()
	app := NewApp(t, nil)
	u, l := app.FreezeUUIDs(), app.FreezeULIDs()
	ctx := app.Context()
	if str.UUIDFor(ctx) != u || str.OrderedUUIDFor(ctx) != u || str.ULIDFor(ctx) != l {
		t.Error("the App's context does not use the frozen IDs")
	}
	if str.UUID() == u || str.ULID() == l {
		t.Error("FreezeUUIDs and FreezeULIDs must not change the process-wide generators")
	}
}
