package cache

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/filesystem"
)

func TestStorageStore(t *testing.T) {
	runScenarios(t, func(t *testing.T) env {
		return fakeEnv(t, NewStorage(filesystem.NewMemory(), StorageOptions{Directory: "cache"}))
	})
}

func TestStorageStoreOnLocalDisk(t *testing.T) {
	runScenarios(t, func(t *testing.T) env {
		l, err := filesystem.NewLocal(filesystem.LocalOptions{Root: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		return fakeEnv(t, NewStorage(l, StorageOptions{}))
	})
}

// Source: CacheStorageStoreTest.
func TestStorageStoreSource(t *testing.T) {
	disk := filesystem.NewMemory()
	e := fakeEnv(t, NewStorage(disk, StorageOptions{Directory: "/cache/", Prefix: "prefix:"}))
	s, ctx := e.store.(*Storage), e.ctx
	exists := func(p string) bool {
		ok, err := disk.Exists(ctx, p)
		check(t, err)
		return ok
	}

	// testValuesCanBeStoredAndRetrieved
	check(t, s.Put(ctx, "foo", []byte("bar"), time.Minute))
	if v, ok, _ := s.Get(ctx, "foo"); !ok || string(v) != "bar" {
		t.Errorf("Get = %q %v", v, ok)
	}
	if !strings.HasPrefix(s.Path("foo"), "cache/") || s.Directory() != "cache" || s.Disk() != filesystem.Disk(disk) {
		t.Errorf("Path = %q", s.Path("foo"))
	}
	raw, _ := disk.Get(ctx, s.Path("foo"))
	if len(raw) != 13 || string(raw[10:]) != "bar" {
		t.Errorf("file format = %q", raw)
	}

	// testExpiredItemsReturnNullAndGetDeleted
	check(t, s.Put(ctx, "short", []byte("bar"), time.Second))
	e.travel(2 * time.Second)
	if _, ok, _ := s.Get(ctx, "short"); ok {
		t.Error("expired value returned")
	}
	if exists(s.Path("short")) {
		t.Error("expired file kept")
	}

	// testAddDoesNotOverwriteExistingValues
	if ok, _ := s.Add(ctx, "add", []byte("bar"), time.Minute); !ok {
		t.Error("first Add")
	}
	if ok, _ := s.Add(ctx, "add", []byte("baz"), time.Minute); ok {
		t.Error("second Add")
	}

	// testIncrementAndDecrementRetainExpiration
	check(t, s.Put(ctx, "n", []byte("5"), time.Minute))
	if n, _ := s.Increment(ctx, "n", 2); n != 7 {
		t.Errorf("Increment = %d", n)
	}
	if n, _ := s.Decrement(ctx, "n", 3); n != 4 {
		t.Errorf("Decrement = %d", n)
	}
	e.travel(61 * time.Second)
	if _, ok, _ := s.Get(ctx, "n"); ok {
		t.Error("Increment did not keep the expiration")
	}

	// testTouchUpdatesExpiration
	check(t, s.Put(ctx, "touch", []byte("bar"), 2*time.Second))
	e.travel(time.Second)
	if ok, _ := s.Touch(ctx, "touch", time.Minute); !ok {
		t.Error("Touch")
	}
	e.travel(2 * time.Second)
	if _, ok, _ := s.Get(ctx, "touch"); !ok {
		t.Error("Touch did not extend")
	}

	// testForgetRemovesFlexibleCreatedKeyOnlyWhenParentIsForgotten
	check(t, s.Put(ctx, FlexibleCreatedKeyPrefix+"fx", []byte("1"), time.Minute))
	if ok, _ := s.Forget(ctx, "fx"); ok {
		t.Error("Forget of a missing key")
	}
	if !exists(s.Path(FlexibleCreatedKeyPrefix + "fx")) {
		t.Error("flexible key removed without its parent")
	}
	check(t, s.Put(ctx, "fx", []byte("bar"), time.Minute))
	if ok, _ := s.Forget(ctx, "fx"); !ok {
		t.Error("Forget")
	}
	if exists(s.Path("fx")) || exists(s.Path(FlexibleCreatedKeyPrefix+"fx")) {
		t.Error("Forget left files")
	}

	// testFlushRemovesScopedDirectory
	check(t, disk.Put(ctx, "other/file", strings.NewReader("value")))
	check(t, s.Flush(ctx))
	if _, ok, _ := s.Get(ctx, "foo"); ok {
		t.Error("Flush kept a value")
	}
	if !exists("other/file") {
		t.Error("Flush removed a file outside its directory")
	}

	// A broken file is a miss and is removed.
	check(t, disk.Put(ctx, s.Path("broken"), strings.NewReader("xx")))
	if _, ok, _ := s.Get(ctx, "broken"); ok || exists(s.Path("broken")) {
		t.Error("broken file")
	}
}

func TestStorageStoreFlushWithoutDirectory(t *testing.T) {
	ctx := context.Background()
	disk := filesystem.NewMemory()
	s := NewStorage(disk, StorageOptions{PHPValues: true})
	check(t, s.Put(ctx, "a", []byte("1"), 0))
	if n, _ := s.Increment(ctx, "c", 3); n != 3 {
		t.Errorf("Increment = %d", n)
	}
	if v, _, _ := s.Get(ctx, "c"); string(v) != "i:3;" {
		t.Errorf("PHP counter = %q", v)
	}
	check(t, s.Flush(ctx))
	for fi, err := range disk.List(ctx, "", true) {
		check(t, err)
		if !fi.IsDir {
			t.Errorf("Flush kept %s", fi.Path)
		}
	}
	l := s.RestoreLock("l", "me")
	if l.Owner() != "me" {
		t.Error("RestoreLock owner")
	}
	if ok, _ := l.Refresh(ctx); ok {
		t.Error("Refresh of a lock not held")
	}
	if ok, _ := l.Get(ctx); !ok {
		t.Fatal("Get")
	}
	if ok, _ := l.Refresh(ctx, time.Minute); !ok {
		t.Error("Refresh of a held lock")
	}
}
