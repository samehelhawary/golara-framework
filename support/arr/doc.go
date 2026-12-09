// Package arr provides dot-notation access and helpers for JSON-like data.
//
// The source framework's Arr class works on PHP arrays, which are both lists
// and ordered dictionaries. In Go that data takes three shapes, all of which
// this package walks:
//
//   - map[string]any, the shape encoding/json decodes objects into;
//   - []any, for lists;
//   - *omap.Map[string, any], when key order matters.
//
// A dotted key such as "user.address.city" walks nested containers; a
// segment that is a decimal integer indexes into a list. A key that exists
// verbatim at the top level, dots included, always wins over the walk.
//
// Helpers that the source framework applies to plain PHP lists are provided
// as generic functions over []T (First, Where, Partition and so on). Richer
// list pipelines live in support/collection.
package arr
