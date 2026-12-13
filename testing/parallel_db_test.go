package testing

import (
	"fmt"
	stdtesting "testing"

	"github.com/samehelhawary/golara-framework/database/strata"
)

// Strata uses the database of the application in the context, not the
// one booted last: apps that run side by side (parallel tests) each see
// their own database.
func TestStrataUsesTheAppOfTheContext(t *stdtesting.T) {
	first := dbApp(t, ":memory:", RefreshDatabase())
	second := dbApp(t, ":memory:", RefreshDatabase()) // the default now

	if err := strata.Create(first.Context(), &dbPost{Title: "first"}); err != nil {
		t.Fatal(err)
	}
	first.AssertDatabaseHas("db_posts", map[string]any{"title": "first"})
	second.AssertDatabaseEmpty("db_posts")
	n, err := strata.Query[*dbPost](first.Context()).Count(first.Context())
	if err != nil || n != 1 {
		t.Fatalf("count on the first app: %d %v", n, err)
	}
}

func TestParallelAppsWithStrata(t *stdtesting.T) {
	for i := range 4 {
		t.Run(fmt.Sprint(i), func(t *stdtesting.T) {
			t.Parallel()
			opt := RefreshDatabase()
			if i%2 == 1 {
				opt = DatabasePerTest()
			}
			app := dbApp(t, ":memory:", opt)
			for range 3 {
				if err := strata.Create(app.Context(), &dbPost{Title: "p"}); err != nil {
					t.Fatal(err)
				}
			}
			app.AssertDatabaseCount("db_posts", 3)
		})
	}
}
