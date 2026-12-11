package cache

import (
	"context"
	"testing"
	"time"
)

// Source: CacheTaggedCacheTest (the TagSet of taggable stores).
func TestTaggedCache(t *testing.T) {
	ctx, clock := clockCtx()
	r := NewRepository(NewMemory())

	// testCacheCanBeSavedWithMultipleTags.
	ab, err := r.Tags("bop", "zap")
	check(t, err)
	check(t, ab.Put(ctx, "foo", []byte("bar"), 10*time.Second))
	if v, ok := value(ctx, t, ab, "foo"); !ok || v != "bar" {
		t.Errorf("tagged get = %q %v", v, ok)
	}
	if got := ab.TagSet().Names(); len(got) != 2 || got[0] != "bop" {
		t.Errorf("names = %v", got)
	}
	// The tagged key is sha1(namespace):key in the store.
	ns, err := ab.TagSet().Namespace(ctx)
	check(t, err)
	if v, ok, _ := r.store.Get(ctx, taggedKey(ns, "foo")); !ok || string(v) != "bar" {
		t.Errorf("store key = %q %v", v, ok)
	}
	// The untagged key is another key.
	if _, ok := value(ctx, t, r, "foo"); ok {
		t.Error("tagged value seen untagged")
	}

	// testCacheCanBeSetWithDatetimeArgument.
	clock.Travel(11 * time.Second)
	if _, ok := value(ctx, t, ab, "foo"); ok {
		t.Error("tagged value outlived its ttl")
	}

	// testCacheSavedWithMultipleTagsCanBeFlushed.
	check(t, ab.Put(ctx, "foo", []byte("bar"), time.Minute))
	b, _ := r.Tags("zap")
	check(t, b.Put(ctx, "other", []byte("x"), time.Minute))
	only, _ := r.Tags("bam")
	check(t, only.Put(ctx, "kept", []byte("y"), time.Minute))
	check(t, b.Flush(ctx))
	if _, ok := value(ctx, t, ab, "foo"); ok {
		t.Error("value of a flushed tag set kept")
	}
	if _, ok := value(ctx, t, b, "other"); ok {
		t.Error("value of the flushed tag kept")
	}
	if v, _ := value(ctx, t, only, "kept"); v != "y" {
		t.Error("value of another tag flushed")
	}

	// testWithIncrement / testWithDecrement / testTagsWithIncrementCanBeFlushed.
	inc, _ := r.Tags("inc")
	if n := num(t)(inc.Increment(ctx, "n", 2)); n != 2 {
		t.Errorf("increment = %d", n)
	}
	if n := num(t)(inc.Decrement(ctx, "n", 1)); n != 1 {
		t.Errorf("decrement = %d", n)
	}
	check(t, inc.Flush(ctx))
	if n := num(t)(inc.Increment(ctx, "n", 1)); n != 1 {
		t.Errorf("increment after flush = %d", n)
	}

	// testMany / testGetMultiple / testTagsCacheForever.
	many, _ := r.Tags("many")
	check(t, many.PutMany(ctx, map[string][]byte{"a": []byte("1"), "b": []byte("2")}, time.Minute))
	check(t, many.Forever(ctx, "c", []byte("3")))
	got, err := many.Many(ctx, []string{"a", "b", "c", "d"})
	check(t, err)
	if len(got) != 3 || string(got["c"]) != "3" {
		t.Errorf("tagged Many = %q", got)
	}
	added, err := many.Add(ctx, "a", []byte("x"), time.Minute)
	if err != nil || added {
		t.Errorf("tagged add over existing = %v %v", added, err)
	}
	want(t, yes(t)(many.Touch(ctx, "a", time.Hour)), true, "tagged touch")
	want(t, yes(t)(many.Forget(ctx, "a")), true, "tagged forget")

	// Tag ids are kept in the store under tag:{name}:key.
	if _, ok, _ := r.store.Get(ctx, "tag:many:key"); !ok {
		t.Error("tag id not stored")
	}
	ts := NewTagSet(r.store, []string{"many"})
	check(t, ts.Flush(ctx))
	if _, ok, _ := r.store.Get(ctx, "tag:many:key"); ok {
		t.Error("tag id kept after Flush")
	}

	// Remember on tagged repositories keeps tag sets apart.
	x, _ := r.Tags("x")
	y, _ := r.Tags("y")
	vx, _ := x.Remember(ctx, "k", time.Minute, func(context.Context) ([]byte, error) { return []byte("x"), nil })
	vy, _ := y.Remember(ctx, "k", time.Minute, func(context.Context) ([]byte, error) { return []byte("y"), nil })
	if string(vx) != "x" || string(vy) != "y" {
		t.Errorf("tagged remember = %s %s", vx, vy)
	}

	// Null and failover stores support tags too (TaggableStore).
	if _, err := NewRepository(Null{}).Tags("a"); err != nil {
		t.Error(err)
	}
	if id1, id2 := newTagID(ctx), newTagID(ctx); id1 == id2 {
		t.Error("tag ids repeat")
	}
	if leftPad("abc", 2) != "abc" {
		t.Error("leftPad")
	}
}

// Tag set errors surface.
func TestTagSetErrors(t *testing.T) {
	ctx := context.Background()
	r := NewRepository(taggableErrStore{})
	tagged, err := r.Tags("a")
	check(t, err)
	for name, fn := range map[string]func() error{
		"get":     func() error { _, _, err := tagged.Get(ctx, "k"); return err },
		"many":    func() error { _, err := tagged.Many(ctx, []string{"k"}); return err },
		"put":     func() error { return tagged.Put(ctx, "k", nil, time.Minute) },
		"forever": func() error { return tagged.Forever(ctx, "k", nil) },
		"add":     func() error { _, err := tagged.Add(ctx, "k", nil, time.Minute); return err },
		"inc":     func() error { _, err := tagged.Increment(ctx, "k", 1); return err },
		"dec":     func() error { _, err := tagged.Decrement(ctx, "k", 1); return err },
		"touch":   func() error { _, err := tagged.Touch(ctx, "k", time.Minute); return err },
		"forget":  func() error { _, err := tagged.Forget(ctx, "k"); return err },
		"flush":   func() error { return tagged.Flush(ctx) },
		"flexible": func() error {
			_, err := tagged.Flexible(ctx, "k", time.Second, time.Minute, nil)
			return err
		},
		"tag flush": func() error { return NewTagSet(errStore{}, []string{"a"}).Flush(ctx) },
	} {
		if err := fn(); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

type taggableErrStore struct{ errStore }

func (s taggableErrStore) TagSet(names []string) TagSet { return NewTagSet(s, names) }
