// Package str provides string helpers and the fluent Stringable type.
//
// Free functions (str.Snake, str.Slug, str.Limit, ...) are the primary API;
// str.Of wraps a string in an immutable Stringable whose methods chain:
//
//	str.Of("hello world").Title().Append("!").String() // "Hello World!"
//
// Lengths, offsets and paddings count characters (runes), not bytes, as the
// multi-byte functions of the PHP source do. Functions that took a PHP regular
// expression take a compiled *regexp.Regexp instead, so callers compile
// patterns once. Options that were trailing PHP arguments are variadic
// parameters (Snake(v, "-")) or small option types (SlugOptions,
// ExcerptOption, PasswordOptions).
//
// Random strings, passwords, UUIDs and ULIDs come from crypto/rand. Their
// generators can be replaced for tests (FakeUUIDs, FakeULIDs,
// FakeRandomStrings, FreezeUUIDs, ...). These hooks are package-global:
// tests that use them must not run in parallel with each other.
//
// Unlike the source, case conversions keep no memo caches, so memory use does
// not grow with input; the conversions allocate once per call instead.
package str
