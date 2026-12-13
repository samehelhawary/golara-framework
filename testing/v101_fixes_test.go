package testing

import (
	"os"
	"path/filepath"
	stdtesting "testing"
	"time"

	"github.com/samehelhawary/golara-framework/foundation"
)

// Two applications that share a storage path (two tests of one real
// application) each get their own directory for a fake disk, and the
// directory is removed when the test ends.
func TestFakeStorageIsPerTest(t *stdtesting.T) {
	base := t.TempDir()
	registerViews()
	build := func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(base)).WithEnvLookup(noEnv).WithRouting(routes)
	}
	first := NewApp(t, build, Config("app.key", testKey))
	one := FakeStorage(first, "public")
	ctx := first.Context()
	if err := one.PutBytes(ctx, "a.txt", []byte("a")); err != nil {
		t.Fatal(err)
	}

	var root string
	t.Run("another test", func(t *stdtesting.T) {
		second := NewApp(t, build, Config("app.key", testKey))
		two := FakeStorage(second, "public")
		two.AssertEmpty(t)
		if two.Name() != "public" {
			t.Errorf("disk name = %q", two.Name())
		}
		if err := two.PutBytes(second.Context(), "b.txt", []byte("b")); err != nil {
			t.Fatal(err)
		}
		var err error
		if root, err = two.Path(""); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(root, "b.txt")); err != nil {
			t.Fatalf("the fake disk is not on disk at %s: %v", root, err)
		}
		if got, err := two.TemporaryURL(second.Context(), "b.txt", time.Unix(1700000000, 0)); err != nil || got != "http://localhost/b.txt?expiration=1700000000" {
			t.Errorf("temporary URL = %q, %v", got, err)
		}
	})
	// The other test neither emptied this disk nor left its own behind.
	one.AssertExists(t, "a.txt", "a")
	one.AssertMissing(t, "b.txt")
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Errorf("the fake disk of the finished test is still at %s (%v)", root, err)
	}
	if entries, _ := os.ReadDir(filepath.Join(first.StoragePath(), "framework", "testing", "disks")); len(entries) > 0 {
		t.Errorf("fake disks were left under the storage path: %v", entries)
	}

	// Faking a disk again gives an empty one.
	FakeStorage(first, "public").AssertEmpty(t)
}

// DatabaseTransactions(Seed()) seeds inside the test transaction, so the
// seeded rows are rolled back with the test.
func TestDatabaseTransactionsSeed(t *stdtesting.T) {
	path := filepath.Join(t.TempDir(), "tx-seed.sqlite")
	dbApp(t, path, DatabaseMigrations()) // creates the tables; rolled back at the end of this test
	t.Run("seeded", func(t *stdtesting.T) {
		app := dbApp(t, path, DatabaseTransactions(Seed()))
		app.AssertDatabaseHas("db_posts", map[string]any{"title": "seeded"})
	})
	t.Run("named seeder", func(t *stdtesting.T) {
		app := dbApp(t, path, DatabaseTransactions(Seed("TagSeeder")))
		app.AssertDatabaseEmpty("db_posts").AssertDatabaseCount("db_tags", 1)
	})
	// Rolled back with each test.
	dbApp(t, path).AssertDatabaseEmpty("db_posts").AssertDatabaseEmpty("db_tags")
}
