package validation

import (
	"context"
	"strconv"
	"testing"
)

func BenchmarkValidate10Fields(b *testing.B) {
	b.ReportAllocs()
	set := RuleList{
		{"name", "required|t_string|t_min:3"},
		{"email", "required|t_string"},
		{"password", "required|t_min:8"},
		{"password_confirmation", "required|t_same:password"},
		{"terms", "accepted"},
		{"nickname", "nullable|t_string"},
		{"role", "required|t_string"},
		{"company", "required_if:role,business"},
		{"bio", "sometimes|t_string"},
		{"newsletter", "declined_if:role,guest"},
	}.MustCompile()
	data := map[string]any{
		"name": "Taylor", "email": "taylor@example.com", "password": "secret123",
		"password_confirmation": "secret123", "terms": "yes", "nickname": nil,
		"role": "business", "company": "Acme", "newsletter": true,
	}
	ctx := context.Background()
	for b.Loop() {
		if r := set.Validate(ctx, data); r.Fails() {
			b.Fatal(r.Failures())
		}
	}
}

func BenchmarkWildcard1000Items(b *testing.B) {
	b.ReportAllocs()
	set := Rules{"items": "required", "items.*.name": "required|t_string", "items.*.qty": "required"}.MustCompile()
	items := make([]any, 1000)
	for i := range items {
		items[i] = map[string]any{"name": "item " + strconv.Itoa(i), "qty": float64(i + 1)}
	}
	data := map[string]any{"items": items}
	ctx := context.Background()
	for b.Loop() {
		if r := set.Validate(ctx, data); r.Fails() {
			b.Fatal(r.Failures())
		}
	}
}

func BenchmarkCompile(b *testing.B) {
	b.ReportAllocs()
	rules := Rules{
		"name": "required|t_string|t_min:3", "email": "required|t_string", "role": "required_if:type,admin,owner",
		"items.*.name": "required|t_string", "terms": "accepted", "nickname": "nullable|t_string",
	}
	for b.Loop() {
		if _, err := rules.Compile(); err != nil {
			b.Fatal(err)
		}
	}
}
