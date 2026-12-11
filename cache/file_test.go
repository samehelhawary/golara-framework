package cache

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func fileEnv(t *testing.T) env {
	return fakeEnv(t, NewFile(FileOptions{Path: t.TempDir()}))
}

func TestFileStore(t *testing.T) {
	runScenarios(t, fileEnv)
}

// Source: CacheFileStoreTest (the file format and layout).
func TestFileFormat(t *testing.T) {
	e := fileEnv(t)
	s, ctx := e.store.(*File), e.ctx

	// testNullIsReturnedIfFileDoesntExist.
	if _, ok, err := s.Get(ctx, "foo"); ok || err != nil {
		t.Fatalf("missing = %v %v", ok, err)
	}
	// testPutCreatesMissingDirectories / testStoreItemProperlyStoresValues: the
	// sha1 path split in two levels, the ten-digit expiration then the value.
	check(t, s.Put(ctx, "foo", []byte("Hello World"), 10*time.Second))
	path := s.Path("foo")
	if want := filepath.Join(s.Directory(), "0b", "ee", "0beec7b5ea3f0fdbc95d0dd47f3c5bc275da8a33"); path != want {
		t.Errorf("path = %s, want %s", path, want)
	}
	raw, err := os.ReadFile(path)
	check(t, err)
	if want := "1767225610Hello World"; string(raw) != want {
		t.Errorf("file = %q, want %q", raw, want)
	}
	// testPutWillConsiderZeroAsEternalTime / testForeversAreStoredWithHighTimestamp.
	check(t, s.Forever(ctx, "forever", []byte("v")))
	raw, _ = os.ReadFile(s.Path("forever"))
	if string(raw) != "9999999999v" {
		t.Errorf("forever file = %q", raw)
	}
	// testPutWillConsiderBigValuesAsEternalTime.
	check(t, s.Put(ctx, "big", []byte("v"), 290*365*24*time.Hour))
	raw, _ = os.ReadFile(s.Path("big"))
	if string(raw) != "9999999999v" {
		t.Errorf("big ttl file = %q", raw)
	}
	// testPutPadsShortTimestampsToTenDigits / testGetPayloadReadsZeroPaddedTimestampsCorrectly.
	if got := string(fileContents(123, []byte("x"))); got != "0000000123x" {
		t.Errorf("padding = %q", got)
	}
	check(t, os.WriteFile(s.Path("foo"), []byte("0000000001old"), 0o600))
	if _, ok, _ := s.Get(ctx, "foo"); ok {
		t.Error("past padded timestamp read as live")
	}
	// testExpiredItemsReturnNullAndGetDeleted.
	if _, err := os.Stat(s.Path("foo")); !os.IsNotExist(err) {
		t.Error("expired file kept")
	}
	// A broken file is a miss.
	check(t, os.MkdirAll(filepath.Dir(s.Path("broken")), 0o750))
	check(t, os.WriteFile(s.Path("broken"), []byte("abc"), 0o600))
	if _, ok, _ := s.Get(ctx, "broken"); ok {
		t.Error("broken file read")
	}

	// testIncrementDoesNotExtendCacheLife / testForeversAreNotRemovedOnIncrement.
	check(t, s.Put(ctx, "n", []byte("1"), 10*time.Second))
	before, _ := os.ReadFile(s.Path("n"))
	if n := num(t)(s.Increment(ctx, "n", 4)); n != 5 {
		t.Errorf("increment = %d", n)
	}
	after, _ := os.ReadFile(s.Path("n"))
	if string(before[:10]) != string(after[:10]) || string(after[10:]) != "5" {
		t.Errorf("increment changed the expiration: %q -> %q", before, after)
	}
	check(t, s.Forever(ctx, "fn", []byte("1")))
	_, _ = s.Increment(ctx, "fn", 1)
	raw, _ = os.ReadFile(s.Path("fn"))
	if string(raw) != "99999999992" {
		t.Errorf("forever increment = %q", raw)
	}
	// testRemoveDeletesFileDoesntExist / testItHandlesForgettingNonFlexibleKeys and the
	// flexible creation key going with its key.
	check(t, s.Put(ctx, FlexibleCreatedKeyPrefix+"fx", []byte("1"), time.Minute))
	check(t, s.Put(ctx, "fx", []byte("v"), time.Minute))
	want(t, yes(t)(s.Forget(ctx, "fx")), true, "forget")
	if _, ok, _ := s.Get(ctx, FlexibleCreatedKeyPrefix+"fx"); ok {
		t.Error("flexible creation time kept")
	}
	want(t, yes(t)(s.Forget(ctx, "fx")), false, "forget missing")

	// testFlushCleansDirectory: directories go, loose files stay.
	check(t, os.WriteFile(filepath.Join(s.Directory(), ".gitignore"), []byte("*"), 0o600))
	check(t, s.Flush(ctx))
	entries, _ := os.ReadDir(s.Directory())
	if len(entries) != 1 || entries[0].Name() != ".gitignore" {
		t.Errorf("after flush: %v", entries)
	}
	// testFlushIgnoreNonExistingDirectory.
	check(t, NewFile(FileOptions{Path: filepath.Join(s.Directory(), "none")}).Flush(ctx))
}

// Source: CacheFileStoreTest::testStoreItemProperlySetsPermissions.
func TestFilePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no unix permissions on windows")
	}
	e := fakeEnv(t, NewFile(FileOptions{Path: t.TempDir(), Permission: 0o640}))
	s := e.store.(*File)
	check(t, s.Put(e.ctx, "p", []byte("v"), 0))
	st, err := os.Stat(s.Path("p"))
	check(t, err)
	if st.Mode().Perm()&^0o640 != 0 {
		t.Errorf("mode = %v", st.Mode().Perm())
	}
}

// Source: CacheFileStoreTest::testHasSeparateLockStore… / testFlushingLocksCleansDirectory /
// testFlushLocksThrowsExceptionWhenLockDirectoryIsSame, FileCacheLockTest.
func TestFileLocks(t *testing.T) {
	dir := t.TempDir()
	same := NewFile(FileOptions{Path: dir, LockPath: dir})
	if same.HasSeparateLockStore() || NewFile(FileOptions{Path: dir}).HasSeparateLockStore() {
		t.Error("same directory reported separate")
	}
	e := fakeEnv(t, same)
	if err := same.FlushLocks(e.ctx); !errors.Is(err, ErrLocksShared) {
		t.Errorf("FlushLocks on shared dir = %v", err)
	}

	locks := filepath.Join(t.TempDir(), "locks")
	s := NewFile(FileOptions{Path: dir, LockPath: locks})
	if !s.HasSeparateLockStore() {
		t.Error("separate lock dir not reported")
	}
	e = fakeEnv(t, s)
	l := s.Lock("job", time.Minute)
	want(t, yes(t)(l.Get(e.ctx)), true, "get")
	// The lock file holds the owner serialized as a PHP string.
	raw, err := os.ReadFile(s.locks.Path("file-store-lock:job"))
	check(t, err)
	if !strings.HasSuffix(string(raw), `s:`+itoa(len(l.Owner()))+`:"`+l.Owner()+`";`) {
		t.Errorf("lock file = %q", raw)
	}
	// testCacheRememberReturnsValueWhenLockWithSameKeyExists.
	check(t, s.Put(e.ctx, "job", []byte("value"), time.Minute))
	if v, _, _ := s.Get(e.ctx, "job"); string(v) != "value" {
		t.Errorf("value beside lock = %q", v)
	}
	// testLockCannotBeRefreshedByAnotherOwner.
	want(t, yes(t)(s.RestoreLock("job", "other").Refresh(e.ctx)), false, "refresh by another owner")
	want(t, yes(t)(s.RestoreLock("job", "x").Refresh(e.ctx)), false, "refresh missing")
	want(t, yes(t)(s.RestoreLock("none", "x").Refresh(e.ctx)), false, "refresh no file")
	check(t, s.FlushLocks(e.ctx))
	want(t, yes(t)(l.IsLocked(e.ctx)), false, "locked after flush")
	if v, _, _ := s.Get(e.ctx, "job"); string(v) != "value" {
		t.Error("FlushLocks removed values")
	}
	// testFlushingLocksIgnoreNonExistingDirectory.
	check(t, NewFile(FileOptions{Path: dir, LockPath: filepath.Join(dir, "x", "y")}).FlushLocks(e.ctx))
}

func itoa(n int) string { return strconv.Itoa(n) }

// Concurrent adds and increments on one file are atomic (the file
// locks): FileCacheLockTest::testConcurrentLocksAreReleasedSafely.
func TestFileConcurrent(t *testing.T) {
	e := fileEnv(t)
	s, ctx := e.store.(*File), e.ctx
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		added int
	)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 25 {
				if _, err := s.Increment(ctx, "n", 1); err != nil {
					t.Error(err)
				}
			}
			if ok, _ := s.Add(ctx, "once", []byte("v"), time.Minute); ok {
				mu.Lock()
				added++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if v, _, _ := s.Get(ctx, "n"); string(v) != "200" {
		t.Errorf("n = %s", v)
	}
	if added != 1 {
		t.Errorf("added %d times", added)
	}
}

// PHP-compatible values: a value the source framework's file store
// wrote is read back (PHPCodec), and the other way round.
func TestFilePHPValues(t *testing.T) {
	e := fakeEnv(t, NewFile(FileOptions{Path: t.TempDir(), PHPValues: true}))
	s := e.store.(*File)
	r := NewRepository(s, WithCodec(PHPCodec{}))
	check(t, os.MkdirAll(filepath.Dir(s.Path("greeting")), 0o750))
	check(t, os.WriteFile(s.Path("greeting"), []byte(`9999999999s:5:"hello";`), 0o600))
	if v, ok, err := Get[string](e.ctx, r, "greeting"); err != nil || !ok || v != "hello" {
		t.Errorf("greeting = %q %v %v", v, ok, err)
	}
	check(t, Put(e.ctx, r, "count", 41, time.Minute))
	if n := num(t)(r.Increment(e.ctx, "count", 1)); n != 42 {
		t.Errorf("increment = %d", n)
	}
	raw, _ := os.ReadFile(s.Path("count"))
	if !strings.HasSuffix(string(raw), "i:42;") {
		t.Errorf("count file = %q", raw)
	}
	if n, _, _ := Get[int](e.ctx, r, "count"); n != 42 {
		t.Errorf("count = %d", n)
	}
}
