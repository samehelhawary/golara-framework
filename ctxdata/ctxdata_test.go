package ctxdata

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"math"
	"testing"
)

var bg = context.Background()

func TestAddAndGet(t *testing.T) {
	// Source: ContextTest::test_it_can_set_values, test_it_is_simple_key_value_system
	ctx := Add(bg, "string", "string")
	ctx = Add(ctx, "int", 5)
	ctx = Add(ctx, "nil", nil)
	ctx = AddMany(ctx, map[string]any{"b": 2, "a": 1})

	if v, ok := Get(ctx, "string"); !ok || v != "string" {
		t.Errorf("Get(string) = %v, %v", v, ok)
	}
	if v, ok := Value[int](ctx, "int"); !ok || v != 5 {
		t.Errorf("Value[int] = %v, %v", v, ok)
	}
	if _, ok := Value[string](ctx, "int"); ok {
		t.Error("Value with wrong type should fail")
	}
	if !Has(ctx, "nil") || Missing(ctx, "nil") {
		t.Error("nil value should count as set")
	}
	if Has(ctx, "missing") || !Missing(ctx, "missing") {
		t.Error("missing key reported as set")
	}
	want := map[string]any{"string": "string", "int": 5, "nil": nil, "a": 1, "b": 2}
	if !maps.Equal(All(ctx), want) {
		t.Errorf("All = %v", All(ctx))
	}
	// Insertion order: AddMany adds new keys sorted.
	var keys []string
	Each(ctx, func(k string, _ any) { keys = append(keys, k) })
	if got := []string{"string", "int", "nil", "a", "b"}; !equalStrings(keys, got) {
		t.Errorf("order = %v, want %v", keys, got)
	}
	if Len(ctx) != 5 {
		t.Errorf("Len = %d", Len(ctx))
	}
}

func TestImmutability(t *testing.T) {
	parent := Add(bg, "a", 1)
	child := Add(parent, "a", 2)
	child = Add(child, "b", 3)
	if v, _ := Get(parent, "a"); v != 1 {
		t.Errorf("parent changed: a = %v", v)
	}
	if Has(parent, "b") {
		t.Error("parent gained key b")
	}
	if v, _ := Get(child, "a"); v != 2 {
		t.Errorf("child a = %v", v)
	}
}

func TestAddIf(t *testing.T) {
	// Source: ContextTest::test_it_can_add_values_when_not_already_present
	ctx := Add(bg, "foo", 1)
	ctx = AddIf(ctx, "foo", 2)
	ctx = AddIf(ctx, "bar", 3)
	ctx = AddHidden(ctx, "h", 1)
	ctx = AddHiddenIf(ctx, "h", 2)
	ctx = AddHiddenIf(ctx, "h2", 3)
	if v, _ := Get(ctx, "foo"); v != 1 {
		t.Error("AddIf overwrote")
	}
	if v, _ := Get(ctx, "bar"); v != 3 {
		t.Error("AddIf did not add")
	}
	if v, _ := GetHidden(ctx, "h"); v != 1 {
		t.Error("AddHiddenIf overwrote")
	}
	if v, _ := GetHidden(ctx, "h2"); v != 3 {
		t.Error("AddHiddenIf did not add")
	}
}

func TestHidden(t *testing.T) {
	// Source: ContextTest::test_it_can_add_hidden
	ctx := AddHidden(bg, "secret", "s")
	ctx = AddHiddenMany(ctx, map[string]any{"x": 1})
	if Has(ctx, "secret") {
		t.Error("hidden key visible")
	}
	if !HasHidden(ctx, "secret") || MissingHidden(ctx, "secret") {
		t.Error("hidden key missing")
	}
	if !maps.Equal(AllHidden(ctx), map[string]any{"secret": "s", "x": 1}) {
		t.Errorf("AllHidden = %v", AllHidden(ctx))
	}
	if len(All(ctx)) != 0 || Attrs(ctx) != nil {
		t.Error("hidden data leaked into visible data")
	}
	ctx = ForgetHidden(ctx, "x")
	if HasHidden(ctx, "x") {
		t.Error("ForgetHidden failed")
	}
}

func TestOnlyExceptForget(t *testing.T) {
	// Source: ContextTest::test_it_can_retrieve_subset_of_context,
	// test_it_can_exclude_subset_of_context, test_it_can_exclude_subset_of_hidden_context
	ctx := AddMany(bg, map[string]any{"a": 1, "b": 2, "c": 3})
	ctx = AddHiddenMany(ctx, map[string]any{"x": 1, "y": 2})
	if !maps.Equal(Only(ctx, "a", "c", "z"), map[string]any{"a": 1, "c": 3}) {
		t.Errorf("Only = %v", Only(ctx, "a", "c", "z"))
	}
	if !maps.Equal(Except(ctx, "a"), map[string]any{"b": 2, "c": 3}) {
		t.Errorf("Except = %v", Except(ctx, "a"))
	}
	if !maps.Equal(OnlyHidden(ctx, "x"), map[string]any{"x": 1}) {
		t.Error("OnlyHidden")
	}
	if !maps.Equal(ExceptHidden(ctx, "x"), map[string]any{"y": 2}) {
		t.Error("ExceptHidden")
	}
	// Source: ContextTest::test_it_silently_ignores_unset_values
	ctx = Forget(ctx, "a", "missing")
	if Has(ctx, "a") || !Has(ctx, "b") {
		t.Error("Forget")
	}
	if !IsEmpty(Flush(ctx)) || IsEmpty(ctx) || !IsEmpty(bg) {
		t.Error("Flush/IsEmpty")
	}
}

func TestPull(t *testing.T) {
	// Source: ContextTest::test_it_can_pull
	ctx := Add(bg, "a", 1)
	ctx = AddHidden(ctx, "h", 2)
	ctx2, v, ok := Pull(ctx, "a")
	if !ok || v != 1 || Has(ctx2, "a") {
		t.Errorf("Pull = %v %v", v, ok)
	}
	if _, _, ok := Pull(ctx, "missing"); ok {
		t.Error("Pull missing")
	}
	ctx3, v, ok := PullHidden(ctx, "h")
	if !ok || v != 2 || HasHidden(ctx3, "h") {
		t.Error("PullHidden")
	}
	if _, _, ok := PullHidden(ctx, "missing"); ok {
		t.Error("PullHidden missing")
	}
}

func TestRemember(t *testing.T) {
	// Source: ContextTest::test_it_remembers_a_value, test_it_remembers_a_hidden_value
	calls := 0
	fn := func() any { calls++; return "v" }
	ctx, v := Remember(bg, "k", fn)
	ctx, v2 := Remember(ctx, "k", fn)
	if v != "v" || v2 != "v" || calls != 1 {
		t.Errorf("Remember: %v %v calls=%d", v, v2, calls)
	}
	ctx, _ = RememberHidden(ctx, "h", fn)
	_, _ = RememberHidden(ctx, "h", fn)
	if calls != 2 || !HasHidden(ctx, "h") {
		t.Errorf("RememberHidden calls=%d", calls)
	}
}

func TestPushPop(t *testing.T) {
	// Source: ContextTest::test_it_can_push_to_list, test_it_can_pop_from_list,
	// test_throws_when_pushing_to_non_array, test_throws_when_popping_from_empty_list,
	// test_throws_when_popping_from_missing_key, test_throws_when_popping_from_non_list_array
	ctx, err := Push(bg, "breadcrumbs", "foo", "bar")
	if err != nil {
		t.Fatal(err)
	}
	ctx, _ = Push(ctx, "breadcrumbs", "baz")
	if v, _ := Get(ctx, "breadcrumbs"); len(v.([]any)) != 3 {
		t.Errorf("list = %v", v)
	}
	if !StackContains(ctx, "breadcrumbs", "bar") || StackContains(ctx, "breadcrumbs", "nope") {
		t.Error("StackContains")
	}
	// Source: ContextTest::test_it_can_check_if_value_is_in_context_stack_with_closures
	if !StackContainsFunc(ctx, "breadcrumbs", func(v any) bool { return v == "baz" }) {
		t.Error("StackContainsFunc")
	}
	before := ctx
	ctx, v, err := Pop(ctx, "breadcrumbs")
	if err != nil || v != "baz" {
		t.Errorf("Pop = %v %v", v, err)
	}
	if !StackContains(before, "breadcrumbs", "baz") {
		t.Error("Pop modified the parent context's list")
	}
	ctx, _, _ = Pop(ctx, "breadcrumbs")
	ctx, _, _ = Pop(ctx, "breadcrumbs")
	if _, _, err := Pop(ctx, "breadcrumbs"); !errors.Is(err, ErrEmptyStack) {
		t.Errorf("empty pop err = %v", err)
	}
	if _, _, err := Pop(ctx, "missing"); !errors.Is(err, ErrMissingKey) {
		t.Errorf("missing pop err = %v", err)
	}
	ctx = Add(ctx, "scalar", 1)
	if _, err := Push(ctx, "scalar", 2); !errors.Is(err, ErrNotList) {
		t.Errorf("push to scalar err = %v", err)
	}
	if _, _, err := Pop(ctx, "scalar"); !errors.Is(err, ErrNotList) {
		t.Errorf("pop scalar err = %v", err)
	}
	if StackContains(ctx, "scalar", 1) {
		t.Error("StackContains on scalar")
	}
	// Incomparable values never match and must not panic.
	ctx, _ = Push(ctx, "lists", []int{1})
	if StackContains(ctx, "lists", []int{1}) {
		t.Error("incomparable values matched")
	}
}

func TestHiddenPushPop(t *testing.T) {
	// Source: ContextTest::test_it_can_pop_from_hidden_list,
	// test_it_can_check_if_value_is_in_hidden_context_stack(_with_closures),
	// test_it_cannot_check_if_hidden_value_is_in_non_hidden_context_stack
	ctx, err := PushHidden(bg, "h", 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !HiddenStackContains(ctx, "h", 2) || StackContains(ctx, "h", 2) {
		t.Error("hidden stack visibility")
	}
	if !HiddenStackContainsFunc(ctx, "h", func(v any) bool { return v == 1 }) {
		t.Error("HiddenStackContainsFunc")
	}
	ctx, v, err := PopHidden(ctx, "h")
	if err != nil || v != 2 {
		t.Errorf("PopHidden = %v %v", v, err)
	}
	ctx, _, _ = PopHidden(ctx, "h")
	if _, _, err := PopHidden(ctx, "h"); !errors.Is(err, ErrEmptyStack) {
		t.Error("empty hidden pop")
	}
	if _, _, err := PopHidden(ctx, "missing"); !errors.Is(err, ErrMissingKey) {
		t.Error("missing hidden pop")
	}
	ctx = AddHidden(ctx, "s", "x")
	if _, err := PushHidden(ctx, "s", 1); !errors.Is(err, ErrNotList) {
		t.Error("push hidden to scalar")
	}
}

func TestIncrementDecrement(t *testing.T) {
	// Source: ContextTest::test_it_increments_a_counter, test_it_custom_increments_a_counter,
	// test_it_decrements_a_counter, test_it_custom_decrements_a_counter
	ctx := Increment(bg, "count")
	ctx = Increment(ctx, "count")
	ctx = Increment(ctx, "count", 5)
	if v, _ := Get(ctx, "count"); v != 7 {
		t.Errorf("count = %v", v)
	}
	ctx = Decrement(ctx, "count")
	ctx = Decrement(ctx, "count", 3)
	if v, _ := Get(ctx, "count"); v != 3 {
		t.Errorf("count = %v", v)
	}
	ctx = Add(ctx, "i64", int64(4))
	ctx = Add(ctx, "f", 2.0)
	ctx = Add(ctx, "s", "x")
	ctx = Increment(Increment(Increment(ctx, "i64"), "f"), "s")
	if v, _ := Get(ctx, "i64"); v != 5 {
		t.Errorf("i64 = %v", v)
	}
	if v, _ := Get(ctx, "f"); v != 3 {
		t.Errorf("f = %v", v)
	}
	if v, _ := Get(ctx, "s"); v != 1 {
		t.Errorf("s = %v", v)
	}
}

func TestScope(t *testing.T) {
	// Source: ContextTest::test_scope_sets_keys_and_restores
	ctx := Add(bg, "a", 1)
	err := Scope(ctx, map[string]any{"a": 2, "b": 3}, map[string]any{"h": 4}, func(inner context.Context) error {
		if v, _ := Get(inner, "a"); v != 2 {
			t.Errorf("inner a = %v", v)
		}
		if !HasHidden(inner, "h") {
			t.Error("inner missing hidden")
		}
		return errors.New("done")
	})
	if err == nil || err.Error() != "done" {
		t.Errorf("Scope err = %v", err)
	}
	if v, _ := Get(ctx, "a"); v != 1 || Has(ctx, "b") || HasHidden(ctx, "h") {
		t.Error("outer context changed")
	}
	_ = Scope(ctx, nil, nil, func(inner context.Context) error {
		if inner != ctx {
			t.Error("empty scope should pass ctx through")
		}
		return nil
	})
}

func TestAttrs(t *testing.T) {
	// Source: ContextTest::test_does_not_add_hidden_context_to_logging
	ctx := Add(bg, "a", 1)
	ctx = Add(ctx, "b", "two")
	ctx = AddHidden(ctx, "h", "secret")
	attrs := Attrs(ctx)
	if len(attrs) != 2 || attrs[0].Key != "a" || attrs[1].Key != "b" || !attrs[1].Value.Equal(slog.StringValue("two")) {
		t.Errorf("Attrs = %v", attrs)
	}
}

func TestDehydrateHydrate(t *testing.T) {
	// Source: ContextTest::test_it_can_serialize_values, test_dehydrate_returns_null_when_empty,
	// test_hydrating_null_triggers_hydrating_event
	if b, err := Dehydrate(bg); b != nil || err != nil {
		t.Errorf("empty Dehydrate = %s %v", b, err)
	}
	ctx := Add(bg, "string", "s")
	ctx = Add(ctx, "int", 5)
	ctx = Add(ctx, "float", 5.5)
	ctx = Add(ctx, "bool", true)
	ctx = Add(ctx, "nil", nil)
	ctx = Add(ctx, "list", []any{1, "a"})
	ctx = Add(ctx, "map", map[string]any{"n": 1})
	ctx = AddHidden(ctx, "h", "hidden")

	b, err := Dehydrate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"data":{"string":"s","int":5,"float":5.5,"bool":true,"nil":null,"list":[1,"a"],"map":{"n":1}},"hidden":{"h":"hidden"}}`
	if string(b) != want {
		t.Errorf("Dehydrate =\n%s\nwant\n%s", b, want)
	}

	got, err := Hydrate(Add(bg, "existing", 1), b)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := Get(got, "int"); v != 5 {
		t.Errorf("int = %#v", v)
	}
	if v, _ := Get(got, "float"); v != 5.5 {
		t.Errorf("float = %#v", v)
	}
	if v, _ := Get(got, "list"); v.([]any)[0] != 1 {
		t.Errorf("list = %#v", v)
	}
	if v, _ := Get(got, "map"); v.(map[string]any)["n"] != 1 {
		t.Errorf("map = %#v", v)
	}
	if v, _ := GetHidden(got, "h"); v != "hidden" || !Has(got, "existing") {
		t.Error("hidden or existing data lost")
	}
	var keys []string
	Each(got, func(k string, _ any) { keys = append(keys, k) })
	if !equalStrings(keys, []string{"existing", "string", "int", "float", "bool", "nil", "list", "map"}) {
		t.Errorf("hydrated order = %v", keys)
	}

	for _, in := range []string{"", "null", "  "} {
		if c, err := Hydrate(bg, []byte(in)); err != nil || c != bg {
			t.Errorf("Hydrate(%q) = %v", in, err)
		}
	}
	for _, in := range []string{"{", `{"data":[1]}`, `{"data":{"a":}}`, `{"data":5}`} {
		if _, err := Hydrate(bg, []byte(in)); err == nil {
			t.Errorf("Hydrate(%q) should fail", in)
		}
	}
	if b, _ := Dehydrate(Add(bg, "f", func() {})); b != nil {
		t.Error("unmarshalable value should fail")
	}
	if _, err := Dehydrate(Add(bg, "f", func() {})); err == nil {
		t.Error("unmarshalable value should return an error")
	}
	if c, err := Hydrate(bg, []byte(`{"data":null,"hidden":{}}`)); err != nil || !IsEmpty(c) {
		t.Errorf("null data = %v", err)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func BenchmarkGet(b *testing.B) {
	b.ReportAllocs()
	ctx := AddMany(bg, map[string]any{"a": 1, "b": 2, "c": 3, "request_id": "r"})
	for b.Loop() {
		_, _ = Get(ctx, "request_id")
	}
}

func BenchmarkAdd(b *testing.B) {
	b.ReportAllocs()
	ctx := AddMany(bg, map[string]any{"a": 1, "b": 2, "c": 3})
	for b.Loop() {
		_ = Add(ctx, "request_id", "r")
	}
}

// A whole number reads as any integer type it fits in: a queued job
// restores its dispatcher's numbers as int, and the code that added an
// int64 still reads it with Value[int64].
func TestValueConvertsWholeNumbers(t *testing.T) {
	ctx := Add(context.Background(), "shop_id", 2)
	if v, ok := Value[int64](ctx, "shop_id"); !ok || v != 2 {
		t.Fatalf("Value[int64] of int 2 = %v, %v", v, ok)
	}
	ctx = AddMany(ctx, map[string]any{"big": int64(math.MaxInt64), "neg": int32(-5), "small": uint8(7), "name": "harbour"})
	if v, ok := Value[int](ctx, "big"); !ok || v != math.MaxInt {
		t.Errorf("Value[int] of MaxInt64 = %v, %v", v, ok)
	}
	if v, ok := Value[int8](ctx, "neg"); !ok || v != -5 {
		t.Errorf("Value[int8] of -5 = %v, %v", v, ok)
	}
	if v, ok := Value[uint64](ctx, "small"); !ok || v != 7 {
		t.Errorf("Value[uint64] of uint8 7 = %v, %v", v, ok)
	}
	for name, ok := range map[string]bool{
		"too big for int8": func() bool { _, ok := Value[int8](ctx, "big"); return ok }(),
		"negative uint":    func() bool { _, ok := Value[uint](ctx, "neg"); return ok }(),
		"string to int":    func() bool { _, ok := Value[int](ctx, "name"); return ok }(),
		"int to string":    func() bool { _, ok := Value[string](ctx, "small"); return ok }(),
		"int to float":     func() bool { _, ok := Value[float64](ctx, "small"); return ok }(),
		"missing":          func() bool { _, ok := Value[int64](ctx, "nothing"); return ok }(),
	} {
		if ok {
			t.Errorf("%s: converted", name)
		}
	}
	if v, ok := Value[int64](Add(ctx, "min", int64(math.MinInt64)), "min"); !ok || v != math.MinInt64 {
		t.Errorf("Value[int64] of MinInt64 = %v, %v", v, ok)
	}
	if v, ok := Value[int8](Add(ctx, "min8", -128), "min8"); !ok || v != -128 {
		t.Errorf("Value[int8] of -128 = %v, %v", v, ok)
	}
	if _, ok := Value[int8](Add(ctx, "under", -129), "under"); ok {
		t.Error("Value[int8] of -129 converted")
	}
}
