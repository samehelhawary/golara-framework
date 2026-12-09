package str

import "testing"

var sink string

func BenchmarkSnake(b *testing.B) {
	b.ReportAllocs()

	for b.Loop() {
		sink = Snake("LaravelPhpFrameworkHelpers")
	}
}

func BenchmarkSlug(b *testing.B) {
	b.ReportAllocs()

	for b.Loop() {
		sink = Slug("Hello World, this is Golara @ 2026!")
	}
}

func BenchmarkStudly(b *testing.B) {
	b.ReportAllocs()

	for b.Loop() {
		sink = Studly("laravel_php_framework-helpers")
	}
}

func BenchmarkCamel(b *testing.B) {
	b.ReportAllocs()

	for b.Loop() {
		sink = Camel("laravel_php_framework-helpers")
	}
}

func BenchmarkIs(b *testing.B) {
	b.ReportAllocs()

	for b.Loop() {
		if !Is("api/*/users/*", "api/v1/users/42") {
			b.Fatal("no match")
		}
	}
}

func BenchmarkPlural(b *testing.B) {
	b.ReportAllocs()

	for b.Loop() {
		sink = Plural("ProductCategory")
	}
}
