package cache

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/events"
)

// countingStore counts the reads that reach the store.
type countingStore struct {
	*Memory
	gets, manys int
}

func (s *countingStore) Get(ctx context.Context, key string) ([]byte, bool, error) {
	s.gets++
	return s.Memory.Get(ctx, key)
}

func (s *countingStore) Many(ctx context.Context, keys []string) (map[string][]byte, error) {
	s.manys++
	return s.Memory.Many(ctx, keys)
}

func (s *countingStore) TagSet(names []string) TagSet { return NewTagSet(s, names) }

// Source: Integration\Cache\MemoizedStoreTest.
func TestMemoized(t *testing.T) {
	ctx := context.Background()
	store := &countingStore{Memory: NewMemory()}
	inner := NewRepository(store)
	memo := NewRepository(NewMemoized(inner))

	// test_it_can_memoize_when_retrieving_single_value.
	check(t, inner.Put(ctx, "name", []byte("Tim"), time.Minute))
	for range 3 {
		if v, ok := value(ctx, t, memo, "name"); !ok || v != "Tim" {
			t.Fatalf("memo get = %q", v)
		}
	}
	if store.gets != 1 {
		t.Errorf("store reads = %d", store.gets)
	}
	// Changes by others are not seen.
	check(t, inner.Put(ctx, "name", []byte("Taylor"), time.Minute))
	if v, _ := value(ctx, t, memo, "name"); v != "Tim" {
		t.Errorf("memoized value = %q", v)
	}
	// test_null_values_are_memoized_when_retrieving_single_value.
	_, _ = value(ctx, t, memo, "nope")
	_, _ = value(ctx, t, memo, "nope")
	if store.gets != 2 {
		t.Errorf("missing key read %d times", store.gets-1)
	}
	// test_it_can_retrieve_already_memoized_and_not_yet_memoized_values_when_retrieving_multiple_values.
	check(t, inner.Put(ctx, "age", []byte("30"), time.Minute))
	got, err := memo.Many(ctx, []string{"name", "age", "nope", "other"})
	check(t, err)
	if len(got) != 2 || string(got["name"]) != "Tim" || string(got["age"]) != "30" {
		t.Errorf("Many = %q", got)
	}
	got, _ = memo.Many(ctx, []string{"name", "age", "other"})
	if store.manys != 1 || len(got) != 2 {
		t.Errorf("Many reached the store %d times: %q", store.manys, got)
	}
	// test_put_forgets_memoized_value and the other writes.
	writes := map[string]func(){
		"put":      func() { check(t, memo.Put(ctx, "name", []byte("A"), time.Minute)) },
		"put many": func() { check(t, memo.PutMany(ctx, map[string][]byte{"name": []byte("B")}, time.Minute)) },
		"forever":  func() { check(t, memo.Forever(ctx, "name", []byte("C"))) },
		"add":      func() { _, _ = memo.Forget(ctx, "name"); _, _ = memo.Add(ctx, "name", []byte("D"), time.Minute) },
		"touch": func() {
			_, _ = memo.Touch(ctx, "name", time.Hour)
			check(t, inner.Put(ctx, "name", []byte("E"), time.Minute))
		},
		"increment": func() { _, _ = memo.Increment(ctx, "num", 1) },
		"decrement": func() { _, _ = memo.Decrement(ctx, "num", 1) },
	}
	for name, w := range writes {
		before, _ := value(ctx, t, memo, "name")
		_, _ = value(ctx, t, memo, "num")
		w()
		after, _ := value(ctx, t, memo, "name")
		direct, _ := value(ctx, t, inner, "name")
		if name != "increment" && name != "decrement" && name != "touch" && after != direct {
			t.Errorf("%s: memo %q after write, store %q (before %q)", name, after, direct, before)
		}
	}
	if n, _ := value(ctx, t, memo, "num"); n != "0" {
		t.Errorf("num = %q", n)
	}
	// test_forget_forgets_memoized_value / test_flush_forgets_memoized_value.
	_, _ = memo.Forget(ctx, "name")
	if _, ok := value(ctx, t, memo, "name"); ok {
		t.Error("forgotten value memoized")
	}
	check(t, inner.Put(ctx, "name", []byte("F"), time.Minute))
	_, _ = value(ctx, t, memo, "name")
	check(t, memo.Flush(ctx))
	if _, ok := value(ctx, t, inner, "name"); ok {
		t.Error("flush did not reach the store")
	}

	// test_it_supports_with_flexible.
	fv, err := memo.Flexible(ctx, "flex", time.Second, time.Minute, func(context.Context) ([]byte, error) { return []byte("f"), nil })
	if err != nil || string(fv) != "f" {
		t.Errorf("memo flexible = %q %v", fv, err)
	}
	if v, _ := value(ctx, t, inner, "flex"); v != "f" {
		t.Errorf("flexible value in the store = %q", v)
	}

	// test_it_supports_restore_lock / locks of the underlying store.
	l, err := memo.Lock("job", time.Minute)
	check(t, err)
	want(t, yes(t)(l.Get(ctx)), true, "lock")
	rl, _ := memo.RestoreLock("job", l.Owner())
	want(t, yes(t)(rl.IsOwnedByCurrentProcess(ctx)), true, "restored")
	if !memo.SupportsFlushingLocks() || !memo.store.(*Memoized).HasSeparateLockStore() {
		t.Error("lock flushing support")
	}
	check(t, memo.FlushLocks(ctx))
	if memo.store.(*Memoized).Repository() != inner {
		t.Error("Repository")
	}

	// test_it_throws_when_underlying_store_does_not_support_locks.
	plain := NewRepository(NewMemoized(NewRepository(plainStore{NewMemory()})))
	pl, _ := plain.Lock("x", 0)
	if _, err := pl.Get(ctx); !errors.Is(err, ErrLocksNotSupported) {
		t.Errorf("lock on a lockless store = %v", err)
	}
	if err := plain.FlushLocks(ctx); !errors.Is(err, ErrFlushLocksNotSupported) {
		t.Errorf("FlushLocks = %v", err)
	}
	if plain.store.(*Memoized).HasSeparateLockStore() {
		t.Error("HasSeparateLockStore on a lockless store")
	}
	for _, fn := range []func() error{
		func() error { _, err := pl.Release(ctx); return err },
		func() error { return pl.ForceRelease(ctx) },
		func() error { _, err := pl.IsLocked(ctx); return err },
		func() error { _, err := pl.Refresh(ctx); return err },
	} {
		if !errors.Is(fn(), ErrLocksNotSupported) {
			t.Error("unsupported lock op succeeded")
		}
	}
	// test_error_thrown_when_tags_not_supported.
	if _, err := plain.Tags("a"); !errors.Is(err, ErrTagsNotSupported) {
		t.Errorf("Tags on a non-taggable memo = %v", err)
	}

	// Errors from the Repository surface.
	bad := NewRepository(NewMemoized(NewRepository(errStore{})))
	if _, _, err := bad.Get(ctx, "a"); err == nil {
		t.Error("Get error lost")
	}
	if _, err := bad.Many(ctx, []string{"a"}); err == nil {
		t.Error("Many error lost")
	}
}

// Source: Integration\Cache\MemoizedTaggedCacheTest.
func TestMemoizedTags(t *testing.T) {
	ctx := context.Background()
	store := &countingStore{Memory: NewMemory()}
	inner := NewRepository(store)
	memo := NewRepository(NewMemoized(inner))
	if !memo.SupportsTags() {
		t.Error("memo SupportsTags")
	}

	// test_it_can_memoize_with_tags_when_retrieving_single_value.
	tagged, err := memo.Tags("people")
	check(t, err)
	again, _ := memo.Tags("people")
	if tagged != again {
		t.Error("tag sets not shared (test_scalar_and_array_tag_names_share_the_same_memoized_cache)")
	}
	check(t, tagged.Put(ctx, "name", []byte("Tim"), time.Minute))
	reads := store.gets
	_, _ = value(ctx, t, tagged, "name")
	_, _ = value(ctx, t, tagged, "name")
	if store.gets-reads > 2 { // the tag id and the value, once
		t.Errorf("tagged reads = %d", store.gets-reads)
	}
	// test_it_keeps_memoized_values_isolated_between_tag_sets.
	other, _ := memo.Tags("other")
	if _, ok := value(ctx, t, other, "name"); ok {
		t.Error("value seen through another tag set")
	}
	// test_it_can_increment_and_decrement_memoized_values_with_tags /
	// test_put_many_for_tagged_memo_driver / test_it_can_forget_memoized_values_with_tags.
	if n := num(t)(tagged.Increment(ctx, "n", 3)); n != 3 {
		t.Errorf("tagged increment = %d", n)
	}
	_, _ = value(ctx, t, tagged, "n")
	if n := num(t)(tagged.Decrement(ctx, "n", 1)); n != 2 {
		t.Errorf("tagged decrement = %d", n)
	}
	if v, _ := value(ctx, t, tagged, "n"); v != "2" {
		t.Errorf("memoized counter = %q", v)
	}
	check(t, tagged.PutMany(ctx, map[string][]byte{"p1": []byte("a"), "p2": []byte("b")}, time.Minute))
	got, _ := tagged.Many(ctx, []string{"p1", "p2"})
	if len(got) != 2 {
		t.Errorf("tagged put many = %q", got)
	}
	_, _ = tagged.Forget(ctx, "p1")
	if _, ok := value(ctx, t, tagged, "p1"); ok {
		t.Error("forgotten tagged value memoized")
	}

	// test_flushing_tags_forgets_values_memoized_by_overlapping_tag_sets.
	both, _ := memo.Tags("people", "admins")
	check(t, both.Put(ctx, "role", []byte("admin"), time.Minute))
	_, _ = value(ctx, t, both, "role")
	check(t, tagged.Flush(ctx))
	if _, ok := value(ctx, t, tagged, "name"); ok {
		t.Error("flushed tagged value memoized")
	}
	if _, ok := value(ctx, t, both, "role"); ok {
		t.Error("overlapping tag set value memoized after flush")
	}
	// test_it_flushes_tagged_memoized_values_when_the_store_is_flushed.
	check(t, tagged.Put(ctx, "name", []byte("Tim"), time.Minute))
	_, _ = value(ctx, t, tagged, "name")
	check(t, memo.Flush(ctx))
	if _, ok := value(ctx, t, tagged, "name"); ok {
		t.Error("tagged value memoized after store flush")
	}
	// The memo of a non-taggable store fails.
	db := NewRepository(NewMemoized(NewRepository(plainStore{NewMemory()})))
	if db.SupportsTags() != true {
		t.Error("memo reports tags by itself")
	}
}

// Source: Integration\Cache\MemoizedStoreTest::test_it_resets_cache_store_with_scoped_instances
// and test_it_dispatches_decorated_driver_events_only.
func TestManagerMemo(t *testing.T) {
	m := NewManager(Config{Default: "array"}, nil, nil)
	d := events.New()
	rec := &recorder{}
	listenAll(d, rec)
	m.SetEvents(d)
	if m.Events() != d {
		t.Error("Events")
	}

	// Without a scope, each call is a new memo.
	ctx := context.Background()
	a, err := m.Memo(ctx)
	check(t, err)
	b, _ := m.Memo(ctx)
	if a == b {
		t.Error("memo shared without a scope")
	}
	// With WithMemos, the memo is shared for that context.
	mctx := WithMemos(ctx)
	a, _ = m.Memo(mctx)
	b, _ = m.Memo(mctx, "array")
	if a != b {
		t.Error("memo not shared in a WithMemos context")
	}
	check(t, a.Put(mctx, "k", []byte("v"), time.Minute))
	rec.take()
	_, _ = value(mctx, t, a, "k")
	_, _ = value(mctx, t, a, "k")
	if got := rec.take(); got != "retrieving:k hit:k=v" {
		t.Errorf("events = %q (only the decorated repository's, once)", got)
	}

	// In a container scope, one memo per scope.
	c := container.New()
	container.Scoped(c, func(container.Resolver) (*Memos, error) { return NewMemos(), nil })
	s1, s2 := c.NewScope(), c.NewScope()
	m1, _ := m.Memo(container.WithScope(ctx, s1))
	m1b, _ := m.Memo(container.WithScope(ctx, s1))
	m2, _ := m.Memo(container.WithScope(ctx, s2))
	if m1 != m1b || m1 == m2 {
		t.Error("scoped memo")
	}
	if _, err := m.Memo(ctx, "missing"); err == nil {
		t.Error("memo of an unknown store")
	}
}
