package validation

import (
	"strconv"
	"testing"
)

func benchRule(b *testing.B, rules string, value any) {
	set, err := Rules{"x": rules}.Compile()
	if err != nil {
		b.Fatal(err)
	}
	data := X(value)
	ctx := testCtx()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if !set.Validate(ctx, data).Passes() {
			b.Fatal("validation failed")
		}
	}
}

func BenchmarkEmail(b *testing.B) {
	b.Run("rfc", func(b *testing.B) { benchRule(b, "email", "jane.doe@example.com") })
	b.Run("strict,filter", func(b *testing.B) { benchRule(b, "email:strict,filter", "jane.doe@example.com") })
}

func BenchmarkRegex(b *testing.B) {
	benchRule(b, `regex:/^[a-z0-9_-]{3,16}$/i`, "golara_user-42")
}

func BenchmarkDateFormat(b *testing.B) {
	b.Run("date_format", func(b *testing.B) { benchRule(b, "date_format:Y-m-d H:i:s", "2024-06-15 12:30:45") })
	b.Run("date", func(b *testing.B) { benchRule(b, "date", "2024-06-15 12:30:45") })
	b.Run("after", func(b *testing.B) { benchRule(b, "date_format:Y-m-d|after:2000-01-01", "2024-06-15") })
}

func BenchmarkDistinct1000(b *testing.B) {
	items := make([]any, 1000)
	for i := range items {
		items[i] = map[string]any{"id": strconv.Itoa(i)}
	}
	data := map[string]any{"items": items}
	set := Rules{"items.*.id": "distinct"}.MustCompile()
	b.ReportAllocs()
	for b.Loop() {
		if set.Validate(b.Context(), data).Fails() {
			b.Fatal("unexpected failure")
		}
	}
}
