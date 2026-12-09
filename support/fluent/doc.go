// Package fluent provides Fluent, a container for dynamic JSON-like
// attributes with dot-notation access and typed, lenient readers.
//
// It ports the source framework's Fluent class together with the
// InteractsWithData readers it mixes in (Has, Filled, Integer, Boolean and
// so on). Attributes are stored as a map[string]any; nested values follow
// the shapes package support/arr walks.
//
// The typed readers come in two forms. The lenient form (Integer, Float,
// Boolean, String) casts the way PHP does, so "1ab" reads as 1. The strict
// form (IntegerStrict and friends) validates and reports whether the value
// was usable, leaving the default to the caller.
package fluent
