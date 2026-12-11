package foundation

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/database/schema"
	"github.com/samehelhawary/golara-framework/events"
)

// failingFlushStore is a store whose flushes fail.
type failingFlushStore struct{ *cache.Memory }

func (failingFlushStore) Flush(context.Context) error      { return errors.New("denied") }
func (failingFlushStore) FlushLocks(context.Context) error { return errors.New("denied") }

// Source: Cache\ClearCommandTest.
func TestCacheClear(t *testing.T) {
	ctx := context.Background()
	a := consoleApp(t)
	var named []string
	events.ListenName(a.Events(), "cache:*", func(_ context.Context, name string, payload any) error {
		p := payload.(CacheClearPayload)
		named = append(named, name+"("+p.Store+";"+strings.Join(p.Tags, ",")+")")
		return nil
	})
	repo, err := a.Cache().Repository()
	if err != nil {
		t.Fatal(err)
	}
	_ = repo.Put(ctx, "k", []byte("v"), time.Minute)

	// testClearWithNoStoreArgument.
	out, code := call(t, a, "cache:clear")
	if code != 0 {
		t.Fatalf("code = %d\n%s", code, out)
	}
	wantContains(t, out, "Application cache cleared successfully.")
	if ok, _ := repo.Has(ctx, "k"); ok {
		t.Error("value kept")
	}
	if strings.Join(named, " ") != "cache:clearing(;) cache:cleared(;)" {
		t.Errorf("named events = %v", named)
	}

	// testClearWithStoreArgumentAndTagsOption: only the tagged values go.
	named = nil
	tagged, _ := repo.Tags("foo")
	_ = tagged.Put(ctx, "t", []byte("1"), time.Minute)
	_ = repo.Put(ctx, "plain", []byte("1"), time.Minute)
	out, code = call(t, a, "cache:clear array --tags=foo,bar")
	if code != 0 {
		t.Fatalf("tags code = %d\n%s", code, out)
	}
	if ok, _ := tagged.Has(ctx, "t"); ok {
		t.Error("tagged value kept")
	}
	if ok, _ := repo.Has(ctx, "plain"); !ok {
		t.Error("untagged value flushed")
	}
	if strings.Join(named, " ") != "cache:clearing(array;foo,bar) cache:cleared(array;foo,bar)" {
		t.Errorf("named events = %v", named)
	}

	// testClearWithInvalidStoreArgument.
	out, code = call(t, a, "cache:clear bar")
	if code == 0 || !strings.Contains(out, "not defined") {
		t.Errorf("invalid store: %d %s", code, out)
	}
	// Tags on a store without tags.
	out, code = call(t, a, "cache:clear database --tags=a")
	if code == 0 || !strings.Contains(out, "does not support tagging") {
		t.Errorf("tags on database: %d %s", code, out)
	}

	// testClearLocksWithNoStoreArgument.
	l := a.Cache().Store
	s, _ := l()
	_, _ = s.Lock("job", time.Minute).Get(ctx)
	out, code = call(t, a, "cache:clear --locks")
	if code != 0 {
		t.Fatalf("locks code = %d\n%s", code, out)
	}
	wantContains(t, out, "Application cache locks cleared successfully.")
	if held, _ := s.Lock("job", time.Minute).IsLocked(ctx); held {
		t.Error("lock kept")
	}
	// testClearLocksCannotBeUsedWithTags.
	out, code = call(t, a, "cache:clear --locks --tags=foo")
	if code != 1 || !strings.Contains(out, "Cache tags cannot be used when clearing locks.") {
		t.Errorf("locks with tags: %d %s", code, out)
	}
	// testClearLocksWillFailWhenNotSupportedByStore.
	out, code = call(t, a, "cache:clear null --locks")
	if code != 1 || !strings.Contains(out, "does not support clearing locks") {
		t.Errorf("locks on null: %d %s", code, out)
	}
	// testClearLocksWillFailWhenFlushLocksFails and a failing flush.
	a.Cache().Set("array", failingFlushStore{cache.NewMemory()})
	out, code = call(t, a, "cache:clear --locks")
	if code != 1 || !strings.Contains(out, "Failed to clear cache locks.") {
		t.Errorf("failing locks: %d %s", code, out)
	}
	out, code = call(t, a, "cache:clear")
	if code != 1 || !strings.Contains(out, "Failed to clear cache.") {
		t.Errorf("failing flush: %d %s", code, out)
	}

	// Prohibited.
	ProhibitCacheClear()
	t.Cleanup(func() { ProhibitCacheClear(false) })
	out, code = call(t, a, "cache:clear")
	if code != 1 || !strings.Contains(out, "prohibited") {
		t.Errorf("prohibited: %d %s", code, out)
	}
}

// Source: Cache\Console\ForgetCommand and PruneStaleTagsCommand.
func TestCacheForgetAndPrune(t *testing.T) {
	ctx := context.Background()
	a := consoleApp(t)
	repo, _ := a.Cache().Repository()
	_ = repo.Put(ctx, "k", []byte("v"), time.Minute)
	out, code := call(t, a, "cache:forget k")
	if code != 0 {
		t.Fatalf("code = %d\n%s", code, out)
	}
	wantContains(t, out, "The [k] key has been removed from the cache.")
	if ok, _ := repo.Has(ctx, "k"); ok {
		t.Error("key kept")
	}
	if _, code := call(t, a, "cache:forget k nope"); code == 0 {
		t.Error("forget on an unknown store succeeded")
	}
	out, code = call(t, a, "cache:prune-stale-tags")
	if code != 0 {
		t.Fatalf("prune code = %d\n%s", code, out)
	}
	wantContains(t, out, "Stale cache tags pruned successfully.")
	if _, code := call(t, a, "cache:prune-stale-tags nope"); code == 0 {
		t.Error("prune on an unknown store succeeded")
	}
}

// Source: Cache\Console\CacheTableCommand (make:cache-table, alias cache:table).
func TestMakeCacheTable(t *testing.T) {
	a := consoleApp(t)
	out, code := call(t, a, "make:cache-table")
	if code != 0 {
		t.Fatalf("code = %d\n%s", code, out)
	}
	wantContains(t, out, "Migration created successfully.")
	files, _ := filepath.Glob(filepath.Join(a.DatabasePath("migrations"), "*_create_cache_table.go"))
	if len(files) != 1 {
		t.Fatalf("files = %v", files)
	}
	got, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	name := strings.TrimSuffix(filepath.Base(files[0]), ".go")
	if want := strings.ReplaceAll(cacheTableStub, "{{ migration }}", name); string(got) != want {
		t.Errorf("migration =\n%s\nwant\n%s", got, want)
	}
	out, code = call(t, a, "cache:table")
	if code != 1 {
		t.Errorf("second run code = %d", code)
	}
	wantContains(t, out, "Migration already exists.")
}

// The stub's tables are the ones cache.Columns and cache.LockColumns build.
func TestCacheTableStubMatchesColumns(t *testing.T) {
	for _, cols := range []func(*schema.Blueprint){cache.Columns, cache.LockColumns} {
		bp := &schema.Blueprint{}
		cols(bp)
		for _, c := range bp.Columns() {
			if !strings.Contains(cacheTableStub, `("`+c.Name+`")`) {
				t.Errorf("stub lacks column %s", c.Name)
			}
		}
	}
}

// The default configuration has the source's file and failover stores,
// and Memo uses the request scope.
func TestCacheDefaults(t *testing.T) {
	a := consoleApp(t)
	repo, err := a.Cache().Repository("file")
	if err != nil {
		t.Fatal(err)
	}
	fs := repo.Store().(*cache.File)
	if fs.Directory() != a.StoragePath("framework", "cache", "data") {
		t.Errorf("file path = %s", fs.Directory())
	}
	if _, err := a.Cache().Store("failover"); err != nil {
		t.Error(err)
	}
	if a.Cache().Events() != a.Events() {
		t.Error("cache events dispatcher")
	}
	ctx := container.WithScope(context.Background(), a.Container().NewScope())
	m1, _ := a.Cache().Memo(ctx)
	m2, _ := a.Cache().Memo(ctx)
	other, _ := a.Cache().Memo(container.WithScope(context.Background(), a.Container().NewScope()))
	if m1 == nil || m1 != m2 || m1 == other {
		t.Error("memo is not per scope")
	}
}
